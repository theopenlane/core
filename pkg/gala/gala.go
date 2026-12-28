package gala

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"github.com/samber/do/v2"
	"github.com/samber/lo"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/logx"
	"github.com/theopenlane/riverboat/pkg/riverqueue"
)

// DispatchMode controls whether envelopes are dispatched durably or in-memory.
type DispatchMode string

const (
	// DispatchModeDurable persists envelopes in River before worker execution.
	DispatchModeDurable DispatchMode = "durable"
	// DispatchModeInMemory dispatches envelopes immediately in-process.
	DispatchModeInMemory DispatchMode = "in_memory"
)

// defaultWaitIdleTimeout bounds WaitIdle when the caller's context has no deadline, so a stuck job fails fast
const defaultWaitIdleTimeout = 2 * time.Minute

// defaultStopWorkersTimeout bounds StopWorkers when the caller's context has no deadline, so a job ignoring cancellation cannot block shutdown
const defaultStopWorkersTimeout = 2 * DefaultSoftStopTimeout

// Config configures cohesive Gala startup
type Config struct {
	// DispatchMode controls whether events are dispatched durably (River) or in-memory.
	DispatchMode DispatchMode
	// ConnectionURI is the database connection URI used for the dedicated gala river client
	ConnectionURI string
	// QueueName is the gala queue used for durable dispatch jobs
	QueueName string
	// WorkerCount is the max worker concurrency for the gala queue
	WorkerCount int
	// MaxRetries sets max attempts for gala dispatch jobs when greater than zero
	MaxRetries int
	// RunMigrations enables River schema migrations on startup (use for tests only)
	RunMigrations bool
	// FetchCooldown is the minimum time between job fetches per worker (default 100ms, min 1ms)
	// Lower values increase throughput but also database load. River enforces 1ms minimum.
	FetchCooldown time.Duration
	// FetchPollInterval is the fallback polling interval when LISTEN/NOTIFY misses events (default 1s)
	// This is only used when LISTEN/NOTIFY fails to deliver notifications.
	FetchPollInterval time.Duration
	// WaitIdlePollInterval is how often WaitIdle polls durable queues (default 50ms)
	WaitIdlePollInterval time.Duration
	// CompleteJobsInline marks finished jobs completed straight away rather than on River's
	// 250ms completer flush, so WaitIdle returns promptly (use for tests only)
	CompleteJobsInline bool
	// Kinds are the envelope kind namespaces this runtime registers; each kind gets a
	// dedicated queue and shares the envelope worker
	Kinds []Namespace
	// JobTimeout is the maximum run time for one dispatch job; long-running batch
	// operations need far more than River's one-minute default
	JobTimeout time.Duration
	// SoftStopTimeout is how long in-flight jobs may keep running after a stop begins
	// before their contexts are cancelled
	SoftStopTimeout time.Duration
}

// Gala provides cohesive event dispatch + worker lifecycle management
// no black tie required, but a riverboat and some confetti wouldn't hurt
type Gala struct {
	// registry manages topic and listener registrations
	registry *registry
	// injector provides dependency resolution for listeners
	injector do.Injector
	// contextManager handles context capture and restoration
	contextManager *ContextManager
	// jobClient is the dedicated River client used for durable dispatch
	jobClient *riverqueue.Client
	// insertClient is the minimal insert capability used for durable dispatch
	insertClient riverInsertClient
	// jobController manages durable jobs after insertion
	jobController riverJobController
	// kindQueues maps each registered job kind to its dedicated queue
	kindQueues map[string]string
	// durableQueues tracks River queues this runtime is responsible for.
	durableQueues []string
	// dispatchMode captures the runtime dispatch mode.
	dispatchMode DispatchMode
	// inMemoryPool backs in-process dispatch when DispatchModeInMemory is enabled.
	inMemoryPool *Pool
	// waitIdlePollInterval overrides the durable WaitIdle poll interval when greater than zero
	waitIdlePollInterval time.Duration
	// completeJobsInline completes finished jobs in the worker instead of on River's completer flush
	completeJobsInline bool
}

