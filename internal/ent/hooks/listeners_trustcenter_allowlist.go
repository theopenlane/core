package hooks

import (
	"context"
	"slices"
	"strings"

	"github.com/samber/lo"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/logx"
	"github.com/theopenlane/utils/jsonx"

	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/entityops"
	entgen "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/customdomain"
	"github.com/theopenlane/core/v2/internal/ent/generated/organization"
	"github.com/theopenlane/core/v2/internal/ent/generated/orgmodule"
	"github.com/theopenlane/core/v2/internal/ent/generated/orgsubscription"
	"github.com/theopenlane/core/v2/internal/ent/generated/predicate"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenter"
	"github.com/theopenlane/core/v2/internal/ent/privacy/utils"
	"github.com/theopenlane/core/v2/internal/integrations/definitions/cloudflare"
	intruntime "github.com/theopenlane/core/v2/internal/integrations/runtime"
	"github.com/theopenlane/core/v2/pkg/gala"
)

// init registers the trust center allowlist listeners
func init() { registerListeners(TrustCenterAllowlistListeners) }

// trustCenterAllowlistKey is the object key the allowlist is written under
const trustCenterAllowlistKey = "allowlist.json"

// TrustCenterAllowlistRequest asks for the trust center allowlist to be rewritten
type TrustCenterAllowlistRequest struct{}

// TrustCenterAllowlistTopic carries explicit allowlist rewrite requests
var TrustCenterAllowlistTopic = gala.NamespacedTopic[TrustCenterAllowlistRequest](gala.System, "trustcenter.allowlist.requested")

// trustCenterAllowlistContextKeys lets the allowlist listeners read every organization's rows
var trustCenterAllowlistContextKeys = []func(context.Context) context.Context{auth.WithInternalReadCrossOrgContext}

// trustCenterAllowlist is the document listing what the trust center frontend serves
type trustCenterAllowlist struct {
	// Slugs are the trust center slugs served on the default domain
	Slugs []string `json:"slugs"`
	// Hosts are the preview and custom domain hostnames
	Hosts []string `json:"hosts"`
}

// TrustCenterAllowlistListeners rewrites the allowlist when entitlement, slugs or domains change
func TrustCenterAllowlistListeners() []gala.Registration {
	return []gala.Registration{
		entityops.MutationListener{
			Schema:     entityops.SchemaTrustCenter,
			Operations: entityops.AllMutationOps,
			Fields: []string{
				trustcenter.FieldSlug,
				trustcenter.FieldCustomDomainID,
				trustcenter.FieldPreviewDomainID,
			},
			ContextKeys: trustCenterAllowlistContextKeys,
			Handle:      entityops.RequireDep(handleTrustCenterAllowlistMutation),
		},
		entityops.MutationListener{
			Schema:      entityops.SchemaCustomDomain,
			Operations:  []string{entityops.OpDelete, entityops.OpDeleteOne, entityops.OpSoftDelete},
			ContextKeys: trustCenterAllowlistContextKeys,
			Handle:      entityops.RequireDep(handleTrustCenterAllowlistMutation),
		},
		entityops.MutationListener{
			Schema:     entityops.SchemaOrgModule,
			Operations: entityops.AllMutationOps,
			Fields: []string{
				orgmodule.FieldDeletedAt,
				orgmodule.FieldSubscriptionID,
			},
			ContextKeys: trustCenterAllowlistContextKeys,
			Handle:      entityops.RequireDep(handleOrgModuleAllowlistMutation),
		},
		entityops.MutationListener{
			Schema:     entityops.SchemaOrgSubscription,
			Operations: []string{entityops.OpUpdate, entityops.OpUpdateOne, entityops.OpDelete, entityops.OpDeleteOne, entityops.OpSoftDelete},
			Fields: []string{
				orgsubscription.FieldActive,
				orgsubscription.FieldDeletedAt,
			},
			ContextKeys: trustCenterAllowlistContextKeys,
			Handle:      entityops.RequireDep(handleTrustCenterAllowlistMutation),
		},
		gala.Definition[TrustCenterAllowlistRequest]{
			Topic:       TrustCenterAllowlistTopic,
			ContextKeys: trustCenterAllowlistContextKeys,
			Handle:      handleTrustCenterAllowlistRequest,
		},
	}
}

// handleTrustCenterAllowlistMutation rewrites the allowlist
func handleTrustCenterAllowlistMutation(inv entityops.Invocation, _ entityops.MutationPayload, rt *intruntime.Runtime) error {
	return writeTrustCenterAllowlist(inv.Context, inv.Client, rt)
}

// handleTrustCenterAllowlistRequest rewrites the allowlist for an explicit request
func handleTrustCenterAllowlistRequest(hc gala.HandlerContext, _ TrustCenterAllowlistRequest) error {
	rt, ok := gala.Resolve[*intruntime.Runtime](hc.Context, hc.Injector, string(TrustCenterAllowlistTopic.Name))
	if !ok {
		return gala.ErrListenerGated
	}

	return writeTrustCenterAllowlist(hc.Context, entgen.FromContext(hc.Context), rt)
}

