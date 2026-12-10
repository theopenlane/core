package placeholder

import (
	"encoding/json"
	"maps"
	"regexp"
	"strconv"
	"time"
)

// variablePattern matches a {{name}} placeholder, optionally offset by days as {{name+14}} or {{name-3}}, and optionally
// carrying a default as {{name|default}}, the default kept with its leading bar
var variablePattern = regexp.MustCompile(`\{\{([A-Za-z][A-Za-z0-9_.]*)([+-]\d+)?(\|[^{}]*)?\}\}`)

// conditionalPattern matches a {{#if name}} ... {{/if}} block whose tags each sit on their own line, spaces around a
// tag allowed, nesting is not supported
var conditionalPattern = regexp.MustCompile(`(?ms)^[ \t]*\{\{#if ([A-Za-z][A-Za-z0-9_.]*)\}\}[ \t]*\r?\n(.*?)^[ \t]*\{\{/if\}\}[ \t]*(?:\r?\n|\z)`)

// Variables are the values that fill {{name}}, {{name+N}} and {{name|default}} placeholders
type Variables map[string]string

// Conditions are the on or off values that keep or drop {{#if name}} blocks
type Conditions map[string]bool

// Render keeps the body of each {{#if name}} block that is on or not set, drops the blocks that are off, and removes the tag lines
func (c Conditions) Render(doc string) string {
	return conditionalPattern.ReplaceAllStringFunc(doc, c.renderBlock)
}

// renderBlock returns what one conditional block renders to
func (c Conditions) renderBlock(block string) string {
	match := conditionalPattern.FindStringSubmatch(block)

	if enabled, ok := c[match[1]]; ok && !enabled {
		return ""
	}

	return match[2]
}

// With returns the variables with overrides layered on top, leaving both inputs unchanged
func (v Variables) With(overrides Variables) Variables {
	merged := maps.Clone(v)
	if merged == nil {
		merged = Variables{}
	}

	maps.Copy(merged, overrides)

	return merged
}

// Fill replaces every placeholder in doc with the variable's value escaped for a JSON string, moved by the placeholder's
// day offset when it has one, or its default when unset, leaving an unset placeholder without a default unchanged
func (v Variables) Fill(doc string) string {
	return variablePattern.ReplaceAllStringFunc(doc, filler{variables: v, escape: JSONStringContent}.fillValue)
}

// FillText replaces placeholders the same way as Fill but inserts values as they are, for text documents such as markdown
func (v Variables) FillText(doc string) string {
	return variablePattern.ReplaceAllStringFunc(doc, filler{variables: v, escape: unescaped}.fillValue)
}

// filler resolves placeholders against variables, passing each value through escape
type filler struct {
	variables Variables
	escape    func(string) string
}

// fillValue returns the value one placeholder resolves to
func (f filler) fillValue(placeholder string) string {
	match := variablePattern.FindStringSubmatch(placeholder)

	if value, ok := f.variables[match[1]]; ok {
		return offsetValue(placeholder, f.escape(value), match[2])
	}

	if match[3] == "" {
		return placeholder
	}

	return match[3][1:]
}

// unescaped returns value unchanged
func unescaped(value string) string {
	return value
}

// offsetValue returns the escaped value, moved by offset days when there is one, leaving the placeholder
// unchanged when value is not a date or the offset does not parse
func offsetValue(placeholder, value, offset string) string {
	if offset == "" {
		return value
	}

	day, err := time.Parse(time.DateOnly, value)
	if err != nil {
		return placeholder
	}

	days, err := strconv.Atoi(offset)
	if err != nil {
		return placeholder
	}

	return day.AddDate(0, 0, days).Format(time.DateOnly)
}

// JSONStringContent escapes value for use inside a JSON string, so a filled value cannot break the document it lands in
func JSONStringContent(value string) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return ""
	}

	return string(encoded[1 : len(encoded)-1])
}
