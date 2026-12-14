package storage_test

import (
	"testing"

	"github.com/theopenlane/core/v2/pkg/objects/storage"
	"github.com/theopenlane/core/v2/pkg/placeholder"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

func TestParseFrontmatter(t *testing.T) {
	tests := []struct {
		name          string
		input         string
		expectedFM    *storage.Frontmatter
		expectedBody  string
		expectedError bool
	}{
		{
			name:  "valid frontmatter with content",
			input: "---\ntitle: Test Title\nopenlane_id: 01K9P6G47035WRQ6967THJRFYA\n---\n\n# Main Content\n\nThis is the body.",
			expectedFM: &storage.Frontmatter{
				Title: "Test Title",
			},
			expectedBody:  "# Main Content\n\nThis is the body.",
			expectedError: false,
		},
		{
			name:          "no frontmatter",
			input:         "# Just Content\n\nNo frontmatter here.",
			expectedFM:    nil,
			expectedBody:  "# Just Content\n\nNo frontmatter here.",
			expectedError: false,
		},
		{
			name:          "incomplete frontmatter - only one separator",
			input:         "---\ntitle: Test\n\nContent without closing separator",
			expectedFM:    nil,
			expectedBody:  "---\ntitle: Test\n\nContent without closing separator",
			expectedError: false,
		},
		{
			name:  "empty frontmatter",
			input: "---\n---\n\nContent after empty frontmatter",
			expectedFM: &storage.Frontmatter{
				Title: "",
			},
			expectedBody:  "Content after empty frontmatter",
			expectedError: false,
		},
		{
			name:  "frontmatter with only title",
			input: "---\ntitle: Only Title\n---\n\nBody content",
			expectedFM: &storage.Frontmatter{
				Title: "Only Title",
			},
			expectedBody:  "Body content",
			expectedError: false,
		},
		{
			name:  "frontmatter with extra fields",
			input: "---\nopenlane_id: 01K9P6G47035WRQ6967THJRFYA\n---\n\nBody content",
			expectedFM: &storage.Frontmatter{
				Title: "",
			},
			expectedBody:  "Body content",
			expectedError: false,
		},
		{
			name:          "invalid yaml in frontmatter",
			input:         "---\ntitle: Test\ninvalid: [unclosed\n---\n\nContent",
			expectedFM:    nil,
			expectedBody:  "",
			expectedError: true,
		},
		{
			name:  "frontmatter with extra whitespace",
			input: "---\n  title: Spaced Title  \n  openlane_id: spaced-id  \n---\n\n  Body with spaces  \n",
			expectedFM: &storage.Frontmatter{
				Title: "Spaced Title",
			},
			expectedBody:  "Body with spaces",
			expectedError: false,
		},
		{
			name:          "content starting with --- but not frontmatter",
			input:         "--- This is not YAML frontmatter\nJust regular content",
			expectedFM:    nil,
			expectedBody:  "--- This is not YAML frontmatter\nJust regular content",
			expectedError: false,
		},
		{
			name:  "empty body after frontmatter",
			input: "---\ntitle: Test\n---\n",
			expectedFM: &storage.Frontmatter{
				Title: "Test",
			},
			expectedBody:  "",
			expectedError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fm, body, err := storage.ParseFrontmatter([]byte(tt.input))

			if tt.expectedError {
				assert.Assert(t, err != nil)
				return
			}

			assert.NilError(t, err)

			if tt.expectedFM == nil {
				assert.Check(t, is.Nil(fm))
			} else {
				assert.Assert(t, fm != nil)
				assert.Check(t, is.Equal(tt.expectedFM.Title, fm.Title))
			}

			assert.Check(t, is.Equal(tt.expectedBody, string(body)))
		})
	}
}

