package genhelpers

import (
	"fmt"
	"path/filepath"
	"strings"
)

// SchemaFiles returns the ent schema files at schemaPath, leaving out mixins and defaults
func SchemaFiles(schemaPath string) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(schemaPath, "*.go"))
	if err != nil {
		return nil, fmt.Errorf("finding schema files: %w", err)
	}

	var schemaFiles []string

	for _, file := range files {
		name := filepath.Base(file)
		if strings.Contains(name, "mixin") || strings.Contains(name, "default") {
			continue
		}

		schemaFiles = append(schemaFiles, file)
	}

	return schemaFiles, nil
}
