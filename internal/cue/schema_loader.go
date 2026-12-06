package cue

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"cuelang.org/go/cue"
	"github.com/dotcommander/cclint/internal/surface"
)

//go:embed schemas/*.cue
var schemaFS embed.FS

// LoadSchemas loads the embedded roots, publishing only a complete schema set.
func (v *Validator) LoadSchemas() error {
	return v.loadSchemas(schemaFS, surface.Source())
}

func (v *Validator) loadSchemas(fsys fs.FS, surfaceSource string) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	entries, err := fs.ReadDir(fsys, "schemas")
	if err != nil {
		return fmt.Errorf("read CUE schema directory schemas: %w", err)
	}
	fragment, err := fs.ReadFile(fsys, "schemas/component_hooks.cue")
	if err != nil {
		return fmt.Errorf("read CUE fragment schemas/component_hooks.cue: %w", err)
	}

	if _, err := surface.Load(surfaceSource); err != nil {
		return err
	}

	candidate := make(map[string]cue.Value)
	var loadErr error
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".cue") || entry.Name() == "component_hooks.cue" {
			continue
		}
		filename := path.Join("schemas", entry.Name())
		content, err := fs.ReadFile(fsys, filename)
		if err != nil {
			loadErr = errors.Join(loadErr, fmt.Errorf("read CUE schema %s: %w", filename, err))
			continue
		}
		schema, err := v.compileSchemaLocked(filename, content, fragment, surfaceSource)
		if err != nil {
			loadErr = errors.Join(loadErr, err)
			continue
		}
		candidate[strings.TrimSuffix(entry.Name(), ".cue")] = schema
	}
	if loadErr != nil {
		return loadErr
	}
	if len(candidate) == 0 {
		return errors.New("warning: no CUE schemas loaded, using Go validation")
	}

	// Previously published values remain usable if any candidate root fails.
	v.schemas = candidate
	return nil
}

// compileSchemaLocked composes one root with the shared definitions. The
// caller holds v.mu because every compilation uses the validator's CUE context.
func (v *Validator) compileSchemaLocked(filename string, root, fragment []byte, surfaceSource string) (cue.Value, error) {
	var content bytes.Buffer
	content.Write(root)
	content.WriteByte('\n')
	content.Write(fragment)
	content.WriteByte('\n')
	content.WriteString(surfaceSource)
	if bytes.Contains(root, []byte("#Model")) {
		content.WriteByte('\n')
		content.WriteString(modelUnionCUE())
	}
	compiled := v.ctx.CompileBytes(content.Bytes(), cue.Filename(filename))
	if err := compiled.Err(); err != nil {
		return cue.Value{}, fmt.Errorf("compile CUE schema %s with component_hooks.cue and surface.cue: %w", filename, err)
	}
	return compiled.Value(), nil
}