// NewGala initializes your gala, initializes dependencies, and starts workers
func NewGala(ctx context.Context, config Config) (app *Gala, err error) {
	if err := config.validate(); err != nil {
		return nil, err
	}

	if config.DispatchMode == DispatchModeInMemory {
		return newInMemoryGala(config)
	}

	app = &Gala{}

	kindNames := lo.Map(config.Kinds, func(kind Namespace, _ int) string {
		return kind.Kind()
	})

	// the alias registry must carry every kind before worker registration reads it
	registerEnvelopeKinds(kindNames)

	workers := river.NewWorkers()
	if err := river.AddWorkerSafely(workers, newRiverDispatchWorker(func() *Gala {
		return app
	})); err != nil {
		return nil, err
	}

	queues := map[string]river.QueueConfig{}
	kindQueues := map[string]string{}

	for _, kind := range config.Kinds {
		// scope kind queues by the runtime's base queue so runtimes sharing a database
		// (test harnesses) don't steal each other's kind-routed jobs; pods sharing a queue
		// name still share workers
		queue := config.QueueName + "_" + kind.Queue()
		queues[queue] = river.QueueConfig{MaxWorkers: config.WorkerCount}
		kindQueues[kind.Kind()] = queue
	}

	riverConf := river.Config{
		Workers:              workers,
		Queues:               queues,
		JobTimeout:           config.JobTimeout,
		SoftStopTimeout:      config.SoftStopTimeout,
		RescueStuckJobsAfter: config.JobTimeout + rescueStuckJobsGrace,
	}

	if config.MaxRetries > 0 {
		riverConf.MaxAttempts = config.MaxRetries
	}

	if config.FetchCooldown > 0 {
		riverConf.FetchCooldown = config.FetchCooldown
	}

	if config.FetchPollInterval > 0 {
		riverConf.FetchPollInterval = config.FetchPollInterval
	}

	jobOpts := []riverqueue.Option{
		riverqueue.WithConnectionURI(config.ConnectionURI),
		riverqueue.WithRiverConfig(riverConf),
	}

	if config.RunMigrations {
		jobOpts = append(jobOpts, riverqueue.WithRunMigrations(true))
	}

	jobClient, err := riverqueue.New(ctx, jobOpts...)
	if err != nil {
		return nil, ErrRiverClientInitializationFailed
	}

	// close if anything fails; slightly awkward but cleaner than closing inside of all the error branches
	defer func() {
		if err != nil {
			_ = jobClient.Close()
		}
	}()

	if err := app.initialize(DispatchModeDurable); err != nil {
		return nil, err
	}

	app.jobClient = jobClient
	app.insertClient = jobClient
	app.jobController = jobClient.GetRiverClient()
	app.kindQueues = kindQueues
	app.durableQueues = lo.Values(kindQueues)
	app.waitIdlePollInterval = config.WaitIdlePollInterval
	app.completeJobsInline = config.CompleteJobsInline

	_ = prometheus.DefaultRegisterer.Register(newQueueBacklogCollector(jobClient.GetPool(), app.durableQueues))

	return app, nil
}

// initialize sets Gala core dependencies and default runtime services
// future expansion / features may necessitate passing in additional dependencies or a more complex runtime config object but avoiding pre-optimization
func (g *Gala) initialize(dispatchMode DispatchMode) error {
	contextManager, err := newContextManager(
		NewKeyCodec("caller", auth.CallerKey),
		NewKeyCodec("workflow_flags", WorkflowFlagsKey),
		NewKeyCodec("active_trust_center_id", auth.ActiveTrustCenterIDKey),
		OperationContextCodec(),
		logFieldsCodec(),
	)
	if err != nil {
		return err
	}

	g.registry = newRegistry()
	g.injector = do.New()
	g.contextManager = contextManager
	g.dispatchMode = dispatchMode

	return nil
}

// validate normalizes config defaults and validates required fields
func (c *Config) validate() error {
	if c.DispatchMode == "" {
		c.DispatchMode = DispatchModeDurable
	}

	switch c.DispatchMode {
	case DispatchModeDurable, DispatchModeInMemory:
	default:
		return ErrDispatchModeInvalid
	}

	if c.QueueName == "" {
		c.QueueName = DefaultQueueName
	}

	if c.WorkerCount < 1 {
		c.WorkerCount = 1
	}

	if c.Kinds == nil {
		c.Kinds = JobKinds()
	}

	if c.JobTimeout <= 0 {
		c.JobTimeout = DefaultJobTimeout
	}

	if c.SoftStopTimeout <= 0 {
		c.SoftStopTimeout = DefaultSoftStopTimeout
	}

	if c.DispatchMode == DispatchModeDurable && c.ConnectionURI == "" {
		return ErrRiverConnectionURIRequired
	}

	return nil
}

