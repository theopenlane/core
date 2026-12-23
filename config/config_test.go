package config

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestLoadDevExampleEnablesEventRuntime(t *testing.T) {
	cfgFile := "config-dev.example.yaml"

	conf, err := Load(&cfgFile)
	if err != nil {
		t.Fatalf("unexpected error loading %s: %v", cfgFile, err)
	}

	if !conf.Workflows.Enabled {
		t.Fatalf("expected workflows to be enabled in %s", cfgFile)
	}

	if !conf.Gala.Enabled {
		t.Fatalf("expected gala to be enabled in %s", cfgFile)
	}
}

func TestLoadWorkflowsRequireGala(t *testing.T) {
	cases := []struct {
		name      string
		workflows string
		gala      string
		expected  error
	}{
		{name: "workflows without gala", workflows: "true", gala: "false", expected: ErrWorkflowsRequireGala},
		{name: "workflows with gala", workflows: "true", gala: "true"},
		{name: "gala without workflows", workflows: "false", gala: "true"},
		{name: "both disabled", workflows: "false", gala: "false"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CORE_WORKFLOWS_ENABLED", tc.workflows)
			t.Setenv("CORE_GALA_ENABLED", tc.gala)

			cfgFile := filepath.Join(t.TempDir(), "config.yaml")

			if _, err := Load(&cfgFile); !errors.Is(err, tc.expected) {
				t.Fatalf("expected error %v, got %v", tc.expected, err)
			}
		})
	}
}
