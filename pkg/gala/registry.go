package gala

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"

	"github.com/riverqueue/river"
	"github.com/samber/lo"
	"github.com/theopenlane/iam/auth"

	"github.com/theopenlane/logx"
	"github.com/theopenlane/utils/jsonx"
)

// registry stores topic codecs, policies, and listeners
type registry struct {
	mu sync.RWMutex
	// topics stores topic metadata and codec wrappers by topic name
	topics map[TopicName]topicRegistration
	// listeners stores registered listeners by topic name
	listeners map[TopicName][]registeredListener
	// detached retains listener topics for retryable durable cleanup
	detached map[ListenerID]TopicName
}

// topicRegistration stores non-generic topic metadata and payload wrappers
type topicRegistration struct {
	// encode JSON-serializes non-generic payloads for the topic
	encode func(any) ([]byte, error)
	// decode JSON-deserializes payload bytes into the topic's payload type
	decode func([]byte) (any, error)
	// uniqueKey derives the uniqueness key for non-generic payloads
	uniqueKey func(any) string
	// kind is the job kind emissions on the topic dispatch under
	kind string
}

// deriveUniqueKey derives the dedup key from the typed payload, decoding raw emits so their keys match typed emits on the same topic
func (t topicRegistration) deriveUniqueKey(payload any, raw []byte, rawPayload bool) (string, error) {
	uniqueKey := t.uniqueKey(payload)
	if uniqueKey != "" || !rawPayload {
		return uniqueKey, nil
	}

	decodedPayload, err := t.decode(raw)
	if err != nil {
		return "", err
	}

	return t.uniqueKey(decodedPayload), nil
}

// registeredListener stores non-generic listener wrappers
type registeredListener struct {
	// id is the unique identifier for this listener
	id ListenerID
	// name is the human-friendly name for this listener #mitb
	name string
	// definitionName is the unsuffixed listener name used as the metrics label
	definitionName string
	// ops is the set of operations this listener is interested in, empty means topic-level interest
	ops map[string]struct{}
	// priority orders listeners sharing a topic, lowest first
	priority int
	// output reports whether the listener's result is the event's output
	output bool
	// gate wraps the definition's Gate for non-generic payloads, nil when it has none
	gate func(context.Context, any) bool
	// handle wraps the definition's handler for non-generic payloads
	handle func(HandlerContext, any, string) (json.RawMessage, error)
}

// newRegistry creates an empty topic/listener registry
func newRegistry() *registry {
	return &registry{
		topics:    map[TopicName]topicRegistration{},
		listeners: map[TopicName][]registeredListener{},
		detached:  map[ListenerID]TopicName{},
	}
}

// registerTopic registers one typed topic and its payload wrappers in the registry
func registerTopic[T any](registry *registry, topic Topic[T]) error {
	if registry == nil {
		return ErrRegistryRequired
	}

	if topic.Name == "" {
		return ErrTopicNameRequired
	}

	registry.mu.Lock()
	defer registry.mu.Unlock()

	if _, exists := registry.topics[topic.Name]; exists {
		return ErrTopicAlreadyRegistered
	}

	registry.topics[topic.Name] = topicRegistration{
		encode:    encodeTopicPayload[T],
		decode:    decodeTopicPayload[T],
		uniqueKey: wrapTopicUniqueKey(topic),
		kind:      topic.Kind,
	}

	return nil
}

// attachListener registers one typed listener on the gala runtime
func attachListener[T any](g *Gala, definition Definition[T]) (ListenerID, error) {
	if g == nil {
		return "", ErrGalaRequired
	}

	if err := validateListenerDefinition(definition); err != nil {
		return "", err
	}

	if definition.Schedule != nil && g.dispatchMode == DispatchModeInMemory {
		return "", nil
	}

	name := definition.Name
	if name == "" {
		name = string(definition.Topic.Name)
	}

	topic := definition.Topic.Name

	g.registry.mu.Lock()
	defer g.registry.mu.Unlock()

	if _, exists := g.registry.topics[topic]; !exists {
		return "", ErrListenerTopicNotRegistered
	}

	output := definition.HandleOutput != nil || definition.Schedule != nil

	if output && lo.ContainsBy(g.registry.listeners[topic], func(l registeredListener) bool { return l.output }) {
		return "", ErrListenerOutputConflict
	}

	listenerID := ListenerID(NewEventID())

	listener := registeredListener{
		id:             listenerID,
		name:           name + "#" + string(listenerID),
		definitionName: name,
		ops:            normalizeOperations(definition.Operations),
		priority:       definition.Priority,
		output:         output,
		gate:           wrapDefinitionGate(definition),
		handle:         wrapDefinitionHandle(g, definition),
	}

	g.registry.listeners[topic] = append(g.registry.listeners[topic], listener)

	// stable sort keeps registration order within a priority
	listeners := g.registry.listeners[topic]
	sort.SliceStable(listeners, func(i, j int) bool {
		return listeners[i].priority < listeners[j].priority
	})

	return listenerID, nil
}

