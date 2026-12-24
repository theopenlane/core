package vulnintel

// Config configures vulnerability enrichment
type Config struct {
	// MaxLookups caps the OSV lookups one enrichment makes, the rest wait for a later run while cached advisories keep applying
	MaxLookups int `json:"maxlookups" koanf:"maxlookups" default:"500" jsonschema:"default=500,description=Maximum OSV advisory lookups per enrichment run"`
	// MirrorEnabled turns on the OSV mirror sync, which also needs the objectstore runtime bucket provisioned
	MirrorEnabled bool `json:"mirrorenabled" koanf:"mirrorenabled" default:"false" jsonschema:"default=false,description=Seed and sync the OSV mirror in the objectstore runtime bucket"`
}

// mirrored reports whether the OSV mirror is enabled and its bucket is provisioned
func (c Config) mirrored(bucketProvisioned bool) bool {
	return c.MirrorEnabled && bucketProvisioned
}