// InterestedIn reports whether any registered listener matches the topic, operation, and
// soft-delete disposition
func (g *Gala) InterestedIn(topic TopicName, operation string) bool {
	return g.registry.InterestedIn(topic, operation)
}

// ListenedSuffixes returns the sorted suffixes of the namespace's topics that have a registered listener
func (g *Gala) ListenedSuffixes(n Namespace) []string {
	return g.registry.listenedSuffixes(n.prefix)
}

// AttachOption provisions one dependency or durable context codec onto a gala runtime
type AttachOption func(*Gala) error

// WithValue provides a typed dependency that listeners resolve via HandlerContext.Injector
func WithValue[T any](value T) AttachOption {
	return func(g *Gala) error {
		do.ProvideValue(g.injector, value)

		return nil
	}
}

// ReplaceValue swaps a typed runtime dependency and returns an idempotent restore function
func ReplaceValue[T any](g *Gala, value T) (func(), error) {
	if g == nil {
		return nil, ErrGalaRequired
	}

	previous, err := do.Invoke[T](g.injector)
	if err != nil {
		return nil, err
	}

	do.OverrideValue(g.injector, value)

	var once sync.Once

	return func() {
		once.Do(func() {
			do.OverrideValue(g.injector, previous)
		})
	}, nil
}

// WithRestoredValue registers a durable context codec that re-resolves a live dependency
// from the runtime's injector on the handler side and attaches it to the restored context
func WithRestoredValue[T any](id ContextKey, setter func(context.Context, T) context.Context) AttachOption {
	return func(g *Gala) error {
		return g.contextManager.Register(newInjectorCodec(id, g.injector, setter))
	}
}

// Attach provisions dependencies and durable context codecs onto the runtime. It is
// called during wiring, after construction and before the first emit that relies on
// the provisioned values; registration failures are wiring errors
func (g *Gala) Attach(opts ...AttachOption) error {
	for _, opt := range opts {
		if err := opt(g); err != nil {
			return err
		}
	}

	return nil
}

// EmitOption customizes one emitted envelope before dispatch
type EmitOption func(*Envelope)

// WithEventID sets an explicit event identifier on the emitted envelope,
// making the caller's identity (e.g. a mutation event id or run id) the
// durable dedup and traceability key instead of a freshly minted ULID
func WithEventID(id EventID) EmitOption {
	return func(e *Envelope) {
		if id != "" {
			e.ID = id
		}
	}
}

// WithRawPayload emits pre-encoded payload bytes, bypassing the topic codec.
// The payload argument passed to Emit is ignored when set; the topic must
// still be registered so listeners can decode at dispatch time
func WithRawPayload(raw json.RawMessage) EmitOption {
	return func(e *Envelope) {
		if len(raw) > 0 {
			e.Payload = append(json.RawMessage(nil), raw...)
		}
	}
}

// EmitWithHeaders emits a payload to the topic under the given headers, applying any
// options to the envelope before dispatch, and returns the emitted event identifier;
// headers must carry a job kind
func (g *Gala) EmitWithHeaders(ctx context.Context, topic TopicName, payload any, headers Headers, opts ...EmitOption) (EventID, error) {
	// the outcome a handler was given describes the event before it, not the ones it emits
	if oc, ok := OperationContextFromContext(ctx); ok && oc.Previous != nil {
		oc.Previous = nil
		ctx = WithOperationContext(ctx, oc)
	}

	envelope, err := g.buildEnvelope(ctx, topic, payload, headers, opts...)
	if err != nil {
		return "", err
	}

	if err := g.dispatch(ctx, envelope); err != nil {
		logx.FromContext(ctx).Debug().Err(err).Str("event_id", string(envelope.ID)).Str("topic", string(topic)).Msg("gala event dispatch failed")

		return envelope.ID, errors.Join(ErrDispatchFailed, err)
	}

	logx.FromContext(ctx).Debug().Str("event_id", string(envelope.ID)).Str("topic", string(topic)).Msg("gala event emitted")

	return envelope.ID, nil
}