// wrapDefinitionGate narrows the payload type (any -> T) into the definition's Gate, nil when it has none
func wrapDefinitionGate[T any](definition Definition[T]) func(context.Context, any) bool {
	if definition.Gate == nil {
		return nil
	}

	return func(ctx context.Context, payload any) bool {
		typedPayload, ok := payload.(T)

		return ok && definition.Gate(ctx, typedPayload)
	}
}

// wrapDefinitionHandle builds the non-generic dispatch wrapper for one definition
func wrapDefinitionHandle[T any](g *Gala, definition Definition[T]) func(HandlerContext, any, string) (json.RawMessage, error) {
	handler := definition.HandleOutput

	switch {
	case definition.Schedule != nil:
		handler = scheduleHandler(g, definition)
	case definition.Handle != nil:
		handler = func(handlerCtx HandlerContext, payload T) (json.RawMessage, error) {
			return nil, definition.Handle(handlerCtx, payload)
		}
	}

	return func(handlerCtx HandlerContext, payload any, _ string) (json.RawMessage, error) {
		typedPayload, ok := payload.(T)
		if !ok {
			return nil, ErrPayloadTypeMismatch
		}

		if definition.Gate != nil && !definition.Gate(handlerCtx.Context, typedPayload) {
			return nil, ErrListenerGated
		}

		caller, _ := auth.CallerFromContext(handlerCtx.Context)

		if definition.Caller != nil {
			caller = definition.Caller(caller, typedPayload)
			handlerCtx.Context = auth.WithCaller(handlerCtx.Context, caller)
		}

		handlerCtx.Caller = caller

		handlerCtx.Context = auth.WithCallerIdentity(handlerCtx.Context)
		handlerCtx.Context = logx.WithFields(handlerCtx.Context, map[string]any{
			logx.FieldEventID: string(handlerCtx.Envelope.ID),
			logx.FieldTopic:   string(handlerCtx.Envelope.Topic),
		})

		if definition.LogFields != nil {
			handlerCtx.Context = logx.WithFields(handlerCtx.Context, definition.LogFields(typedPayload))
		}

		for _, key := range definition.ContextKeys {
			handlerCtx.Context = key(handlerCtx.Context)
		}

		output, err := handler(handlerCtx, typedPayload)
		// scheduled definitions classify errors and exhaustion inside the schedule loop
		if err == nil || definition.Schedule != nil {
			return output, err
		}

		if _, snoozed := errors.AsType[*river.JobSnoozeError](err); snoozed {
			return output, err
		}

		if definition.Cancel != nil && definition.Cancel(handlerCtx.Context, typedPayload, err) {
			return output, river.JobCancel(err)
		}

		if handlerCtx.lastAttempt && definition.OnExhausted != nil {
			definition.OnExhausted(handlerCtx.Context, typedPayload, err)
		}

		return output, err
	}
}

// listenerNamesForTopic returns the registered listener names for a topic
func (r *registry) listenerNamesForTopic(topic TopicName) []string {
	listeners := r.registeredListeners(topic)
	if len(listeners) == 0 {
		return nil
	}

	return lo.Map(listeners, func(l registeredListener, _ int) string {
		return l.name
	})
}

// registeredListeners returns a snapshot of listeners for one topic.
func (r *registry) registeredListeners(topic TopicName) []registeredListener {
	r.mu.RLock()
	defer r.mu.RUnlock()

	listeners := r.listeners[topic]
	if len(listeners) == 0 {
		return nil
	}

	copied := make([]registeredListener, len(listeners))
	copy(copied, listeners)

	return copied
}

// detachListeners removes listeners and retains their topics until cleanup succeeds
func (r *registry) detachListeners(ids []ListenerID) []TopicName {
	if len(ids) == 0 {
		return nil
	}

	targets := lo.Keyify(lo.Filter(ids, func(id ListenerID, _ int) bool {
		return id != ""
	}))
	if len(targets) == 0 {
		return nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	affected := map[TopicName]struct{}{}
	for id := range targets {
		if topic, ok := r.detached[id]; ok {
			affected[topic] = struct{}{}
		}
	}

	for topic, listeners := range r.listeners {
		kept := make([]registeredListener, 0, len(listeners))

		for _, listener := range listeners {
			if _, remove := targets[listener.id]; !remove {
				kept = append(kept, listener)

				continue
			}

			r.detached[listener.id] = topic
			affected[topic] = struct{}{}
		}

		if len(kept) == 0 {
			delete(r.listeners, topic)

			continue
		}

		r.listeners[topic] = kept
	}

	return lo.Keys(affected)
}

func (r *registry) completeListenerRemoval(ids []ListenerID) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, id := range ids {
		delete(r.detached, id)
	}
}

