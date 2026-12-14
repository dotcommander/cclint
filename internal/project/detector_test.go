package project

import (
	"os"
	"path/filepath"
	"testing"
)

// TestFindProjectRoot tests project root detection climbing up directory tree
func TestFindProjectRoot(t *testing.T) {
	tests := []struct {
		name        string
		setupFunc   func(t *testing.T) (string, string) // returns (startPath, expectedRoot)
		wantErr     bool
		expectFound bool
	}{
		{
			name: "finds root with .git directory",
			setupFunc: func(t *testing.T) (string, string) {
				tmpDir := t.TempDir()
				gitDir := filepath.Join(tmpDir, ".git")
				if err := os.Mkdir(gitDir, 0755); err != nil {
					t.Fatalf("failed to create .git: %v", err)
				}
				subDir := filepath.Join(tmpDir, "src", "pkg")
				if err := os.MkdirAll(subDir, 0755); err != nil {
					t.Fatalf("failed to create subdirectory: %v", err)
				}
				return subDir, tmpDir
			},
			expectFound: true,
		},
		{
			name: "finds root with .claude directory",
			setupFunc: func(t *testing.T) (string, string) {
				tmpDir := t.TempDir()
				claudeDir := filepath.Join(tmpDir, ".claude")
				if err := os.Mkdir(claudeDir, 0755); err != nil {
					t.Fatalf("failed to create .claude: %v", err)
				}
				subDir := filepath.Join(tmpDir, "nested", "deep")
				if err := os.MkdirAll(subDir, 0755); err != nil {
					t.Fatalf("failed to create subdirectory: %v", err)
				}
				return subDir, tmpDir
			},
			expectFound: true,
		},
		{
			name: "finds root with go.mod",
			setupFunc: func(t *testing.T) (string, string) {
				tmpDir := t.TempDir()
				goMod := filepath.Join(tmpDir, "go.mod")
				if err := os.WriteFile(goMod, []byte("module test"), 0644); err != nil {
					t.Fatalf("failed to create go.mod: %v", err)
				}
				subDir := filepath.Join(tmpDir, "internal")
				if err := os.MkdirAll(subDir, 0755); err != nil {
					t.Fatalf("failed to create subdirectory: %v", err)
				}
				return subDir, tmpDir
			},
			expectFound: true,
		},
		{
			name: "finds root with package.json",
			setupFunc: func(t *testing.T) (string, string) {
				tmpDir := t.TempDir()
				pkgJSON := filepath.Join(tmpDir, "package.json")
				if err := os.WriteFile(pkgJSON, []byte("{}"), 0644); err != nil {
					t.Fatalf("failed to create package.json: %v", err)
				}
				subDir := filepath.Join(tmpDir, "src", "components")
				if err := os.MkdirAll(subDir, 0755); err != nil {
					t.Fatalf("failed to create subdirectory: %v", err)
				}
				return subDir, tmpDir
			},
			expectFound: true,
		},
		{
			name: "no project root - returns start path",
			setupFunc: func(t *testing.T) (string, string) {
				tmpDir := t.TempDir()
				subDir := filepath.Join(tmpDir, "no-markers")
				if err := os.MkdirAll(subDir, 0755); err != nil {
					t.Fatalf("failed to create subdirectory: %v", err)
				}
				return subDir, subDir
			},
			expectFound: false,
		},
		{
			name: "start from current directory",
			setupFunc: func(t *testing.T) (string, string) {
				// Use actual current directory which should have go.mod
				cwd, err := os.Getwd()
				if err != nil {
					t.Fatalf("failed to get current directory: %v", err)
				}
				// Navigate up to find project root
				projectRoot := cwd
				for {
					found, err := isProjectRoot(projectRoot)
					if err != nil {
						t.Fatal(err)
					}
					if found {
						break
					}
					parent := filepath.Dir(projectRoot)
					if parent == projectRoot {
						break
					}
					projectRoot = parent
				}
				return ".", projectRoot
			},
			expectFound: true,
		},
		{
			name: "absolute path conversion - dot path",
			setupFunc: func(t *testing.T) (string, string) {
				// Create temp dir with marker
				tmpDir := t.TempDir()
				if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte("module test"), 0644); err != nil {
					t.Fatalf("failed to create go.mod: %v", err)
				}

				// Change to that directory
				origDir, _ := os.Getwd()
				if err := os.Chdir(tmpDir); err != nil {
					t.Fatalf("failed to change directory: %v", err)
				}
				t.Cleanup(func() {
					_ = os.Chdir(origDir)
				})

				return ".", tmpDir
			},
			expectFound: true,
		},
		{
			name: "multiple markers - stops at first",
			setupFunc: func(t *testing.T) (string, string) {
				tmpDir := t.TempDir()
				// Create inner project with go.mod
				innerDir := filepath.Join(tmpDir, "outer", "inner")
				if err := os.MkdirAll(innerDir, 0755); err != nil {
					t.Fatalf("failed to create inner directory: %v", err)
				}
				if err := os.WriteFile(filepath.Join(innerDir, "go.mod"), []byte("module inner"), 0644); err != nil {
					t.Fatalf("failed to create inner go.mod: %v", err)
				}
				// Create outer project with .git
				if err := os.Mkdir(filepath.Join(tmpDir, "outer", ".git"), 0755); err != nil {
					t.Fatalf("failed to create outer .git: %v", err)
				}
				// Start from inner, should find inner first
				return innerDir, innerDir
			},
			expectFound: true,
		},
		{
			name: "plugin nested in git repo - stops at plugin root",
			setupFunc: func(t *testing.T) (string, string) {
				// Simulates dotcommander-plugins layout: a git repo containing
				// one or more plugins under plugins/<name>/, each with its own
				// .claude-plugin/plugin.json. cclint run from inside a plugin
				// must resolve the plugin dir as the project root (not the
				// outer .git repo), so relative paths like agents/foo.md
				// match the discovery patterns.
				tmpDir := t.TempDir()
				if err := os.Mkdir(filepath.Join(tmpDir, ".git"), 0755); err != nil {
					t.Fatalf("failed to create outer .git: %v", err)
				}
				pluginDir := filepath.Join(tmpDir, "plugins", "dc")
				manifestDir := filepath.Join(pluginDir, ".claude-plugin")
				if err := os.MkdirAll(manifestDir, 0755); err != nil {
					t.Fatalf("failed to create plugin manifest dir: %v", err)
				}
				manifest := filepath.Join(manifestDir, "plugin.json")
				if err := os.WriteFile(manifest, []byte(`{"name":"dc"}`), 0644); err != nil {
					t.Fatalf("failed to create plugin.json: %v", err)
				}
				agentsDir := filepath.Join(pluginDir, "agents")
				if err := os.MkdirAll(agentsDir, 0755); err != nil {
					t.Fatalf("failed to create agents dir: %v", err)
				}
				return agentsDir, pluginDir
			},
			expectFound: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			startPath, expectedRoot := tt.setupFunc(t)

			got, err := FindProjectRoot(startPath)
			if (err != nil) != tt.wantErr {
				t.Errorf("FindProjectRoot() error = %v, wantErr %v", err, tt.wantErr)
				return
			}

			if err == nil {
				// Convert both to absolute for comparison and resolve symlinks (macOS /var -> /private/var)
				absGot, err := filepath.EvalSymlinks(got)
				if err != nil {
					absGot, _ = filepath.Abs(got)
				}
				absExpected, err := filepath.EvalSymlinks(expectedRoot)
				if err != nil {
					absExpected, _ = filepath.Abs(expectedRoot)
				}

				if absGot != absExpected {
					t.Errorf("FindProjectRoot() = %v, want %v", absGot, absExpected)
				}
			}
		})
	}
}

