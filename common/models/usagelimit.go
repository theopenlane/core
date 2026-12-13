package models

// UsageLimitMatch narrows a usage limit to the rows or events whose field holds one of the listed values, such as storage_provider in [s3, r2]
type UsageLimitMatch struct {
	// Field is the name of the field the predicate reads
	Field string `json:"field"`
	// In is the set of accepted values, compared as strings
	In []string `json:"in"`
	// Negate accepts every value except the ones listed
	Negate bool `json:"negate,omitempty"`
}
