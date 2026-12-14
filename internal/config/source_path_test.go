package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSourcePathTracksLoadedConfig(t *testing.T) {
	// Serial: each case changes the process working directory.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(root, "child")
	if err := os.Mkdir(child, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, ".cclintrc.json")
	if err := os.WriteFile(path, []byte(`{"sourcePath":"spoofed"}`), 0644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, cwd, argument, want string }{
		{"automatic", root, "", path},
		{"ancestor", child, "", path},
		{"explicit relative", child, "..", path},
		{"explicit absent", root, "child", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(tc.cwd)
			cfg, err := LoadConfig(tc.argument)
			if err != nil {
				t.Fatal(err)
			}
			if got := cfg.SourcePath(); got != tc.want {
				t.Fatalf("SourcePath() = %q, want %q", got, tc.want)
			}
			data, err := json.Marshal(cfg)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(data), "sourcePath") || strings.Contains(string(data), tc.want) && tc.want != "" {
				t.Fatalf("configuration provenance serialized: %s", data)
			}
		})
	}
}