// buildEnvelope builds the envelope one emit dispatches, capturing the context it restores on the handling side
func (g *Gala) buildEnvelope(ctx context.Context, topic TopicName, payload any, headers Headers, opts ...EmitOption) (Envelope, error) {
	registration, err := g.registry.topicRegistration(topic)
	if err != nil {
		return Envelope{}, err
	}

	if headers.Kind == "" {
		headers.Kind = registration.kind
	}

	if headers.Kind == "" {
		return Envelope{}, ErrJobKindRequired
	}

	if oc, ok := OperationContextFromContext(ctx); ok {
		for _, following := range oc.Following {
			if _, err := g.registry.topicRegistration(following.Topic); err != nil {
				return Envelope{}, err
			}
		}
	}

	envelope := Envelope{
		Headers:    headers,
		ID:         NewEventID(),
		Topic:      topic,
		OccurredAt: time.Now().UTC(),
	}

	for _, opt := range opts {
		opt(&envelope)
	}

	rawPayload := len(envelope.Payload) > 0

	if !rawPayload {
		encodedPayload, err := registration.encode(payload)
		if err != nil {
			return Envelope{}, err
		}

		envelope.Payload = encodedPayload
	}

	if envelope.Headers.UniqueKey == "" && !envelope.Headers.SkipUniqueKey && registration.uniqueKey != nil {
		uniqueKey, err := registration.deriveUniqueKey(payload, envelope.Payload, rawPayload)
		if err != nil {
			return Envelope{}, err
		}

		envelope.Headers.UniqueKey = uniqueKey
	}

	snapshot, err := g.contextManager.Capture(ctx)
	if err != nil {
		return Envelope{}, err
	}

	envelope.ContextSnapshot = snapshot

	envelope.Headers.Listeners = g.registry.listenerNamesForTopic(topic)

	return envelope, nil
}

// dispatch routes an envelope to the transport for the configured dispatch mode
func (g *Gala) dispatch(ctx context.Context, envelope Envelope) error {
	switch g.dispatchMode {
	case DispatchModeDurable:
		return g.dispatchDurable(ctx, envelope)
	case DispatchModeInMemory:
		return g.dispatchInMemory(ctx, envelope)
	default:
		return ErrDispatchModeInvalid
	}
}

// CaptureContext stores the values on ctx with an unsent envelope; when the envelope follows another
// event they replace the ones it would inherit from that event
func (g *Gala) CaptureContext(ctx context.Context, envelope Envelope) (Envelope, error) {
	snapshot, err := g.contextManager.Capture(ctx)
	if err != nil {
		return Envelope{}, err
	}

	envelope.ContextSnapshot = snapshot

	return envelope, nil
}

