package main

import (
	"os"
	"path/filepath"
	"testing"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

func TestSchemaFile(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, schemaDir)

	assert.NilError(t, os.MkdirAll(dir, 0o750))
	assert.NilError(t, os.WriteFile(filepath.Join(dir, "accessgrant.go"), []byte("package schema\n\ntype AccessGrant struct{}\n"), 0o600))
	assert.NilError(t, os.WriteFile(filepath.Join(dir, "trustcenterdocument.go"), []byte("package schema\n\ntype TrustCenterDoc struct{}\n"), 0o600))

	tests := []struct {
		name    string
		entity  string
		want    string
		wantErr bool
	}{
		{name: "file named after the entity", entity: "AccessGrant", want: "accessgrant.go"},
		{name: "file found by its type declaration", entity: "TrustCenterDoc", want: "trustcenterdocument.go"},
		{name: "no file declares the entity", entity: "Missing", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rel, err := schemaFile(root, tt.entity)
			if tt.wantErr {
				assert.Check(t, err != nil)

				return
			}

			assert.NilError(t, err)
			assert.Check(t, is.Equal(filepath.Join(schemaDir, tt.want), rel))
		})
	}
}
