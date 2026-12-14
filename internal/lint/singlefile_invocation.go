package lint

import (
	"path/filepath"

	"github.com/dotcommander/cclint/internal/crossfile"
	"github.com/dotcommander/cclint/internal/cue"
	"github.com/dotcommander/cclint/internal/discovery"
)

// singleFileInvocation owns resources for one selected lint run.
type singleFileInvocation struct {
	inputs    *runInputs
	policy    crossfile.ReferencePolicy
	validator *cue.Validator
	// schemaErr is a soft LoadSchemas failure (per-file warning); extensionErr
	// is fatal (extension files fail the run with the file named).
	schemaErr        error
	extended         map[string]selectedSchema
	schemaInit       bool
	skipSchema       bool
	schemaExtensions map[string]any
	cross            map[string]crossFileIndex
}

type crossFileIndex struct {
	validator *crossfile.CrossFileValidator
	err       error
}

type selectedSchema struct {
	validator    *cue.Validator
	schemaErr    error
	extensionErr error
}

// Embedded schemas can be shared across roots. Extensions mutate the validator
// and resolve relative to the selected file's absolute project root.
func (run *singleFileInvocation) cueValidator(rootPath string) selectedSchema {
	if run.skipSchema {
		return selectedSchema{}
	}
	if len(run.schemaExtensions) == 0 {
		if !run.schemaInit {
			run.schemaInit = true
			run.validator = cue.NewValidator()
			run.schemaErr = run.validator.LoadSchemas()
		}
		return selectedSchema{validator: run.validator, schemaErr: run.schemaErr}
	}
	if schema, ok := run.extended[rootPath]; ok {
		return schema
	}
	schema := selectedSchema{validator: cue.NewValidator()}
	schema.schemaErr = schema.validator.LoadSchemas()
	if schema.schemaErr == nil {
		schema.extensionErr = schema.validator.LoadExtensionsWithObserver(rootPath, run.schemaExtensions, run.inputs.add)
	}
	if run.extended == nil {
		run.extended = make(map[string]selectedSchema)
	}
	run.extended[rootPath] = schema
	return schema
}

func (run *singleFileInvocation) crossFileValidator(rootPath string) (*crossfile.CrossFileValidator, error) {
	root, err := filepath.Abs(rootPath)
	if err != nil {
		return nil, err
	}
	if index, ok := run.cross[root]; ok {
		return index.validator, index.err
	}

	if run.inputs == nil {
		run.inputs = LinterOptions{}.inputsOrDefault()
	}
	fd := discovery.NewFileDiscovery(root, run.policy.FollowSymlinks).WithExclude(run.policy.Exclude).WithOmittedPaths(run.policy.DeletedReferences)
	files, err := run.inputs.discoverer(fd).DiscoverFilesOfTypes(referenceTypes())
	var validator *crossfile.CrossFileValidator
	if err == nil {
		validator = crossfile.NewCrossFileValidator(files, root).WithReferencePolicy(run.policy)
	}
	if run.cross == nil {
		run.cross = make(map[string]crossFileIndex)
	}
	run.cross[root] = crossFileIndex{validator: validator, err: err}
	return validator, err
}