// InterestedIn reports whether any listener is registered for topic+operation
// Empty operation means topic-level interest only
func (r *registry) InterestedIn(topic TopicName, operation string) bool {
	if topic == "" {
		return false
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	listeners := r.listeners[topic]
	if len(listeners) == 0 {
		return false
	}

	operation = strings.TrimSpace(operation)
	if operation == "" {
		return true
	}

	for _, listener := range listeners {
		if listenerMatches(listener, operation) {
			return true
		}
	}

	return false
}

// listenedSuffixes returns the sorted suffixes of the listened topics under the prefix
func (r *registry) listenedSuffixes(prefix string) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()

	suffixes := lo.FilterMap(lo.Keys(r.listeners), func(topic TopicName, _ int) (string, bool) {
		return strings.CutPrefix(string(topic), prefix)
	})

	sort.Strings(suffixes)

	return suffixes
}

// listenerMatches reports whether a listener matches the trimmed operation
func listenerMatches(listener registeredListener, operation string) bool {
	if len(listener.ops) == 0 {
		return true
	}

	_, ok := listener.ops[operation]

	return ok
}

// topicRegistration resolves one topic registration by name
func (r *registry) topicRegistration(topic TopicName) (topicRegistration, error) {
	if topic == "" {
		return topicRegistration{}, ErrTopicNameRequired
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	registration, exists := r.topics[topic]
	if !exists {
		return topicRegistration{}, ErrTopicNotRegistered
	}

	return registration, nil
}

// validateListenerDefinition validates listener definition requirements
func validateListenerDefinition[T any](definition Definition[T]) error {
	if definition.Topic.Name == "" {
		return ErrTopicNameRequired
	}

	handlers := lo.CountBy([]bool{definition.Handle != nil, definition.HandleOutput != nil, definition.Schedule != nil}, func(set bool) bool {
		return set
	})

	switch {
	case handlers > 1:
		return ErrListenerHandlerConflict
	case definition.Schedule != nil && definition.Schedule.Handle == nil:
		return ErrListenerHandlerRequired
	case definition.Schedule != nil && definition.Schedule.State == nil:
		return ErrListenerScheduleStateRequired
	case definition.Schedule != nil && definition.Schedule.Wrap == nil:
		return ErrListenerScheduleWrapRequired
	case handlers == 0:
		return ErrListenerHandlerRequired
	}

	return nil
}

// normalizeOperations normalizes operation filters for one listener registration
func normalizeOperations(operations []string) map[string]struct{} {
	trimmed := lo.FilterMap(operations, func(operation string, _ int) (string, bool) {
		operation = strings.TrimSpace(operation)

		return operation, operation != ""
	})

	if len(trimmed) == 0 {
		return nil
	}

	return lo.Keyify(trimmed)
}

// encodeTopicPayload narrows the payload (any -> T) and JSON-serializes it for registry storage
func encodeTopicPayload[T any](payload any) ([]byte, error) {
	typedPayload, ok := payload.(T)
	if !ok {
		return nil, ErrPayloadTypeMismatch
	}

	encoded, err := json.Marshal(typedPayload)
	if err != nil {
		return nil, ErrPayloadEncodeFailed
	}

	return encoded, nil
}

// decodeTopicPayload JSON-deserializes payload bytes and widens the result (T -> any) for registry storage
func decodeTopicPayload[T any](payload []byte) (any, error) {
	if len(payload) == 0 {
		return nil, ErrEnvelopePayloadRequired
	}

	var decoded T
	if err := jsonx.RoundTrip(payload, &decoded); err != nil {
		return nil, ErrPayloadDecodeFailed
	}

	return decoded, nil
}

// wrapTopicUniqueKey narrows the payload type (any -> T) into the topic's UniqueKey derivation
func wrapTopicUniqueKey[T any](topic Topic[T]) func(any) string {
	if topic.UniqueKey == nil {
		return nil
	}

	return func(payload any) string {
		typedPayload, ok := payload.(T)
		if !ok {
			return ""
		}

		return topic.UniqueKey(typedPayload)
	}
}
