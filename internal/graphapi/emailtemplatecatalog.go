package graphapi

import (
	"context"
	"slices"

	"github.com/samber/lo"
	"github.com/theopenlane/iam/auth"

	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/generated/organization"
	"github.com/theopenlane/core/v2/internal/graphapi/common"
	"github.com/theopenlane/core/v2/internal/graphapi/model"
	"github.com/theopenlane/core/v2/internal/integrations/definitions/email"
)

// catalogOrgDefaults loads the caller organization's display name and billing address used to seed new template forms
func catalogOrgDefaults(ctx context.Context) (email.OrgDefaults, error) {
	caller, ok := auth.CallerFromContext(ctx)
	if !ok {
		return email.OrgDefaults{}, auth.ErrNoAuthUser
	}

	org, err := withTransactionalMutation(ctx).Organization.Query().Where(organization.ID(caller.OrganizationID)).WithSetting().Only(ctx)
	if err != nil {
		return email.OrgDefaults{}, parseRequestError(ctx, err, common.Action{Action: common.ActionGet, Object: "organization"})
	}

	defaults := email.OrgDefaults{DisplayName: org.DisplayName}
	if org.Edges.Setting != nil {
		defaults.BillingAddress = org.Edges.Setting.BillingAddress
	}

	return defaults, nil
}

// catalogVariables combines the shared template variables with one catalog entry's own variables
func catalogVariables(shared, entry []models.TemplateVariable) []*model.TemplateVariable {
	return lo.Map(slices.Concat(shared, entry), func(v models.TemplateVariable, _ int) *model.TemplateVariable {
		return &model.TemplateVariable{Name: v.Name, Description: v.Description}
	})
}

// emailRuntimeClient resolves the runtime email client from the process-wide integrations runtime
func (r *queryResolver) emailRuntimeClient() (*email.Client, error) {
	_, client, ok := runtimeClient(email.DefinitionID.ID())
	if !ok {
		return nil, ErrEmailClientNotAvailable
	}

	emailClient, ok := client.(*email.Client)
	if !ok {
		return nil, ErrEmailClientNotAvailable
	}

	return emailClient, nil
}
