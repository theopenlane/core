package vulnintel

// Config configures vulnerability enrichment
type Config struct {
	// MaxLookups caps the OSV lookups one enrichment makes, the rest wait for a later run while cached advisories keep applying
	MaxLookups int `json:"maxlookups" koanf:"maxlookups" default:"500" jsonschema:"default=500,description=Maximum OSV advisory lookups per enrichment run"`
}
