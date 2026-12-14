# Common Tasks

## Purpose

Copy/paste commands for daily cclint workflows.

## Prerequisites

- cclint installed and available in `PATH`
- Run from your project root

## Main workflow

Run the default component set (context files are opt-in with `cclint context`):

```bash
cclint
```

Run one component type:

```bash
cclint agents
cclint commands
cclint skills
cclint settings
cclint rules
cclint context
cclint plugins
cclint output-styles
cclint summary
cclint fmt
```

Run a single file:

```bash
cclint path/to/agent.md
cclint a.md b.md c.md
cclint --type agent ./custom/file.md
```

Target a project from another directory:

```bash
cclint --root /path/to/project .claude/agents/helper.md
cclint --root /path/to/project fmt --check .claude/agents/
cclint --root /path/to/project fmt --write --file .claude/agents/helper.md
```

With an explicit root (CLI, configuration, or `CCLINT_ROOT`), relative lint
and formatter selections are relative to that root. Absolute paths are unchanged.
Without an explicit root, file and directory selections remain relative to the
current directory; component discovery can still use an automatically detected root.

Format selected component groups:

```bash
cclint fmt --check agents skills
cclint fmt --write agents skills
```

Multiple component selectors form one selection. Explicit file or directory
arguments override component selectors; `--file` overrides positional selections.

The formatter keeps Markdown hard breaks, tabs and literal examples intact.
It orders frontmatter fields and normalizes separator spacing and terminal
newlines. For large replacements above four million unmatched line pairs,
the diff shows the whole changed interval as deletions followed by insertions.

Every successful `fmt --write` swap leaves the original file beside the new
one under a unique `.cclint-recovery-*` name. Unless you use `--quiet`, the
confirmation includes the path. An editor with the original file open may
still save to that recovery file after formatting finishes. Close the editor,
compare both files and merge any edits you need. Remove the recovery file
manually only when you are sure you have all changes. If a confirmation fails,
check the reported recovery path before repeating the command. Unchanged files,
check mode and diff previews create no recovery files. If atomic exchange
is unavailable, use check, diff or stdout mode.

Explicit files under `agents`, `commands`, `skills`, `rules` and `output-styles`
can use the nearest matching layout when no project marker exists. For
ambiguous Markdown, specify `--type`.

Run on changed files:

```bash
cclint --staged
cclint --diff
```

Generate CI output:

```bash
cclint --format json --output cclint-report.json
```

Check quality scoring:

```bash
cclint --scores
cclint --improvements
```

`summary` aggregates agents, commands, and skills. Its default output is a console
quality overview. Use `cclint summary --format json` (or `markdown`) for the shared
lint report format; JSON includes each component's quality score, while Markdown
shows diagnostics (add `--verbose` to list clean files too). `--output` saves the
report to a file. `--quiet` suppresses reports and `--fail-on` selects the failure
threshold, as for lint.

Inspect commands and the installed version:

```bash
cclint --help
cclint lint --help
cclint fmt --help
cclint summary --help
cclint --version
```

## Combine plugins, exclusions, baselines, and Git selection

Run from the project root containing `.claude/` and your plugin layout. A local
`.cclintrc.yaml` can exclude a plugin you do not maintain:

```yaml
format: json
failOn: error
exclude:
  - "plugins/marketplaces/acme/plugins/vendor/**"
```

Exclusions are root-relative globs. Full-project and Git-selected lint both honor
them. Other discovered, non-excluded components remain available to resolve skill
and agent references even when they are not selected for reporting.

Review existing findings before accepting them into a baseline: snapshots include
errors as well as advisories.

```bash
cclint --format json
cclint --baseline-create
cclint --baseline
```

The filtered report still lists the selected files, but accepted diagnostics no
longer count toward failure. After editing and staging components with your usual
Git workflow, check only new findings:

```bash
cclint --staged --baseline --format json
cclint --diff --baseline --format json
```

`--staged` selects staged paths; `--diff` also includes unstaged and untracked
paths. Both lint the current file contents, not a separate copy from the index.
A new error remains in the report and exits 1 with `failOn: error`; fixing it
restores exit 0 when no other unaccepted errors remain. Do not recreate the
baseline merely to hide the new error.

Configuration precedence is defaults → file → environment → CLI. For example,
this still emits JSON despite the environment requesting Markdown:

```bash
CCLINT_FORMAT=markdown cclint --staged --baseline --format json
```

Use `--quiet` for exit-status-only checks, or `--output report.json` to save a
non-quiet report. Baselines filter diagnostics; exclusions remove files from
automatic selection and reference discovery.

If you stage a deletion and recreate the file as an untracked file, `--diff`
checks the replacement. `--staged` still treats that path as deleted during
reference checks. When following symlinks, Git reports each selected path
under its own name.

Changes to skill reference Markdown trigger a skill batch, alongside any
other selected components. Restore missing staged inputs or stage their
deletion before linting. An empty selection publishes an empty report unless
you use `--quiet`. It leaves the baseline untouched even with `--baseline-create`.

## Protect inputs and baselines

Choose report and baseline destinations separate from each other and from
the files cclint reads, including configuration, schema extensions and
reference dependencies such as plugin README files and rule imports.
Report symlinks use the target resolved during preflight. Baseline writes
refuse final symlinks. Avoid concurrent edits to output files while linting.
A collision through a symlink or hardlink also
stops publication. Quiet mode skips report output.

An unreadable eligible component stops discovery. The formatter finishes
selection before writing any files. Fix access or explicitly exclude files
outside the intended scope. Failed reads and invalid configured extensions
cannot be accepted into a baseline or hidden by an existing one.

Bundled skill scans cover up to 200 eligible text files per skill and eight
levels below the skill directory. Exceeding either limit or failing to read an
eligible path stops publication. Optional directories may be absent.

Each component is limited to 10 MiB. One invocation can retain up to 256 MiB
of component source across its discovery indexes. This limit covers source
contents only. A filtered run retains the requested types and their reference
dependencies. It still checks the combined size of project context and
unconditional rules by reading other memory files one at a time.

Version 1.2 snapshots store one fingerprint per accepted occurrence. Adding
a second identical issue leaves one new finding. Older binaries reject 1.2.
Versions 1.0 and 1.1 remain readable with their original matching rules and
one accepted occurrence per unique fingerprint. Previously hidden duplicates
may now appear. Loading never upgrades a snapshot. Review the findings before
using `--baseline-create` to write a new snapshot. Historical CUE entries with blank filenames
cannot safely match a real file. Refresh those entries explicitly by selecting the
affected files and using a dedicated `--baseline-path`, then review the snapshot.
Explicit file, directory, and Git selections snapshot or filter only their selected
results. Multi-type runs produce one report and one baseline operation.

## Verification

- JSON report file exists after CI command
- `--staged` normally reports staged paths; a relevant deletion triggers
  project-wide validation to detect references to the removed component
- score output includes grade bands (`A` to `F`)

## Related docs

- [Setup](setup.md)
- [Component type reference](reference/component-types.md)
- [Rule reference](rules/README.md)
