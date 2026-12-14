# Changelog

## v0.67.0

Includes 5 unreleased commits (2 features and 2 fixes).
Changed 126 files (38 added, 88 modified, 0 removed).
Includes 2 documentation files and 53 test files.

## v0.66.0 (2026-12-06)

### Added

- Track Claude Code through v2.1.337, including the `PreSkillShellCommand` and `Interrupt` hook events. Use one catalog for hook and tool validation in Go and CUE.

### Fixed

- Align hook matcher, prompt hook, and `mcp_tool` diagnostics with the supported event and handler fields.
- Apply discovery policy consistently to explicit directories and cross-file reference checks. Honor symlink settings without following directory cycles.
- Keep Git selection timeouts bounded and make formatted file and report replacement safer.
- Improve lint diagnostics for rules, skill references, plugin authors, and non-terminal report output.

## v0.65.2 (2026-12-04)

### Fixed

- Honor the configured root, exclusions, and symlink policy when linting Git-selected files. Unrelated deletions no longer trigger a full lint, and reference checks respect the selected discovery scope.
- Reject malformed baselines even in quiet mode, and replace baseline snapshots atomically when recreating them.
- Reject named pipes and other special component files rather than opening them during discovery or explicit file selection.
- Preserve YAML alias bindings when formatting frontmatter that reuses an anchor name.

## v0.65.1 (2026-11-19)

### Changed

- Consolidate the command, skill, and plugin references into a [component type guide](docs/reference/component-types.md) covering file discovery, validation, and path mode.
- Link to a single hook-event list and skill frontmatter reference instead of repeating them across rule pages.
- Refresh the existing Lip Gloss, `golang.org/x/term`, and `golang.org/x/text` dependencies. The minimum Go version is unchanged.

## v0.65.0 (2026-11-19)

### Features

- model Claude Code v2.1.326-v2.1.329 lint surface: `mcp_tool` hook fields `server`/`tool`/`input` (with a conditional requiring `server`+`tool`, and `onFailure` coverage); `attributionProject` and `attributionProjectPolicy`; `sandbox.filesystem` path controls `allowWrite`/`denyWrite`/`denyRead`/`allowRead`/`allowManagedReadPathsOnly`; and managed `allowedHttpHookUrls`/`httpHookAllowedEnvVars`. The tracked surface now reports v2.1.329.

### Fixed

- accept valid `mcp_tool` hooks that the closed hook schema previously rejected for unknown `server`/`tool`/`input` fields.

## v0.64.0 (2026-11-14)

### Features

- model Claude Code v2.1.319-v2.1.325 lint surface: `permissions.denyInsteadOfPrompting`, `sandbox.autoAllowBashIfSandboxed`, `plugin.json` `engines`, backfills for `prependPlugins`/`appendPlugins` and `pluginDigests`; the tracked surface now reports v2.1.325.
- add reference discovery policy, agent preload reference validation, and fail-closed config loading.

### Changed

- remove `.release-dev/` directory and restore standard repository layout with native files in place of symlinks.
- purge internal developer tracking files and sanitize local absolute path references.
- update repository `.gitignore` and default git author email.
- expand README installation, usage options, and gating documentation.

## v0.63.0 (2026-11-03)

### Features

- model Claude Code v2.1.317-v2.1.318 lint surface: hook events `PostToolBatch` and `UserPromptExpansion` and the `Artifact`/`ArtifactComments`/`ArtifactData`/`ArtifactCheck` tool family; the tracked surface now reports v2.1.318.
- support user-extensible CUE schemas via `schemas.extensions`: per-component-type constraint files unify with the built-in schemas.
- lint component batches concurrently when `parallel` is enabled, bounded by `concurrency`; result ordering is unchanged.
- demote warning-severity findings to suggestions when `rules.strict` is false; errors are unaffected.
- skip CUE schema validation when `schemas.enabled` is false; Go-based checks still run.

### Changed

- record the dual-site permissions-key validation gotcha in the updater procedure.

## v0.62.0 (2026-11-01)

### Features

- model Claude Code v2.1.311-v2.1.316 lint surface: `permissions.blockWritesOutsideWorkingDirectories` (v2.1.314) and the `sandbox.excludedCommands` backfill; the tracked surface now reports v2.1.316.

### Changed

- reuse lint analysis and avoid redundant discovery work.
- migrate output rendering to `charm.land/lipgloss/v2` and emit plain text when stdout is not a terminal.

## v0.61.1 (2026-10-30)

### Fixed

- skip non-component files during Git-selected linting unless a type is explicitly specified.
- correct summary issue-label punctuation and include rules in file-type guidance.

### Changed

- clarify user and maintainer documentation, schema references, Git workflows, and the updater procedure.
- omit assistant and developer-only files from the Go module source ZIP while retaining checkout paths via symlinks; Git ignore rules remain included.

## v0.61.0 (2026-10-23)

### Features

- report the tracked Claude Code lint surface alongside the cclint version.

### Changed

