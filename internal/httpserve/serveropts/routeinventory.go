package serveropts

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/cloudflare/cloudflare-go/v7"
	"github.com/cloudflare/cloudflare-go/v7/option"
	"github.com/cloudflare/cloudflare-go/v7/rulesets"
	"github.com/samber/lo"
	"github.com/theopenlane/logx"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/httpserve/handlers"
	"github.com/theopenlane/core/v2/internal/httpserve/specs"
	slackdef "github.com/theopenlane/core/v2/internal/integrations/definitions/slack"
	"github.com/theopenlane/core/v2/internal/integrations/runtime"
	"github.com/theopenlane/core/v2/internal/integrations/types"
	"github.com/theopenlane/core/v2/pkg/urlx"
)

const (
	// routeInventoryHostSeparator ends the host clause leading the embedded route inventory expression
	routeInventoryHostSeparator = " and "
	// routeInventoryHostClause scopes the route inventory expression to the configured api host
	routeInventoryHostClause = "http.host eq %q" + routeInventoryHostSeparator + "%s"
	// routeInventoryTimeout bounds the startup reconciliation
	routeInventoryTimeout = 30 * time.Second
)

// WithRouteInventory reconciles the Cloudflare route inventory rule before the server starts, skipped in dev mode
func WithRouteInventory(ctx context.Context) ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		cfg := s.Config.Settings.Cloudflare
		if !cfg.RouteInventory.Enabled || s.Config.Settings.Server.Dev {
			return
		}

		syncCtx, cancel := context.WithTimeout(ctx, routeInventoryTimeout)
		defer cancel()

		syncErr := syncRouteInventory(syncCtx, cfg)
		if syncErr == nil {
			return
		}

		logx.FromContext(ctx).Error().Err(syncErr).Str("host", cfg.RouteInventory.Host).Msg("route inventory: failed to sync cloudflare rule")

		if err := notifyRouteInventoryFailure(ctx, s.Config.Handler.IntegrationsRuntime, cfg.RouteInventory.Host, syncErr); err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("route inventory: failed to dispatch sync failure slack notification")
		}
	})
}

// syncRouteInventory creates or updates the Cloudflare rule from the embedded route inventory expression
func syncRouteInventory(ctx context.Context, cfg handlers.CloudflareConfig) error {
	host, err := urlx.NormalizeHostname(cfg.RouteInventory.Host)
	if err != nil {
		return fmt.Errorf("resolve api host: %w", err)
	}

	_, routes, _ := strings.Cut(strings.TrimSpace(specs.RouteInventory), routeInventoryHostSeparator)
	expression := fmt.Sprintf(routeInventoryHostClause, host, routes)
	zoneID := cfg.RouteInventory.ZoneID

	client := cloudflare.NewClient(option.WithAPIToken(cfg.APIToken))

	entrypoint, err := client.Rulesets.Phases.Get(ctx, rulesets.PhaseHTTPRequestFirewallCustom, rulesets.PhaseGetParams{ZoneID: cloudflare.F(zoneID)})
	if err != nil {
		return fmt.Errorf("get custom rules: %w", err)
	}

	existing, found := lo.Find(entrypoint.Rules, func(rule rulesets.PhaseGetResponseRule) bool {
		return rule.Description == cfg.RouteInventory.RuleName
	})

	action := cfg.RouteInventory.Action

	switch {
	case !found:
		body := rulesets.RuleNewParamsBody{
			Action:      cloudflare.F(rulesets.RuleNewParamsBodyAction(action)),
			Description: cloudflare.F(cfg.RouteInventory.RuleName),
			Expression:  cloudflare.F(expression),
			Enabled:     cloudflare.F(true),
		}

		if _, err := client.Rulesets.Rules.New(ctx, entrypoint.ID, rulesets.RuleNewParams{ZoneID: cloudflare.F(zoneID), Body: body}); err != nil {
			return fmt.Errorf("create route inventory rule: %w", err)
		}

		logx.FromContext(ctx).Info().Str("host", host).Str("action", action).Msg("route inventory: created cloudflare rule")
	case existing.Expression == expression && string(existing.Action) == action:
		logx.FromContext(ctx).Info().Str("rule_id", existing.ID).Msg("route inventory: cloudflare rule is up to date")
	default:
		body := rulesets.RuleEditParamsBody{
			Action:      cloudflare.F(rulesets.RuleEditParamsBodyAction(action)),
			Description: cloudflare.F(cfg.RouteInventory.RuleName),
			Expression:  cloudflare.F(expression),
			Enabled:     cloudflare.F(existing.Enabled),
		}

		if _, err := client.Rulesets.Rules.Edit(ctx, entrypoint.ID, existing.ID, rulesets.RuleEditParams{ZoneID: cloudflare.F(zoneID), Body: body}); err != nil {
			return fmt.Errorf("update route inventory rule: %w", err)
		}

		logx.FromContext(ctx).Info().Str("rule_id", existing.ID).Msg("route inventory: updated cloudflare rule")
	}

	return nil
}

// notifyRouteInventoryFailure posts the failed reconciliation to the system Slack workspace when one is provisioned
func notifyRouteInventoryFailure(ctx context.Context, rt *runtime.Runtime, host string, cause error) error {
	if rt == nil {
		return nil
	}

	if _, ok := rt.Registry().RuntimeClient(slackdef.DefinitionID.ID()); !ok {
		return nil
	}

	config, err := json.Marshal(slackdef.RouteInventorySyncFailedMessage{Host: host, Error: cause.Error()})
	if err != nil {
		return err
	}

	_, err = rt.Dispatch(ctx, types.DispatchRequest{
		DefinitionID: slackdef.DefinitionID.ID(),
		Operation:    slackdef.RouteInventorySyncFailedOp.Name(),
		Config:       config,
		RunType:      enums.IntegrationRunTypeEvent,
		Runtime:      true,
	})

	return err
}