// dispatchEnvelope dispatches one envelope to all listeners on the topic and returns the
// envelopes to emit for the way the dispatch ended: the one following it and its outcome
func (g *Gala) dispatchEnvelope(ctx context.Context, envelope Envelope, lastAttempt bool) ([]Envelope, error) {
	registration, err := g.registry.topicRegistration(envelope.Topic)
	if err != nil {
		return nil, err
	}

	decodedPayload, err := registration.decode(envelope.Payload)
	if err != nil {
		return nil, err
	}

	restoredContext, err := g.contextManager.Restore(ctx, envelope.ContextSnapshot)
	if err != nil {
		return nil, err
	}

	// listeners never see what follows, so events they emit do not inherit it
	oc, _ := OperationContextFromContext(restoredContext)
	following := oc.Following

	if len(following) > 0 {
		oc.Following = nil
		restoredContext = WithOperationContext(restoredContext, oc)
	}

	operation := payloadOperation(decodedPayload)

	logx.FromContext(restoredContext).Debug().Str("event_id", string(envelope.ID)).Str("topic", string(envelope.Topic)).Str("operation", operation).Msg("gala processing event")

	handlerContext := HandlerContext{
		Context:     restoredContext,
		Envelope:    envelope,
		Injector:    g.injector,
		lastAttempt: lastAttempt,
	}

	listeners := g.registry.registeredListeners(envelope.Topic)

	var (
		output      json.RawMessage
		dispatchErr error
	)

	for _, listener := range listeners {
		if !listenerMatches(listener, operation) {
			continue
		}

		listenerOutput, err := g.executeListener(handlerContext, listener, decodedPayload, operation)
		if listener.output {
			output = listenerOutput
		}

		if err != nil {
			// header properties are the only identity left when the emitting context carried no durable log fields
			logx.FromContext(restoredContext).Warn().Err(err).Str("event_id", string(envelope.ID)).Str("topic", string(envelope.Topic)).Str("operation", operation).Str("listener", listener.name).Interface("envelope_properties", envelope.Headers.Properties).Msg("gala listener failed")

			dispatchErr = err

			break
		}
	}

	// River retries or discards a job whose context ended, whatever its listeners returned
	if ctxErr := ctx.Err(); ctxErr != nil && g.dispatchMode != DispatchModeInMemory {
		dispatchErr = errors.Join(ctxErr, dispatchErr)
	}

	if dispatchErr == nil {
		logx.FromContext(restoredContext).Info().Str("event_id", string(envelope.ID)).Str("topic", string(envelope.Topic)).Str("operation", operation).Int("listener_count", len(listeners)).Msg("gala event processed")
	}

	origin := oc
	origin.Following = nil
	origin.Previous = nil

	outcome := Outcome{
		EventID:          envelope.ID,
		Topic:            envelope.Topic,
		State:            endState(dispatchErr, lastAttempt),
		Output:           output,
		OperationContext: origin,
	}
	if dispatchErr != nil {
		outcome.Error = dispatchErr.Error()
	}

	// a dispatch that runs again has not ended, so nothing follows it yet
	if outcome.State == "" {
		return nil, dispatchErr
	}

	originContext := WithOperationContext(restoredContext, origin)

	next, err := g.followingEnvelope(originContext, following, outcome)
	if err != nil {
		return nil, errors.Join(dispatchErr, err)
	}

	announced, err := g.outcomeEnvelope(originContext, envelope, outcome)
	if err != nil {
		return nil, errors.Join(dispatchErr, err)
	}

	return append(next, announced...), dispatchErr
}

// outcomeEnvelope is the envelope announcing the outcome, none when no listener for the topic's outcomes accepts it
func (g *Gala) outcomeEnvelope(ctx context.Context, envelope Envelope, outcome Outcome) ([]Envelope, error) {
	topic := OutcomeOf(envelope.Topic).Name

	accepted := lo.ContainsBy(g.registry.registeredListeners(topic), func(listener registeredListener) bool {
		return listener.gate == nil || listener.gate(ctx, outcome)
	})
	if !accepted {
		return nil, nil
	}

	announced, err := g.buildEnvelope(ctx, topic, outcome, Headers{
		Kind:       envelope.Headers.Kind,
		UniqueKey:  strings.Join([]string{string(topic), string(envelope.ID)}, uniqueKeySeparator),
		UniqueOnce: true,
	})
	if err != nil {
		return nil, err
	}

	return []Envelope{announced}, nil
}

// endState reports the River state a dispatch ends its job in, empty while the job runs again
func endState(err error, lastAttempt bool) rivertype.JobState {
	if err == nil {
		return rivertype.JobStateCompleted
	}

	if _, snoozed := errors.AsType[*river.JobSnoozeError](err); snoozed {
		return ""
	}

	if _, cancelled := errors.AsType[*river.JobCancelError](err); cancelled {
		return rivertype.JobStateCancelled
	}

	if lastAttempt {
		return rivertype.JobStateDiscarded
	}

	return ""
}

