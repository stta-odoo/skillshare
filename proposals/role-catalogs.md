# Feature Proposal: Role Catalogs

## Status

Implemented in the `stta-odoo/skillshare` fork on branch `feat/role-catalogs`. Not proposed upstream yet; an issue is required before a pull request (see `CONTRIBUTING.md`).

## Problem

A team keeps its skills, agents and rules in one Git repository and wants several projects to use parts of it: projects A and B use a "developer" set, project C a "reviewer" set. Today each project must spell out `sources.skills`, targets and extras in its own `.skillshare/config.yaml`. That has three costs:

- The paths are machine-specific (the catalog checkout lives in a different place on every machine), so the project config cannot be committed as-is.
- Switching a project from one set to another means editing sources, targets and extras by hand and cleaning up the links the old set left behind; sync refuses to re-point a whole-folder symlink (`conflict - symlink points to …`).
- There is no name for "the developer set", so teams wrap skillshare in their own scripts, which leaves users juggling two CLIs.

## Proposed Solution

A **role** is a named project configuration that lives in a **catalog**, a folder with `roles/<role>/role.yaml`:

```yaml
description: Developer
sources:          # relative to the role folder, inside the catalog
  skills: skills
  agents: agents
  extras: extras
follow_source_links: true
targets:
  - name: claude
    skills:
      mode: symlink
extras:
  - name: rules
    targets:
      - path: .claude/rules
```

- Global config gains `role_catalogs: {<name>: <path>}`, written by `role catalog add|remove|list`. This is the only machine-specific part.
- Project config gains `role: <catalog>/<role>`, which is portable and can be committed.
- `config.LoadProject` resolves the role. `EffectiveSkillsSource`, `EffectiveAgentsSource` and `EffectiveExtrasSource` return the role's folders when the project leaves `sources.*` unset, so every existing command (sync, status, doctor, install, the dashboard) uses them without change. An unresolved role fails the load instead of silently falling back to `.skillshare/skills/`, the same fail-closed rule as a malformed config.
- `skillshare role apply <catalog>/<role>` initializes the project when needed, releases what the previous role linked (only links that resolve into its folders), writes the role, its targets and extras, and runs `sync -p --all`. `role clear` does the reverse. `role list` and `role show` are read-only. All mutating commands write an oplog entry and support `--dry-run` and `--json`.
- Shared skills between roles use the existing `follow_source_links`: a role's skills folder holds first-level links to `../../shared/skills/<name>`.

CLI layout follows `cli-development`: `role.go` (parsing, dispatch, help), `role_handlers.go` (catalog and list), `role_project.go` (project-mode apply, clear, show). Domain logic (`ResolveRole`, `LoadRole`, `ApplyRole`) is in `internal/config/role.go` so the Web API can reuse it.

## Alternatives Considered

- **A wrapper CLI around skillshare.** Works, but users switch between two commands, and the wrapper must re-implement link cleanup on switch.
- **Absolute `sources.*` paths in each project.** No new code, but the config is machine-specific and switching sets stays manual.
- **Copying the role into `.skillshare/`.** Loses the write-through workflow: a skill created in `.claude/skills/` would not land in the team repository.

## Scope

- [ ] Small (1-3 files, < 200 lines)
- [ ] Medium (3-10 files, 200-500 lines)
- [x] Large (10+ files, 500+ lines)

## Open Questions

- Should MCP servers, hooks and plugins be part of a role? `sources.mcp` is read as a raw path in several places, so it was left out of this version.
- `append` mode embeds the absolute source path in the managed block of a committed `AGENTS.md`. A catalog-relative marker would keep that file portable.
- Dashboard support: show the role and allow switching.
- Should `role catalog add` accept a Git URL and clone it, like tracked repositories?
