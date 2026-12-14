package lint

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/dotcommander/cclint/internal/discovery"
	"github.com/dotcommander/cclint/internal/publication"
)

// runInputs follows a selection through any wider Git batch. Keep input
// identities even after streaming a file or filtering its last diagnostic.
type runInputs struct {
	budget   *discovery.SourceBudget
	mu       sync.Mutex
	paths    []string
	seen     map[string]os.FileInfo
	failures []error
}

func (opts LinterOptions) inputsOrDefault() *runInputs {
	if opts.inputs != nil {
		return opts.inputs
	}
	return &runInputs{budget: discovery.NewSourceBudget(discovery.DefaultSourceLimit)}
}

func (in *runInputs) add(path string) {
	if in == nil || path == "" {
		return
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.seen == nil {
		in.seen = make(map[string]os.FileInfo)
	}
	if _, ok := in.seen[path]; !ok {
		in.seen[path], _ = os.Stat(path)
		in.paths = append(in.paths, path)
	}
}

func (in *runInputs) discoverer(fd *discovery.FileDiscovery) *discovery.FileDiscovery {
	if in == nil {
		return fd
	}
	return fd.WithSourceBudget(in.budget).WithInputObserver(in.add)
}

func observeDependencies(linter ComponentLinter, inputs *runInputs, exclude []string, deleted map[string]bool) {
	switch l := linter.(type) {
	case *PluginLinter:
		l.observeInput = inputs.add
	case *RuleLinter:
		l.observeInput = inputs.add
	case *SkillLinter:
		l.inputs = inputs
		if len(l.Exclude) == 0 {
			l.Exclude = exclude
		}
		l.deletedReferences = deleted
	}
}

func (in *runInputs) recordFailure(err error) {
	if in == nil || err == nil {
		return
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	in.failures = append(in.failures, err)
}

func (in *runInputs) scanFailure() error {
	if in == nil {
		return nil
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	slices.SortFunc(in.failures, func(a, b error) int { return strings.Compare(a.Error(), b.Error()) })
	return errors.Join(in.failures...)
}

// Compare both the identity observed at read time and the current path.
func (in *runInputs) protect(kind, path string, d *publication.Destination) error {
	slices.Sort(in.paths)
	for _, source := range in.paths {
		same := in.seen[source] != nil && d.SameFile(in.seen[source])
		if !same {
			var err error
			same, err = d.Matches(source)
			if err != nil {
				return fmt.Errorf("compare %s destination %q with input %q: %w", kind, path, source, err)
			}
		}
		if same {
			return fmt.Errorf("%s destination %q would overwrite input %q", kind, path, source)
		}
	}
	return nil
}

// checkPublication binds both destinations before either write. The caller
// owns the report even on error. The baseline handle stays local to finish.
func (o *Orchestrator) checkPublication(result *Result, inputs *runInputs, path string, create bool) (*publication.Destination, error) {
	inputs.add(o.cfg.SourcePath())
	if !o.cfg.Quiet && o.cfg.Output != "" {
		report, err := publication.Bind(o.cfg.Output, false)
		if err != nil {
			return nil, fmt.Errorf("bind report %q: %w", o.cfg.Output, err)
		}
		result.Report = report
		if err := inputs.protect("report", o.cfg.Output, report); err != nil {
			return nil, err
		}
		if !create && (o.opts.CreateBaseline || o.opts.UseBaseline) {
			same, err := report.Matches(path)
			if err != nil {
				return nil, err
			}
			if same {
				return nil, fmt.Errorf("report and baseline share a destination: %s", path)
			}
		}
	}
	if !create {
		return nil, nil
	}
	base, err := publication.Bind(path, true)
	if err != nil {
		return nil, fmt.Errorf("bind baseline %q: %w", path, err)
	}
	if result.Report != nil && result.Report.Same(base) {
		base.Close()
		return nil, fmt.Errorf("report and baseline share a destination: %s", path)
	}
	if err := inputs.protect("baseline", path, base); err != nil {
		base.Close()
		return nil, err
	}
	return base, nil
}
