package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/samber/lo"
	echo "github.com/theopenlane/echox"
	"github.com/theopenlane/iam/sessions"

	"github.com/theopenlane/core/v2/internal/graphapi"
	graphapihistory "github.com/theopenlane/core/v2/internal/graphapi/history"
	"github.com/theopenlane/core/v2/internal/httpserve/handlers"
	"github.com/theopenlane/core/v2/internal/httpserve/route"
	"github.com/theopenlane/core/v2/internal/httpserve/server"
	"github.com/theopenlane/core/v2/internal/integrations/definitions/catalog"
	"github.com/theopenlane/core/v2/internal/integrations/definitions/email"
	"github.com/theopenlane/core/v2/internal/integrations/registry"
	integrationsruntime "github.com/theopenlane/core/v2/internal/integrations/runtime"
	"github.com/theopenlane/core/v2/pkg/urlx"
)

const (
	inventoryFilename = "openlane.waf.expr"

	// maxExpressionLength is the Cloudflare rule expression character limit
	maxExpressionLength = 4096

	hostField   = "http.host"
	methodField = "http.request.method"
	pathField   = "http.request.uri.path"

	// edgePathPrefix is the path prefix Cloudflare serves from the edge
	edgePathPrefix = "/cdn-cgi/"
	// storagePathPrefix is the path prefix the storage worker serves, covered by its own rule
	storagePathPrefix = "/v1/storage/"
	// paramPattern matches a single path parameter segment
	paramPattern = "[^/]+"
	// wildcardPattern matches the remainder of a wildcard route
	wildcardPattern = ".*"
)

// writeInventory writes the Cloudflare rule expression matching requests outside the served routes
func writeInventory(outputDir, configuredHost string) error {
	host, err := urlx.NormalizeHostname(configuredHost)
	if err != nil {
		return fmt.Errorf("resolve api host: %w", err)
	}

	var routes echo.Routes

	for _, provider := range email.Providers {
		router, err := registerInventoryRoutes(provider)
		if err != nil {
			return err
		}

		routes = append(routes, router.Echo.Router().Routes()...)
	}

	expression := inventoryExpression(host, routes)
	if len(expression) > maxExpressionLength {
		return fmt.Errorf("%w: %d of %d characters", ErrExpressionTooLong, len(expression), maxExpressionLength)
	}

	if err := os.WriteFile(filepath.Join(outputDir, inventoryFilename), []byte(expression+"\n"), specFilePerm); err != nil {
		return fmt.Errorf("write route inventory: %w", err)
	}

	return nil
}

// registerInventoryRoutes builds a router with every production route registered for the given email provider, config-gated and graph routes included
func registerInventoryRoutes(emailProvider string) (*route.Router, error) {
	config := catalog.Config{Email: email.RuntimeEmailConfig{Provider: emailProvider}}

	definitions := registry.New()
	if err := definitions.RegisterAll(catalog.Builders(config, "", false)...); err != nil {
		return nil, fmt.Errorf("register integration definitions: %w", err)
	}

	router := server.NewRouter(server.LogConfig{})
	router.Inventory = true
	router.Handler = &handlers.Handler{
		SessionConfig:       &sessions.SessionConfig{},
		IntegrationsRuntime: integrationsruntime.NewForTesting(definitions),
	}

	if err := route.RegisterRoutes(router); err != nil {
		return nil, fmt.Errorf("register inventory routes: %w", err)
	}

	(&graphapi.Handler{}).Routes(router.Echo.Group(""))
	(&graphapihistory.Handler{}).Routes(router.Echo.Group(""))

	return router, nil
}

// inventoryExpression builds the expression matching any request to host whose method and path is not a registered route
func inventoryExpression(host string, routes echo.Routes) string {
	paths := lo.GroupByMap(routes, func(r echo.RouteInfo) (string, string) {
		return r.Method(), "/" + strings.TrimPrefix(r.Path(), "/")
	})

	methods := lo.Keys(paths)
	slices.Sort(methods)

	clauses := lo.Map(methods, func(method string, _ int) string {
		return fmt.Sprintf("(%s eq %q and (%s))", methodField, method, pathClause(paths[method]))
	})

	return fmt.Sprintf("%s eq %q and not (%s eq %q or starts_with(%s, %q) or starts_with(%s, %q) or %s)", hostField, host, methodField, http.MethodOptions, pathField, edgePathPrefix, pathField, storagePathPrefix, strings.Join(clauses, " or "))
}

// pathClause matches the given route paths, static ones by exact value and parameterized ones by a single regex
func pathClause(paths []string) string {
	paths = lo.Uniq(paths)
	slices.Sort(paths)

	patterns, static := lo.FilterReject(paths, func(path string, _ int) bool {
		return strings.ContainsAny(path, ":*")
	})

	var parts []string

	if len(static) > 0 {
		quoted := lo.Map(static, func(path string, _ int) string { return strconv.Quote(path) })
		parts = append(parts, fmt.Sprintf("%s in {%s}", pathField, strings.Join(quoted, " ")))
	}

	if len(patterns) > 0 {
		parts = append(parts, fmt.Sprintf(`%s matches r"^(?:%s)$"`, pathField, strings.Join(lo.Map(patterns, pathPattern), "|")))
	}

	return strings.Join(parts, " or ")
}

// pathPattern converts an echo route path into an unanchored regex
func pathPattern(path string, _ int) string {
	segments := lo.Map(strings.Split(path, "/"), func(segment string, _ int) string {
		switch {
		case strings.HasPrefix(segment, ":"):
			return paramPattern
		case segment == "*":
			return wildcardPattern
		default:
			return regexp.QuoteMeta(segment)
		}
	})

	return strings.Join(segments, "/")
}