// TestIsProjectRoot tests the project root marker detection
func TestIsProjectRoot(t *testing.T) {
	tests := []struct {
		name      string
		setupFunc func(t *testing.T) string
		want      bool
	}{
		{
			name: "directory with .git",
			setupFunc: func(t *testing.T) string {
				tmpDir := t.TempDir()
				gitDir := filepath.Join(tmpDir, ".git")
				if err := os.Mkdir(gitDir, 0755); err != nil {
					t.Fatalf("failed to create .git: %v", err)
				}
				return tmpDir
			},
			want: true,
		},
		{
			name: "directory with .claude",
			setupFunc: func(t *testing.T) string {
				tmpDir := t.TempDir()
				claudeDir := filepath.Join(tmpDir, ".claude")
				if err := os.Mkdir(claudeDir, 0755); err != nil {
					t.Fatalf("failed to create .claude: %v", err)
				}
				return tmpDir
			},
			want: true,
		},
		{
			name: "directory with package.json",
			setupFunc: func(t *testing.T) string {
				tmpDir := t.TempDir()
				pkgJSON := filepath.Join(tmpDir, "package.json")
				if err := os.WriteFile(pkgJSON, []byte("{}"), 0644); err != nil {
					t.Fatalf("failed to create package.json: %v", err)
				}
				return tmpDir
			},
			want: true,
		},
		{
			name: "directory with go.mod",
			setupFunc: func(t *testing.T) string {
				tmpDir := t.TempDir()
				goMod := filepath.Join(tmpDir, "go.mod")
				if err := os.WriteFile(goMod, []byte("module test"), 0644); err != nil {
					t.Fatalf("failed to create go.mod: %v", err)
				}
				return tmpDir
			},
			want: true,
		},
		{
			name: "directory with .claude-plugin/plugin.json",
			setupFunc: func(t *testing.T) string {
				tmpDir := t.TempDir()
				manifestDir := filepath.Join(tmpDir, ".claude-plugin")
				if err := os.Mkdir(manifestDir, 0755); err != nil {
					t.Fatalf("failed to create .claude-plugin: %v", err)
				}
				if err := os.WriteFile(filepath.Join(manifestDir, "plugin.json"), []byte(`{"name":"test"}`), 0644); err != nil {
					t.Fatalf("failed to create plugin.json: %v", err)
				}
				return tmpDir
			},
			want: true,
		},
		{
			name: "directory with .claude-plugin but no plugin.json",
			setupFunc: func(t *testing.T) string {
				tmpDir := t.TempDir()
				if err := os.Mkdir(filepath.Join(tmpDir, ".claude-plugin"), 0755); err != nil {
					t.Fatalf("failed to create .claude-plugin: %v", err)
				}
				return tmpDir
			},
			want: false,
		},
		{
			name: "directory with multiple markers",
			setupFunc: func(t *testing.T) string {
				tmpDir := t.TempDir()
				if err := os.Mkdir(filepath.Join(tmpDir, ".git"), 0755); err != nil {
					t.Fatalf("failed to create .git: %v", err)
				}
				if err := os.Mkdir(filepath.Join(tmpDir, ".claude"), 0755); err != nil {
					t.Fatalf("failed to create .claude: %v", err)
				}
				if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte("module test"), 0644); err != nil {
					t.Fatalf("failed to create go.mod: %v", err)
				}
				return tmpDir
			},
			want: true,
		},
		{
			name: "empty directory",
			setupFunc: func(t *testing.T) string {
				return t.TempDir()
			},
			want: false,
		},
		{
			name: "directory with other files but no markers",
			setupFunc: func(t *testing.T) string {
				tmpDir := t.TempDir()
				if err := os.WriteFile(filepath.Join(tmpDir, "README.md"), []byte("# Test"), 0644); err != nil {
					t.Fatalf("failed to create README.md: %v", err)
				}
				if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), []byte("package main"), 0644); err != nil {
					t.Fatalf("failed to create main.go: %v", err)
				}
				return tmpDir
			},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := tt.setupFunc(t)
			got, err := isProjectRoot(path)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("isProjectRoot() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestEdgeCases tests edge cases and error conditions
func TestEdgeCases(t *testing.T) {
	t.Run("FindProjectRoot with non-existent path", func(t *testing.T) {
		nonExistentPath := "/this/path/should/not/exist/anywhere/on/filesystem/xyz123"
		_, err := FindProjectRoot(nonExistentPath)
		// Should return error due to filepath.Abs failing on non-existent path
		// or should handle gracefully
		if err != nil {
			// Expected - path doesn't exist
			t.Logf("Expected error for non-existent path: %v", err)
		}
	})

	t.Run("isProjectRoot with non-existent path", func(t *testing.T) {
		nonExistentPath := "/this/path/should/not/exist"
		result, err := isProjectRoot(nonExistentPath)
		if err != nil {
			t.Fatal(err)
		}
		if result {
			t.Error("isProjectRoot() should return false for non-existent path")
		}
	})

	t.Run("FindProjectRoot from filesystem root", func(t *testing.T) {
		// Create a temporary deep path
		tmpDir := t.TempDir()
		deepPath := filepath.Join(tmpDir, "a", "b", "c", "d", "e")
		if err := os.MkdirAll(deepPath, 0755); err != nil {
			t.Fatalf("failed to create deep path: %v", err)
		}

		// Should climb all the way up and return the start path when no markers found
		result, err := FindProjectRoot(deepPath)
		if err != nil {
			t.Fatalf("FindProjectRoot() error = %v", err)
		}

		// Should return deepPath since no project markers were found
		absDeep, _ := filepath.Abs(deepPath)
		absResult, _ := filepath.Abs(result)
		if absResult != absDeep {
			t.Errorf("FindProjectRoot() should return start path when no markers found, got %v, want %v", absResult, absDeep)
		}
	})
}

func TestLookupProjectRootDistinguishesFallbackAndError(t *testing.T) {
	dir := t.TempDir()
	check := func(wantFound bool) {
		t.Helper()
		root, found, err := LookupProjectRoot(dir)
		if err != nil || root != dir || found != wantFound {
			t.Fatalf("lookup returned %q, %t, %v, want %q, %t, nil", root, found, err, dir, wantFound)
		}
	}
	check(false)
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	check(true)

	// A self-referencing marker must not silently fall through to .git.
	if err := os.Symlink(".claude-plugin", filepath.Join(dir, ".claude-plugin")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, found, err := LookupProjectRoot(dir); err == nil || found {
		t.Fatalf("marker lookup failed, got found=%t, err=%v", found, err)
	}
}