- deduplicate CUE hook schemas and simplify command and discovery internals.
- update the lint-surface ledger through Claude Code v2.1.310 and move it to a paths-conditional rule.
- make the updater workflow local-first and fix changelog fetching for large upstream files.

## v0.58.0 (2026-10-04)

### Fixed

- close 43 confirmed agent-review defects across the lint pipeline: file attribution for map-validator diagnostics, prevalidation severity and warning-only exit policy, discovery root containment and symlink policy, project-config discovery from child directories, and deterministic traversal ordering.
- run multi-type lint requests in a single orchestrator pass with one report envelope, honor root `--type` without positional paths, and reject Git selection flags combined with positional paths.
- apply the baseline snapshot/filter lifecycle to selected file, directory, and Git results; add versioned fingerprints that preserve punctuation, escaped delimiters, and complete version tokens; recount batch-attached physical-file and status totals.
- normalize cross-file reference handling: built-in/namespaced exemptions, path separators, agent `skills` string/list declarations, shared skill reference extraction, and final populated routing cells.
- select the actual CUE context schema definition, accept hook matcher object forms, attribute AST coordinates as unknown, remove duplicate field prefixes, and allow supported marketplace wrapper fields.
- resolve Git selections to absolute files with repo-relative deletions while preserving explicit project roots; include rules and output styles in Git selections.
- emit warnings in compact output, display clean files with requested scores and improvements, and make `cclint fmt` delimiter-based and atomic with yaml.v3 node preservation.
- accept string/list tool and skill declarations, recognize `disallowed-tools` in commands and skills, validate hyphenated semver prerelease/build identifiers, and correct Foundation10/SkillReference15 scorer weights.

### Changed

- document baseline compatibility limitations in common tasks: legacy numeric over-suppression remains until refresh, and historical blank-file CUE entries require a targeted refresh.

## v0.57.0 (2026-09-17)

### Features

- model Claude Code v2.1.266-v2.1.276 settings: effort caps, model overrides, claude.ai sync opt-outs, and gateway networks.
- accept the `omitClaudeMd` agent frontmatter field.
- widen `modelPricing.multiplier` to (0, 10] for marked-up internal chargeback rates.

### Changed

- single-source agent model validation on `cue.IsValidModelValue`, retiring the drift-prone `validModelPattern` regex.
- convert CLAUDE.md to an AGENTS.md symlink and document the validation surface through v2.1.276.

## v0.56.0 (2026-09-08)

### Features

- model Claude Code v2.1.261-v2.1.265 output-cap and gateway-login settings.
- accept the `haiku[1m]`, `best[1m]`, and `opusplan[1m]` model aliases.

### Changed

- centralize component type names and formatter selection.
- migrate lint settings and exclusions to the golangci-lint v2 schema with a v0.55.0 baseline for existing findings.

## v0.55.0 (2026-09-04)

### Features

- model Claude Code v2.1.238-v2.1.260 settings, hooks, agent fields, and tools.
- validate managed HTTP/SSE MCP server entries and expanded permission settings.

### Changed

- centralize CLI lint outcome reporting across full, component, file, and git modes.
- calibrate knowledge-base reflection advisories for canonical entry corpora.

## v0.54.0 (2026-08-29)

### Features

- model Claude Code v2.1.232-v2.1.237 settings, spellcheck, and marketplace alias keys.

### Changed

- preserve deletion semantics in lint modes.

## v0.53.1 (2026-08-08)

### Features

- model Claude Code v2.1.218-v2.1.226 settings and skill fields.
- recognize `DirectoryAdded` as a valid settings hook event.
- recognize `claude-opus-5` as a valid full model ID.

### Changed

- validate Claude Code settings for archive marketplace sources, credential masking, AWS credential pairs, SigV4 policies, strict network allowlists, cross-session inbound handling, and dialog expiry.
- accept Claude Code boolean literals (`yes`/`no`, `on`/`off`, and `1`/`0`) for skill fields.

### Docs

- synchronize the settings and schema reference inventories with the updated Claude Code surface.

## v0.53.0 (2026-07-22)

### Features

- model Claude Code v2.1.205-v2.1.217 settings keys.
- recognize `EndConversation` as a known agent tool.

### Changed

- replace shared CLI and linter state with explicit execution options and a centralized linter registry.
- move output coordination into `internal/output` and remove unused internal interfaces and project detection helpers.

### Fixes

- preserve per-file project root detection when linting files outside the current project without `--root`.

## v0.52.0 (2026-07-14)

### Changed

- replace the Cobra command parser with Kong while preserving documented lint, format, summary, and version invocations.
- apply command-line configuration overrides only when the corresponding flag was explicitly provided, preserving values loaded from config files and `CCLINT_*` environment variables.

## v0.47.1 (2026-06-04)

### Fixes

- load `.cclintrc.*` from the explicit `--root` project.
- serialize shared CUE validator access for race-free validation.
- update `golang.org/x/net` to the fixed `idna` vulnerability floor.

### Other

- delete unused DetermineSeverity helper.
