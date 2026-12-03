# mf skills — managed skill lifecycle

Date: 2026-12-03
Status: approved design

## Problem

Mainframe copies skills one way but has no removal path:

- `internal/cmd/apply_sync.go:229-232` runs `cp -r skills/* ~/.agents/skills/` — no pruning.
- `internal/cmd/capture.go:168-173` copies everything from `~/.agents/skills` back into `skills/common/`, which can resurrect a deleted skill.
- `internal/cmd/diff.go:188-200` only counts directories, so drift is invisible.
- This laptop has two skill roots: `~/.agents/skills` (managed) and `~/.config/opencode/skills` (personal). Only the first belongs to Mainframe.

Removing a skill from the config repo today leaves it installed on this machine and on every other machine that has applied the config.

## Goals

- A discoverable `mf skills` command group, following the existing `mf mcp` command shape.
- `mf skills remove <name>` removes the config copy, the installed managed copies, and records the removal so other machines converge on their next `mf apply --only skills`.
- Never delete skills Mainframe did not install (personal OpenCode skills, local-only groups, same-name installs) without an explicit `--force`.
- Symlink-safe: removing a symlinked skill deletes the link, not its target.
- Tests first for all new logic; the framework repo currently has no tests.

## Non-goals

- No SSH/fleet orchestration from the remove command; convergence happens through the normal git pull + apply flow.
- No skill registry, marketplace, or network fetch.
- No changes to `~/.config/opencode/skills` or any other agent-specific root.
- No fix for the existing `mf capture` flattening of groups into `skills/common/` beyond skipping the manifest file.

## Architecture

| File | Responsibility |
|---|---|
| `internal/cmd/skills.go` | Cobra command group: `list`, `add`, `remove`, `sync` |
| `internal/cmd/skills_state.go` | Config/install discovery, manifest I/O, removal plan, pruning. No printing or Cobra dependencies. |
| `internal/cmd/apply_sync.go` | After the existing copy step, call the prune function so stale managed skills disappear. |
| `internal/cmd/capture.go` | Skip the manifest file when copying skills into a generated config. |
| `internal/cmd/diff.go` | Report stale/missing managed skills instead of only counts. |
| `internal/cmd/skills_state_test.go` | Unit tests for plan, prune, manifest, validation, symlinks. |

### Identity and paths

- Config skill: `<configDir>/skills/<group>/<skill-name>/SKILL.md`.
- Installed skill: `<home>/.agents/skills/<group>/<skill-name>`, plus root-level skill dirs that contain `SKILL.md`.
- Identity key is the path relative to the skills root (`common/foo`), not just the skill name. This avoids deleting a local-only `any/foo` when removing config `common/foo`.
- Skill names and group names must match `^[A-Za-z0-9][A-Za-z0-9._-]*$`. Absolute paths, `..`, and separators are rejected before any filesystem operation.

### Manifest

`~/.agents/skills/.mainframe-managed.json`:

```json
{"version": 1, "paths": ["common/foo", "common/bar"]}
```

- Written atomically (temp file + rename) with mode 0644.
- Missing file: seed it with all config skill paths, so pre-existing installs become tracked.
- On **every** apply, the manifest is synced to the complete set of config rel paths. This registers newly added skills as managed and drops stale ones; it must never be a remove-only update.
- Malformed/unsupported version: return an error and make no changes; do not silently drop tracking.
- The dot-prefixed name means the shell `cp -r skills/*` step never copies it.

## Command surface

- `mf skills list` — read-only. Config section and installed section with markers: `managed`, `local-only`, `stale`.
- `mf skills add <path> [--group common] [--name name]` — validate source has `SKILL.md`, reject invalid names, copy into `<configDir>/skills/<group>/<name>`, `git add` it.
- `mf skills remove <name...> [--group group] [--dry-run] [--yes] [--keep-installed] [--force] [--commit]` — print a plan of exact paths, then: `git rm -r` the config paths, delete managed installs, update the manifest, optionally commit. Unmanaged same-name installs are reported and skipped unless `--force`. `--group` restricts config, managed-install, and unmanaged matches. `--keep-installed` removes only from config **and drops the path from the manifest**, so the existing install survives as unmanaged and is explicitly reported. Without `--yes`, require confirmation on a TTY.
- `mf skills sync` — thin wrapper around the same apply-skills step (`mf apply --only skills` equivalent), so convergence has an obvious command name.

## Data flow: remove

1. Resolve config dir with the shared `resolveConfigDir` (cwd with `mainframe.yml`, then `MAINFRAME_DIR`, then `~/.mainframe/mainframe`, `~/.mainframe`, `~/mainframe`), validate every name.
2. Build plan: config paths matching name(s), managed installed paths from manifest matching name(s), unmanaged installed paths matching name(s).
3. Print plan; abort on validation error or empty plan. Ask for confirmation unless `--yes`/`--dry-run`.
4. Stage config deletions with `git -C <configDir> rm -r --quiet --ignore-unmatch -- <paths>`, where each pathspec is repo-root-relative (`skills/<group>/<name>`), never absolute (plain `os.RemoveAll` outside a git repo). Do this before any install deletion so a git failure leaves the machine untouched.
5. Delete managed install paths with `os.RemoveAll` on the exact path (symlink-safe).
6. Rewrite manifest without the removed paths.
7. Optional `--commit` creates a local commit; default is staged-only, matching the user's no-unrequested-commits rule.

## Data flow: apply pruning

1. Existing `cp -r skills/* ~/.agents/skills/` runs unchanged. `runShellStep` warns on copy failure; the manifest sync still runs (tracking a path whose copy failed is safe because removal uses `os.RemoveAll` on the exact path).
2. Load manifest with the shared resolver result (seed from config paths if absent; error if corrupt).
3. Compute config path set. For each manifest path not in that set, `os.RemoveAll` the install path (if present).
4. Write manifest as the **full config path set**, which registers newly added skills and drops stale ones. In `--dry-run`, print planned removals and write nothing.
5. Pruning is invoked in both branches of `applySkills`: before the existing early return when `dryRun=true`, and after the copy when `dryRun=false`.
6. If no config dir can be resolved, skip pruning and emit a warning — never guess a home directory.

## Error handling

- Invalid names, corrupt manifest, failed git operations, and failed install deletions are errors with actionable messages. Missing config repo is an error for skills commands but only a warning for `applySkills` pruning.
- Symlink targets are never followed for removal; tests assert the target survives.
- Personal skills under `~/.config/opencode/skills` are never touched, even with `--force`.
- A test must cover the full lifecycle: add → apply → remove → apply on a second simulated home, proving new skills are tracked and removals converge.

## Testing

Go unit tests in `internal/cmd/skills_state_test.go` using `t.TempDir()`:

1. Plan includes config path and managed install path for the same skill.
2. Plan leaves an unmanaged same-name install alone; `--force` includes it.
3. Path-traversal names (`../x`, `a/b`, `..`, absolute) are rejected.
4. Removing a symlinked skill deletes the link and preserves the target directory.
5. Prune removes only stale manifest paths and seeds the manifest when missing.
6. Manifest round-trips and rejects malformed JSON / unknown versions.
7. `capture` copy helper skips `.mainframe-managed.json`.

Verification: `go test ./...`, `go vet ./...`, `go build ./...`, plus a live smoke test with a temporary HOME and config repo using the built binary (never the real home).

## Open questions

None — approved by the user on 2026-12-03.