// requestTrustCenterAllowlist emits an allowlist rewrite request for a change that emits no mutation events
func requestTrustCenterAllowlist(inv entityops.Invocation) {
	rt, ok := gala.Resolve[*intruntime.Runtime](inv.Context, inv.Injector, string(TrustCenterAllowlistTopic.Name))
	if !ok {
		return
	}

	if _, err := rt.Gala().EmitWithHeaders(inv.Context, TrustCenterAllowlistTopic.Name, TrustCenterAllowlistRequest{}, gala.Headers{}); err != nil {
		logx.FromContext(inv.Context).Error().Err(err).Msg("failed to request trust center allowlist rewrite")
	}
}

// handleOrgModuleAllowlistMutation rewrites the allowlist unless the payload names another module
func handleOrgModuleAllowlistMutation(inv entityops.Invocation, payload entityops.MutationPayload, rt *intruntime.Runtime) error {
	module, ok := payload.StringValue(orgmodule.FieldModule)
	if !ok {
		module, ok = payload.OldStringValue(orgmodule.FieldModule)
	}

	if ok && module != models.CatalogTrustCenterModule.String() {
		return nil
	}

	return writeTrustCenterAllowlist(inv.Context, inv.Client, rt)
}

// writeTrustCenterAllowlist builds the allowlist and writes it to the allowlist bucket
func writeTrustCenterAllowlist(ctx context.Context, client *entgen.Client, rt *intruntime.Runtime) error {
	bucket := trustCenterConfig.AllowlistBucket
	if bucket == "" {
		return nil
	}

	if _, ok := rt.Registry().RuntimeClient(cloudflare.DefinitionID.ID()); !ok {
		logx.FromContext(ctx).Warn().Msg("cloudflare runtime client is not configured, skipping trust center allowlist write")

		return nil
	}

	allowlist, err := buildTrustCenterAllowlist(ctx, client)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to build trust center allowlist")

		return err
	}

	content, err := jsonx.ToRawMessage(allowlist)
	if err != nil {
		return err
	}

	config, err := jsonx.ToRawMessage(cloudflare.R2ObjectWrite{Bucket: bucket, Key: trustCenterAllowlistKey, Content: content})
	if err != nil {
		return err
	}

	if _, err := rt.ExecuteRuntimeOperation(ctx, cloudflare.DefinitionID.ID(), cloudflare.R2ObjectWriteOp.Name(), config); err != nil {
		return err
	}

	logx.FromContext(ctx).Info().Int("slugs", len(allowlist.Slugs)).Int("hosts", len(allowlist.Hosts)).Msg("trust center allowlist written")

	return nil
}

// buildTrustCenterAllowlist returns the slugs and hostnames of every entitled trust center
func buildTrustCenterAllowlist(ctx context.Context, client *entgen.Client) (trustCenterAllowlist, error) {
	owner := []predicate.Organization{organization.DeletedAtIsNil()}

	if utils.ModulesEnabled(client) {
		owner = append(owner, organization.HasOrgModulesWith(
			orgmodule.Module(models.CatalogTrustCenterModule),
			orgmodule.DeletedAtIsNil(),
			orgmodule.HasOrgSubscriptionWith(
				orgsubscription.Active(true),
				orgsubscription.DeletedAtIsNil(),
			),
		))
	}

	trustCenters, err := client.TrustCenter.Query().
		Where(trustcenter.HasOwnerWith(owner...)).
		Order(trustcenter.BySlug()).
		Select(trustcenter.FieldSlug, trustcenter.FieldCustomDomainID, trustcenter.FieldPreviewDomainID).
		All(ctx)
	if err != nil {
		return trustCenterAllowlist{}, err
	}

	allowlist := trustCenterAllowlist{
		Slugs: lo.FilterMap(trustCenters, func(tc *entgen.TrustCenter, _ int) (string, bool) {
			return tc.Slug, tc.Slug != ""
		}),
		Hosts: []string{},
	}

	domainIDs := lo.Uniq(lo.Compact(lo.FlatMap(trustCenters, func(tc *entgen.TrustCenter, _ int) []string {
		return []string{lo.FromPtr(tc.CustomDomainID), tc.PreviewDomainID}
	})))
	if len(domainIDs) == 0 {
		return allowlist, nil
	}

	hosts, err := client.CustomDomain.Query().
		Where(customdomain.IDIn(domainIDs...)).
		Select(customdomain.FieldCnameRecord).
		Strings(ctx)
	if err != nil {
		return trustCenterAllowlist{}, err
	}

	allowlist.Hosts = lo.Map(hosts, func(host string, _ int) string {
		return strings.ToLower(host)
	})

	slices.Sort(allowlist.Hosts)

	return allowlist, nil
}
