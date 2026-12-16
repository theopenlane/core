package directives

import (
	"go/ast"
	"slices"

	"entgo.io/ent/entc/load"

	"github.com/theopenlane/core/v2/fga/generate/schemaparse"
)

// agentExcludedCalls are the policy calls that deny OAuth applications, by package and function
var agentExcludedCalls = map[string][]string{
	"policy": {"WithDenyAppMutations", "WithDenyOAuthApp"},
	"rule":   {"DenyIfOAuthApp"},
}

// isAgentExcluded reports whether the schema's Policy calls one of agentExcludedCalls
func isAgentExcluded(schema *load.Schema) bool {
	body := schemaparse.ParsePolicyBody(schema)
	if body == nil {
		return false
	}

	finder := &agentExcludedFinder{}
	ast.Walk(finder, body)

	return finder.found
}

// agentExcludedFinder walks a function body until it finds one of agentExcludedCalls
type agentExcludedFinder struct {
	found bool
}

// Visit stops the walk once a call is found
func (f *agentExcludedFinder) Visit(n ast.Node) ast.Visitor {
	if f.found || isAgentExcludedCall(n) {
		f.found = true

		return nil
	}

	return f
}

// isAgentExcludedCall reports whether n is a call to one of agentExcludedCalls
func isAgentExcludedCall(n ast.Node) bool {
	call, ok := n.(*ast.CallExpr)
	if !ok {
		return false
	}

	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}

	pkg, ok := sel.X.(*ast.Ident)

	return ok && slices.Contains(agentExcludedCalls[pkg.Name], sel.Sel.Name)
}