// followingEnvelope is the envelope emitted after the outcome's end state, none when no following
// envelope waits on that state; it runs with the ended event's context under the values captured on it
func (g *Gala) followingEnvelope(ctx context.Context, following []Envelope, outcome Outcome) ([]Envelope, error) {
	_, index, found := lo.FindIndexOf(following, func(candidate Envelope) bool {
		after := candidate.Headers.After
		if len(after) == 0 {
			after = []rivertype.JobState{rivertype.JobStateCompleted}
		}

		return lo.Contains(after, outcome.State)
	})
	if !found {
		return nil, nil
	}

	next := following[index]

	ctx, err := g.contextManager.Restore(ctx, next.ContextSnapshot)
	if err != nil {
		return nil, err
	}

	oc, _ := OperationContextFromContext(ctx)
	oc.Following = following[index+1:]
	oc.Previous = &outcome

	if next.Headers.UniqueKey == "" {
		next.Headers.UniqueKey = strings.Join([]string{string(next.Topic), "after", string(outcome.EventID), string(next.ID)}, uniqueKeySeparator)
		next.Headers.UniqueOnce = true
	}

	envelope, err := g.buildEnvelope(WithOperationContext(ctx, oc), next.Topic, nil, next.Headers, WithEventID(next.ID), WithRawPayload(next.Payload))
	if err != nil {
		return nil, err
	}

	return []Envelope{envelope}, nil
}

// PayloadOperation is the payload contract for listener operation routing; payloads
// without it dispatch with an empty operation
type PayloadOperation interface {
	PayloadOperation() string
}

// payloadOperation extracts the payload's operation when the payload declares one
func payloadOperation(payload any) string {
	if operationPayload, ok := payload.(PayloadOperation); ok {
		return strings.TrimSpace(operationPayload.PayloadOperation())
	}

	return ""
}

// executeListener executes a single listener with panic recovery, recording delivery metrics
func (g *Gala) executeListener(handlerContext HandlerContext, listener registeredListener, payload any, operation string) (output json.RawMessage, err error) {
	start := time.Now()
	labels := prometheus.Labels{
		metricLabelTopic:     string(handlerContext.Envelope.Topic),
		metricLabelListener:  listener.definitionName,
		metricLabelOperation: operation,
	}

	skipped := false

	defer func() {
		if recovered := recover(); recovered != nil {
			err = ListenerError{
				ListenerName: listener.name,
				Cause:        fmt.Errorf("%w: %v", ErrListenerPanicked, recovered),
				Panicked:     true,
			}
		}

		if skipped {
			return
		}

		listenerDeliveries.With(labels).Inc()
		listenerDuration.With(labels).Observe(time.Since(start).Seconds())

		if err != nil {
			listenerFailures.With(labels).Inc()
		}
	}()

	output, listenerErr := listener.handle(handlerContext, payload, operation)

	switch {
	case errors.Is(listenerErr, ErrListenerGated):
		skipped = true

		return nil, nil
	case listenerErr != nil:
		return output, ListenerError{
			ListenerName: listener.name,
			Cause:        listenerErr,
			Panicked:     false,
		}
	}

	return output, nil
}

// StartWorkers starts Gala workers
func (g *Gala) StartWorkers(ctx context.Context) error {
	if g.dispatchMode == DispatchModeInMemory {
		return nil
	}

	if err := g.jobClient.GetRiverClient().Start(ctx); err != nil {
		return ErrRiverWorkerStartFailed
	}

	return nil
}

// StopWorkers stops Gala workers
func (g *Gala) StopWorkers(ctx context.Context) error {
	if g.dispatchMode == DispatchModeInMemory {
		return nil
	}

	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc

		ctx, cancel = context.WithTimeout(ctx, defaultStopWorkersTimeout)
		defer cancel()
	}

	if err := g.jobClient.GetRiverClient().Stop(ctx); err != nil &&
		!errors.Is(err, context.Canceled) &&
		!errors.Is(err, context.DeadlineExceeded) {
		return ErrRiverWorkerStopFailed
	}

	return nil
}

// WaitIdle blocks until runnable work drains or the context ends
// Future scheduled and retry work does not count as busy in durable mode
func (g *Gala) WaitIdle(ctx context.Context) error {
	if _, hasDeadline := ctx.Deadline(); hasDeadline {
		return g.waitIdle(ctx)
	}

	boundedCtx, cancel := context.WithTimeout(ctx, defaultWaitIdleTimeout)
	defer cancel()

	if err := g.waitIdle(boundedCtx); err != nil {
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			return fmt.Errorf("%w: %w", ErrWaitIdleTimeout, err)
		}

		return err
	}

	return nil
}

func (g *Gala) waitIdle(ctx context.Context) error {
	switch g.dispatchMode {
	case DispatchModeInMemory:
		if g.inMemoryPool != nil {
			return g.inMemoryPool.WaitIdle(ctx)
		}
	case DispatchModeDurable:
		return g.waitDurableIdle(ctx)
	default:
		return ErrDispatchModeInvalid
	}

	return nil
}

