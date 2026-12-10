package storage

import (
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/theopenlane/core/v2/pkg/placeholder"
)

// Frontmatter represents the front matter metadata in a markdown file
// only Title is supported for now, but will be extended in the future
type Frontmatter struct {
	// OpenlaneID is the unique identifier for the document in Openlane platform, used for syncing
	OpenlaneID string `yaml:"openlane_id"`

	// Title of the document
	Title string `yaml:"title"`
	// Status of the document
	Status string `yaml:"status"`
	// Tags associated with the document
	Tags []string `yaml:"tags"`
	// Revision of the document
	Revision string `yaml:"revision"`
	// Satisfies lists the standards or requirements that this document satisfies
	Satisfies map[string][]string `yaml:"satisfies"`
	// Variables are the template placeholders the document declares, with their defaults
	Variables []TemplateVariable `yaml:"variables"`
}

// TemplateVariable is a fill-in declared in a template's frontmatter
type TemplateVariable struct {
	// Key is the placeholder name used as {{key}} in the body
	Key string `yaml:"key"`
	// Question is the prompt shown when asking for a value
	Question string `yaml:"question"`
	// Hint is the fill-in prompt shown in an imported document, such as "approver of exceptions, e.g., IT Manager"
	Hint string `yaml:"hint"`
	// Type is text, select, or boolean
	Type string `yaml:"type"`
	// Options are the allowed values for a select
	Options []string `yaml:"options"`
	// Default is used when no value is provided, true or false for a boolean
	Default string `yaml:"default"`
}

// variableTypeBoolean is the TemplateVariable type that toggles {{#if key}} blocks
const variableTypeBoolean = "boolean"

// Fill renders the declared variables in body for an imported document, each {{key}} becomes its <hint> fill-in
// prompt, or its default when there is no hint, and {{#if key}} blocks follow their boolean default
func (fm *Frontmatter) Fill(body string) string {
	if fm == nil {
		return body
	}

	values := placeholder.Variables{}
	conditions := placeholder.Conditions{}

	for _, v := range fm.Variables {
		if v.Type == variableTypeBoolean {
			enabled, err := strconv.ParseBool(v.Default)
			conditions[v.Key] = err == nil && enabled

			continue
		}

		switch {
		case v.Hint != "":
			values[v.Key] = "&lt;" + v.Hint + "&gt;"
		case v.Default != "":
			values[v.Key] = v.Default
		}
	}

	return values.FillText(conditions.Render(body))
}

// ParseFrontmatter extracts YAML frontmatter and returns (metadata, content, error)
func ParseFrontmatter(input []byte) (*Frontmatter, []byte, error) {
	content := string(input)
	if !strings.HasPrefix(content, "---") {
		// no frontmatter present
		return nil, input, nil
	}

	// split into maximum 3 part by the `---` delimiter
	// first part is empty (before first ---)
	// second part is the frontmatter
	// third part is the content
	numParts := 3

	parts := strings.SplitN(content, "---", numParts)
	if len(parts) < numParts {
		return nil, input, nil
	}

	var fm Frontmatter
	if err := yaml.Unmarshal([]byte(parts[1]), &fm); err != nil {
		return nil, nil, err
	}

	body := strings.TrimSpace(parts[2])
	return &fm, []byte(body), nil
}
