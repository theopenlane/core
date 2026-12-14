package graphapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	echo "github.com/theopenlane/echox"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

func TestIsGraphQLRequest(t *testing.T) {
	tests := []struct {
		path string
		want bool
	}{
		{path: queryEndpoint, want: true},
		{path: historyQueryEndpoint, want: true},
		{path: "/v1/organizations", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			c := echo.New().NewContext(httptest.NewRequest(http.MethodPost, tt.path, nil), httptest.NewRecorder())
			assert.Check(t, is.Equal(IsGraphQLRequest(c), tt.want))
		})
	}
}

func TestDetectGraphQLOperationType(t *testing.T) {
	tests := []struct {
		name     string
		query    string
		expected bool
	}{
		{
			name:     "mutation operation",
			query:    "mutation CreateUser { createUser(input: {name: \"John\"}) { id } }",
			expected: false,
		},
		{
			name:     "mutation with leading whitespace",
			query:    "   mutation CreateUser { createUser(input: {name: \"John\"}) { id } }",
			expected: false,
		},
		{
			name:     "mutation uppercase",
			query:    "MUTATION CreateUser { createUser(input: {name: \"John\"}) { id } }",
			expected: false,
		},
		{
			name:     "subscription operation",
			query:    "subscription MessageAdded { messageAdded { id content } }",
			expected: true,
		},
		{
			name:     "subscription with leading whitespace",
			query:    "\t\nsubscription MessageAdded { messageAdded { id content } }",
			expected: true,
		},
		{
			name:     "subscription uppercase",
			query:    "SUBSCRIPTION MessageAdded { messageAdded { id content } }",
			expected: false,
		},
		{
			name:     "query operation",
			query:    "query GetUser { user(id: \"123\") { name email } }",
			expected: true,
		},
		{
			name:     "query with leading whitespace",
			query:    "  query GetUser { user(id: \"123\") { name email } }",
			expected: true,
		},
		{
			name:     "query uppercase",
			query:    "QUERY GetUser { user(id: \"123\") { name email } }",
			expected: false,
		},
		{
			name:     "anonymous query",
			query:    "{ user(id: \"123\") { name email } }",
			expected: true,
		},
		{
			name:     "anonymous query with whitespace",
			query:    "  { user(id: \"123\") { name email } }  ",
			expected: true,
		},
		{
			name:     "empty string",
			query:    "",
			expected: false,
		},
		{
			name:     "whitespace only",
			query:    "   \t\n  ",
			expected: false,
		},
		{
			name:     "invalid operation type",
			query:    "invalid { user { id } }",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := detectGraphQLOperationType(tt.query, "")
			assert.Check(t, is.Equal(tt.expected, result))
		})
	}
}