// waitDurableIdle polls configured Gala queues until no runnable jobs remain
func (g *Gala) waitDurableIdle(ctx context.Context) error {
	if g.jobController == nil {
		return nil
	}

	pollInterval := durableWaitPollInterval
	if g.waitIdlePollInterval > 0 {
		pollInterval = g.waitIdlePollInterval
	}

	return waitStable(ctx, func() (bool, error) {
		params := river.NewJobListParams().
			States(rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRunning).
			First(1)
		if len(g.durableQueues) > 0 {
			params = params.Queues(g.durableQueues...)
		}

		result, err := g.jobController.JobList(ctx, params)
		if err != nil {
			return false, err
		}
		for _, job := range result.Jobs {
			switch job.State {
			case rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRunning:
				return false, nil
			default:
				continue
			}
		}

		now := time.Now().UTC()
		retryParams := river.NewJobListParams().
			States(rivertype.JobStateRetryable).
			Where("scheduled_at <= @now", river.NamedArgs{"now": now}).
			First(1)
		if len(g.durableQueues) > 0 {
			retryParams = retryParams.Queues(g.durableQueues...)
		}

		retries, err := g.jobController.JobList(ctx, retryParams)
		if err != nil {
			return false, err
		}

		for _, job := range retries.Jobs {
			if job.State == rivertype.JobStateRetryable && !job.ScheduledAt.After(now) {
				return false, nil
			}
		}

		return true, nil
	}, pollInterval, durableIdleThreshold)
}

const (
	durableWaitPollInterval       = 50 * time.Millisecond
	durableJobCleanupPollInterval = 10 * time.Millisecond
	durableIdleThreshold          = 3
	activeJobsPageSize            = 100
)

// activeJobListParams builds JobList params for matching jobs in an "active" state
func activeJobListParams(metadataFragment string) *river.JobListParams {
	return river.NewJobListParams().Metadata(metadataFragment).States(uniqueLiveStates()...)
}

// HasActiveJobWithMetadata reports whether at least one active-state River job matches the
// metadata fragment; false without error when Gala is not durable
func (g *Gala) HasActiveJobWithMetadata(ctx context.Context, metadataFragment string) (bool, error) {
	if g.jobController == nil {
		return false, nil
	}

	params := activeJobListParams(metadataFragment).First(1)
	if len(g.durableQueues) > 0 {
		params = params.Queues(g.durableQueues...)
	}

	result, err := g.jobController.JobList(ctx, params)
	if err != nil {
		return false, err
	}

	return len(result.Jobs) > 0, nil
}

// activeJobsWithMetadata lists every active-state River job matching the metadata fragment
func (g *Gala) activeJobsWithMetadata(ctx context.Context, metadataFragment string) ([]*rivertype.JobRow, error) {
	params := activeJobListParams(metadataFragment).First(activeJobsPageSize)
	if len(g.durableQueues) > 0 {
		params = params.Queues(g.durableQueues...)
	}

	var jobs []*rivertype.JobRow

	for {
		result, err := g.jobController.JobList(ctx, params)
		if err != nil {
			return nil, err
		}

		jobs = append(jobs, result.Jobs...)

		if len(result.Jobs) < activeJobsPageSize || result.LastCursor == nil {
			return jobs, nil
		}

		params = params.After(result.LastCursor)
	}
}

// CountActiveJobsWithMetadata returns how many River jobs whose metadata JSONB contains the
// given fragment are in an active state. Returns zero without error when Gala is not in durable mode
func (g *Gala) CountActiveJobsWithMetadata(ctx context.Context, metadataFragment string) (int, error) {
	if g.jobController == nil {
		return 0, nil
	}

	jobs, err := g.activeJobsWithMetadata(ctx, metadataFragment)
	if err != nil {
		return 0, err
	}

	return len(jobs), nil
}

