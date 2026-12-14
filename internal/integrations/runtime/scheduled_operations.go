package runtime

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/theopenlane/core/common/enums"
	intobvs "github.com/theopenlane/core/v2/internal/integrations/observability"
	"github.com/theopenlane/core/v2/internal/integrations/operations"
	"github.com/theopenlane/core/v2/internal/integrations/types"
	"github.com/theopenlane/core/v2/pkg/gala"
	"github.com/theopenlane/logx"
	"github.com/theopenlane/utils/jsonx"
)

// handleScheduledCycle executes one runtime-bound scheduled operation cycle inline and returns the operation's response
func (r *Runtime) handleScheduledCycle(ctx context.Context, envelope operations.ReconcileEnvelope) (int, json.RawMessage, error) {
	src := types.IntegrationSourceFrom(envelope.OperationContext)

	operation, err := r.Registry().Operation(src.DefinitionID, envelope.Operation)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed retrieving operation from registry")

		return 0, nil, err
	}

	if operation.DisabledFor(nil) {
		return 0, nil, operations.ErrOperationDisabled
	}

	response, err := r.executeOperationInline(ctx, nil, src.DefinitionID, operation, nil)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("scheduled operation cycle failed")

		return 0, nil, err
	}

	var processed int

	switch {
	case operation.IngestHandle != nil || len(operation.Ingest) > 0:
		var result operations.IngestResult
		if err := jsonx.UnmarshalIfPresent(response, &result); err != nil {
			return 0, nil, err
		}

		processed = result.Changed
	default:
		var result types.ScheduledCycleResult
		if err := jsonx.UnmarshalIfPresent(response, &result); err != nil {
			return 0, nil, err
		}

		processed = result.Processed
	}

	return processed, response, nil
}

// SeedScheduledOperations ensures every Scheduled-policy operation has an active polling loop
func (r *Runtime) SeedScheduledOperations(ctx context.Context) error {
	var errs []error

	for _, def := range r.Registry().Definitions() {
		if !def.Active {
			continue
		}

		for _, op := range def.Operations {
			if !op.Policy.Scheduled {
				continue
			}

			oc := types.NewOperationContext("", op.Name, types.IntegrationSource{
				DefinitionID: def.ID,
				RunType:      enums.IntegrationRunTypeScheduled,
				Runtime:      true,
			})

			if op.DisabledFor(nil) {
				logx.FromContext(intobvs.WithContext(ctx, oc)).Info().Msg("scheduled operation disabled, skipping seed")

				continue
			}

			if op.ClientRef != "" && def.RuntimeIntegration == nil {
				logx.FromContext(intobvs.WithContext(ctx, oc)).Info().Msg("scheduled operation has no runtime client, skipping seed")

				continue
			}

			if err := r.seedScheduledOperation(ctx, oc); err != nil {
				errs = append(errs, err)
			}
		}
	}

	return errors.Join(errs...)
}

// seedScheduledOperation emits one scheduled cycle envelope unless the loop is already live
func (r *Runtime) seedScheduledOperation(ctx context.Context, oc gala.OperationContext) error {
	ctx, headers := intobvs.EmitContext(ctx, oc)

	props := types.GetPropertiesForOperationContext(oc)

	fragment, err := types.PropertiesFragment(map[string]string{
		"definitionId": props["definitionId"],
		"operation":    props["operation"],
		"runType":      props["runType"],
	})
	if err != nil {
		return err
	}

	active, err := r.Gala().HasActiveJobWithMetadata(ctx, fragment)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed checking for active scheduled job")

		return err
	}

	if active {
		return nil
	}

	_, err = r.Gala().EmitWithHeaders(ctx, operations.ReconcileTopic.Name, operations.ReconcileEnvelope{OperationContext: oc}, headers)

	return err
}
