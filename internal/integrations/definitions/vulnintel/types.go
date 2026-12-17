package vulnintel

// Config configures vulnerability enrichment
type Config struct {
	// MaxPerRun caps the OSV lookups one enrichment makes, the rest wait for a later run while cached advisories keep applying
	MaxPerRun int `json:"maxperrun" koanf:"maxperrun" default:"500" jsonschema:"default=500,description=Maximum OSV advisory lookups per enrichment run"`
}