func TestFrontmatterFill(t *testing.T) {
	tests := []struct {
		name              string
		input             string
		known             placeholder.Variables
		expectedVariables []storage.TemplateVariable
		expected          string
	}{
		{
			name: "variables and conditional blocks",
			input: `---
title: Access Control Policy
variables:
  - key: exception_approver
    question: "Who approves exceptions to this policy?"
    hint: "approver of exceptions, e.g., {{company_name}} IT Manager"
    type: text
    default: "IT Manager"
  - key: access_removal_hours
    question: "Within how many hours is access removed?"
    type: select
    options:
      - "24"
      - "48"
    default: 24
  - key: uses_vpn
    question: "Do you require a VPN?"
    type: boolean
    default: true
  - key: uses_masking
    question: "Do you mask data?"
    type: boolean
    default: no
  - key: admin_network
    question: "Must admins use a dedicated network?"
    type: boolean
---
Ask the {{exception_approver}}. Remove access within {{access_removal_hours}} hours.
{{#if uses_vpn}}
* use a VPN
{{/if}}
{{#if uses_masking}}
* mask data
{{/if}}
{{#if admin_network}}
* dedicated network
{{/if}}
{{#if undeclared}}
* kept
{{/if}}
{{unknown}} stays`,
			known: placeholder.Variables{"company_name": "Acme"},
			expectedVariables: []storage.TemplateVariable{
				{Key: "exception_approver", Question: "Who approves exceptions to this policy?", Hint: "approver of exceptions, e.g., {{company_name}} IT Manager", Type: "text", Default: "IT Manager"},
				{Key: "access_removal_hours", Question: "Within how many hours is access removed?", Type: "select", Options: []string{"24", "48"}, Default: "24"},
				{Key: "uses_vpn", Question: "Do you require a VPN?", Type: "boolean", Default: "true"},
				{Key: "uses_masking", Question: "Do you mask data?", Type: "boolean", Default: "no"},
				{Key: "admin_network", Question: "Must admins use a dedicated network?", Type: "boolean"},
			},
			expected: `Ask the &lt;approver of exceptions, e.g., Acme IT Manager&gt;. Remove access within 24 hours.
* use a VPN
* kept
{{unknown}} stays`,
		},
		{
			name: "frontmatter without variables is unchanged",
			input: `---
title: Access Control Policy
satisfies:
  SOC 2:
    - CC6.1
tags:
  - security
---
{{company_name}} reviews access on a {{frequency}} basis, escalating to &lt;IR Team&gt;.`,
			expected: "{{company_name}} reviews access on a {{frequency}} basis, escalating to &lt;IR Team&gt;.",
		},
		{
			name: "variable without hint or default keeps its placeholder",
			input: `---
title: Access Control Policy
variables:
  - key: owner
    question: "Who owns this policy?"
    type: text
---
Owned by {{owner}}, or {{owner|the CISO}}.`,
			expectedVariables: []storage.TemplateVariable{
				{Key: "owner", Question: "Who owns this policy?", Type: "text"},
			},
			expected: "Owned by {{owner}}, or the CISO.",
		},
		{
			name: "known values win over declared variables",
			input: `---
title: Access Control Policy
variables:
  - key: company_name
    question: "What is your company called?"
    type: text
    default: "Example Co"
  - key: monitoring_team
    question: "Who monitors incidents?"
    type: text
    default: "{{company_name}} Support Team"
---
{{monitoring_team}} works for {{company_name}}.`,
			known: placeholder.Variables{"company_name": "Acme"},
			expectedVariables: []storage.TemplateVariable{
				{Key: "company_name", Question: "What is your company called?", Type: "text", Default: "Example Co"},
				{Key: "monitoring_team", Question: "Who monitors incidents?", Type: "text", Default: "{{company_name}} Support Team"},
			},
			expected: "Acme Support Team works for Acme.",
		},
		{
			name: "known values toggle conditional blocks",
			input: `---
title: Information Security Policy
variables:
  - key: uses_vpn
    question: "Do you require a VPN?"
    type: boolean
    default: true
  - key: uses_masking
    question: "Do you mask data?"
    type: boolean
    default: false
---
{{#if uses_vpn}}
* use a VPN
{{/if}}
{{#if uses_masking}}
* mask data
{{/if}}`,
			known: placeholder.Variables{"uses_vpn": "false", "uses_masking": "true"},
			expectedVariables: []storage.TemplateVariable{
				{Key: "uses_vpn", Question: "Do you require a VPN?", Type: "boolean", Default: "true"},
				{Key: "uses_masking", Question: "Do you mask data?", Type: "boolean", Default: "false"},
			},
			expected: "* mask data\n",
		},
		{
			name:     "no frontmatter is unchanged",
			input:    "{{company_name}} reviews access on a {{frequency}} basis.",
			expected: "{{company_name}} reviews access on a {{frequency}} basis.",
		},
		{
			name:     "no frontmatter fills known values",
			input:    "{{company_name}} reviews access on a {{frequency}} basis.",
			known:    placeholder.Variables{"company_name": "Acme"},
			expected: "Acme reviews access on a {{frequency}} basis.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fm, body, err := storage.ParseFrontmatter([]byte(tt.input))
			assert.NilError(t, err)

			if fm != nil {
				assert.Check(t, is.DeepEqual(tt.expectedVariables, fm.Variables))
			}

			assert.Check(t, is.Equal(tt.expected, fm.Fill(string(body), tt.known)))
		})
	}
}