// TriggerActiveJobsWithMetadata makes every queued River job matching a JSONB metadata fragment available to run now
// Running jobs are left untouched
// Returns how many jobs were moved up and zero without error when Gala is not in durable mode
func (g *Gala) TriggerActiveJobsWithMetadata(ctx context.Context, metadataFragment string) (int, error) {
	if g.jobController == nil {
		return 0, nil
	}

	jobs, err := g.activeJobsWithMetadata(ctx, metadataFragment)
	if err != nil {
		return 0, err
	}

	triggered := 0

	for _, job := range jobs {
		if job.State == rivertype.JobStateRunning {
			continue
		}

		if _, err := g.jobController.JobRetry(ctx, job.ID); err != nil {
			return triggered, err
		}

		triggered++
	}

	return triggered, nil
}

// PauseQueues pauses the queues of the namespaces' job kinds on every pod
func (g *Gala) PauseQueues(ctx context.Context, namespaces ...Namespace) error {
	return g.eachQueue(namespaces, func(queue string) error { return g.jobController.QueuePause(ctx, queue, nil) })
}

// ResumeQueues resumes the queues of the namespaces' job kinds
func (g *Gala) ResumeQueues(ctx context.Context, namespaces ...Namespace) error {
	return g.eachQueue(namespaces, func(queue string) error { return g.jobController.QueueResume(ctx, queue, nil) })
}

// eachQueue applies fn to each namespace's registered queue
func (g *Gala) eachQueue(namespaces []Namespace, fn func(queue string) error) error {
	if g.jobController == nil {
		return nil
	}

	return errors.Join(lo.FilterMap(namespaces, func(namespace Namespace, _ int) (error, bool) {
		queue, registered := g.kindQueues[namespace.Kind()]
		if !registered {
			return nil, false
		}

		return fn(queue), true
	})...)
}

// PurgeActiveJobsWithMetadata deletes live River jobs matching a JSONB metadata fragment
// Running jobs are cancelled before deletion and rescanned for recurring successors
func (g *Gala) PurgeActiveJobsWithMetadata(ctx context.Context, metadataFragment string) (int, error) {
	return g.purgeActiveJobsWithMetadata(ctx, metadataFragment, nil)
}

type activeJobPredicate func(*rivertype.JobRow) (bool, error)

func (g *Gala) purgeActiveJobsWithMetadata(ctx context.Context, metadataFragment string, predicate activeJobPredicate) (int, error) {
	if g.jobController == nil {
		return 0, nil
	}

	pendingDeletes := map[int64]bool{}
	targeted := map[int64]struct{}{}

	for {
		jobs, err := g.activeJobsWithMetadata(ctx, metadataFragment)
		if err != nil {
			return len(targeted), err
		}

		found := false

		for _, job := range jobs {
			if predicate != nil {
				matched, err := predicate(job)
				if err != nil {
					return len(targeted), err
				}

				if !matched {
					continue
				}
			}

			found = true
			targeted[job.ID] = struct{}{}

			if _, tracked := pendingDeletes[job.ID]; !tracked {
				pendingDeletes[job.ID] = false
			}
		}

		for jobID, cancelled := range pendingDeletes {
			if !cancelled {
				if _, err := g.jobController.JobCancel(ctx, jobID); err != nil {
					if errors.Is(err, rivertype.ErrNotFound) {
						delete(pendingDeletes, jobID)

						continue
					}

					return len(targeted), err
				}

				pendingDeletes[jobID] = true
			}

			if _, err := g.jobController.JobDelete(ctx, jobID); err != nil {
				switch {
				case errors.Is(err, rivertype.ErrNotFound):
					delete(pendingDeletes, jobID)
				case errors.Is(err, rivertype.ErrJobRunning):
				default:
					return len(targeted), err
				}

				continue
			}

			delete(pendingDeletes, jobID)
		}

		if len(pendingDeletes) == 0 {
			if !found {
				return len(targeted), nil
			}

			// Rescan for successors emitted by a concurrently finishing handler
			continue
		}

		timer := time.NewTimer(durableJobCleanupPollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()

			return len(targeted), ctx.Err()
		case <-timer.C:
		}
	}
}

// Close closes the dedicated Gala queue client
func (g *Gala) Close() error {
	if g.inMemoryPool != nil {
		g.inMemoryPool.Release()
	}

	if g.jobClient == nil {
		return nil
	}

	if err := g.jobClient.Close(); err != nil {
		return ErrRiverClientCloseFailed
	}

	return nil
}
