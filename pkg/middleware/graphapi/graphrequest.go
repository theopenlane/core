package graphapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"slices"

	echo "github.com/theopenlane/echox"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

const (
	queryEndpoint        = "/query"
	historyQueryEndpoint = "/history/query"
)

// IsGraphQLRequest reports whether the request is for the GraphQL or history GraphQL API
func IsGraphQLRequest(c echo.Context) bool {
	path := c.Request().URL.Path

	return path == queryEndpoint || path == historyQueryEndpoint
}

// CheckGraphReadRequest checks if the incoming GraphQL request is a read-only query via POST
// this can be used to conditionally skip middleware like CSRF for read-only queries
func CheckGraphReadRequest(c echo.Context) bool {
	req := c.Request()

	if req.URL.Path != queryEndpoint && req.URL.Path != historyQueryEndpoint {
		return false
	}

	var queryStr, operationName string

	switch req.Method {
	case http.MethodOptions, http.MethodGet:
		return true
	case http.MethodPost:
		if req.Body == nil {
			// no body, unable to determine, so do not skip
			return false
		}

		// read and buffer the body
		bodyBytes, err := io.ReadAll(req.Body)
		if err != nil {
			return false
		}

		// restore body so downstream handlers/middleware can read it
		req.Body.Close()
		req.Body = io.NopCloser(bytes.NewReader(bodyBytes))

		var payload struct {
			Query         string `json:"query"`
			OperationName string `json:"operationName"`
		}

		if err := json.Unmarshal(bodyBytes, &payload); err != nil {
			// if its not valid, just return false
			return false
		}

		queryStr = payload.Query
		operationName = payload.OperationName
	default:
		return false
	}

	return detectGraphQLOperationType(queryStr, operationName)
}

// detectGraphQLOperationType parses the query and reports whether the operation that runs is a query or subscription
func detectGraphQLOperationType(query, operationName string) bool {
	doc, err := parser.ParseQuery(&ast.Source{Input: query})
	if err != nil || len(doc.Operations) == 0 {
		return false
	}

	// several operations without a name to pick one is only a read when none of them is a mutation
	if operationName == "" && len(doc.Operations) > 1 {
		return !slices.ContainsFunc(doc.Operations, isMutation)
	}

	op := doc.Operations.ForName(operationName)

	return op != nil && !isMutation(op)
}

// isMutation reports whether op is a mutation
func isMutation(op *ast.OperationDefinition) bool {
	return op.Operation == ast.Mutation
}
