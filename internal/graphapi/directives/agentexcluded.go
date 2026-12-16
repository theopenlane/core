package directives

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
)

// agentExcludedCalls are the policy calls that deny OAuth applications, by package and function
var agentExcludedCalls = map[string][]string{
	"policy": {"WithDenyAppMutations", "WithDenyOAuthApp"},
	"rule":   {"DenyIfOAuthApp"},
}

// ParseAgentExcluded returns the schemas whose Policy denies OAuth applications, read from the schema files at schemaPath
func ParseAgentExcluded(schemaPath string) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(schemaPath, "*.go"))
	if err != nil {
		return nil, fmt.Errorf("finding schema files: %w", err)
	}

	var schemas []string

	for _, path := range files {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return nil, fmt.Errorf("parsing schema file %s: %w", path, err)
		}

		for _, decl := range file.Decls {
			if name, ok := agentExcludedSchema(decl); ok {
				schemas = append(schemas, name)
			}
		}
	}

	return schemas, nil
}

// agentExcludedSchema returns the receiver of a Policy method that calls one of agentExcludedCalls
func agentExcludedSchema(decl ast.Decl) (string, bool) {
	fn, ok := decl.(*ast.FuncDecl)
	if !ok || fn.Name.Name != "Policy" || fn.Recv == nil || len(fn.Recv.List) == 0 || fn.Body == nil {
		return "", false
	}

	receiver, ok := fn.Recv.List[0].Type.(*ast.Ident)
	if !ok {
		return "", false
	}

	finder := &agentExcludedFinder{}
	ast.Walk(finder, fn.Body)

	return receiver.Name, finder.found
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
