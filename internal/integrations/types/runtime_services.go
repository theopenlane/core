package types //nolint:revive

import (
	"context"
	"encoding/json"

	"github.com/theopenlane/utils/jsonx"

	generated "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/pkg/gala"
)

// DefinitionLookup resolves registered definitions by id
type DefinitionLookup interface {
	// Definition returns the registered definition with the id and whether it exists
	Definition(id string) (Definition, bool)
}

// RuntimeServices exposes the runtime capabilities available to definition-declared gala listeners and operations
type RuntimeServices interface {
	// DB returns the runtime-managed ent client
	DB() *generated.Client
	// Gala returns the runtime-managed event runtime
	Gala() *gala.Gala
	// Definitions returns the registered definitions
	Definitions() DefinitionLookup
	// OperationTopics returns the topics the operations ingesting the schema are handled on
	OperationTopics(schema string) []gala.TopicName
	// ExecuteRuntimeOperation runs one system-initiated operation inline with no installation or run tracking
	ExecuteRuntimeOperation(ctx context.Context, definitionID, operationName string, config json.RawMessage) (json.RawMessage, error)
	// Dispatch enqueues one integration operation through the runtime-managed dispatcher
	Dispatch(ctx context.Context, req DispatchRequest) (DispatchResult, error)
	// ReapExpiredInstallation soft-deletes one expired never-connected installation and its credentials, reporting whether it was reaped
	ReapExpiredInstallation(ctx context.Context, integrationID string) (bool, error)
	// ResolveOwnerIntegration returns the operational installation id for the definition and owner
	ResolveOwnerIntegration(ctx context.Context, definitionID, ownerID string, prefer ...func(*generated.Integration) bool) (string, error)
	// TriggerReconcile moves an installation operation's queued reconcile loop up to run now, reporting whether a queued loop was found
	TriggerReconcile(ctx context.Context, integrationID, operationName string) (bool, error)
}

// RunRuntimeOperation runs the definition's runtime operation with the typed config and decodes its typed result
func RunRuntimeOperation[Result, Config any](ctx context.Context, services RuntimeServices, definition DefinitionRef, op OperationRef[Config], cfg Config) (Result, error) {
	var result Result

	config, err := json.Marshal(cfg)
	if err != nil {
		return result, err
	}

	response, err := services.ExecuteRuntimeOperation(ctx, definition.ID(), op.Name(), config)
	if err != nil {
		return result, err
	}

	return jsonx.Decode[Result](response)
}
