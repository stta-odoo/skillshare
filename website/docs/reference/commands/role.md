---
sidebar_position: 22
---

# role {#role}

Apply a named role from a role catalog to the current project. A role bundles a skills folder, an agents folder, extras such as rules or an `AGENTS.md`, and the targets they sync to. The project records only the role's name, `<catalog>/<role>`; each machine registers where its copy of the catalog lives.

```bash
skillshare role catalog add team ~/src/team-skills   # Register a catalog checkout
skillshare role list                                  # See available roles
skillshare role apply team/developer                  # Apply a role and sync
skillshare role apply team/reviewer --dry-run         # Preview a switch
skillshare role show                                  # The project's role and sources
skillshare role clear                                 # Remove the role
```

## When to Use {#when-to-use}

- A team keeps its skills, agents and rules in one Git repository and wants several projects to use the same set without copying it
- Different projects need different sets, such as a developer role and a reviewer role
- Skills created while working in a project should land in the team repository, ready to commit there

## Catalog Layout {#catalog-layout}

A catalog is a folder, usually a Git checkout, with one folder per role under `roles/`:

```text
team-skills/
├── roles/
│   ├── developer/
│   │   ├── role.yaml
│   │   ├── skills/        # sources.skills (default: skills/ when it exists)
│   │   ├── agents/        # sources.agents (default: agents/ when it exists)
│   │   └── extras/        # sources.extras (default: extras/ when it exists)
│   │       └── rules/
│   └── reviewer/
│       └── role.yaml
└── shared/                # anything the roles point at or link to
```

```yaml title="roles/developer/role.yaml"
description: Developer
sources:
  agents: ../../shared/agents     # relative to the role folder, inside the catalog
follow_source_links: true         # follow first-level links in the skills folder
targets:
  - name: claude
    skills:
      mode: symlink
  - name: cursor
    skills:
      mode: symlink
extras:
  - name: rules
    targets:
      - path: .claude/rules
  - name: instructions
    file: AGENTS.md
    targets:
      - path: .                   # ./AGENTS.md keeps its content; the role's block is appended
        mode: append
      - path: .
        as: CLAUDE.md             # ./CLAUDE.md imports the role's AGENTS.md
        mode: import
```

| Field | Description |
|-------|-------------|
| `description` | Shown by `role list` |
| `sources.skills`, `sources.agents`, `sources.extras` | Folders relative to the role folder. They must stay inside the catalog. An empty field uses the folder of the same name when it exists. |
| `follow_source_links` | Sets [`follow_source_links`](../targets/configuration.md#follow_source_links) in the project, so first-level links in the skills folder, for example to skills shared between roles, are discovered. |
| `targets` | Project targets, in the same form as [project targets](../../understand/project-skills.md). They replace the project's targets unless `--keep-targets` is passed. |
| `extras` | [Extras](./extras.md), read from `<sources.extras>/<name>`. A `source` field is refused; put the folder under the role's extras folder. |

## What Happens {#what-happens}

`role apply <catalog>/<role>`:

1. Resolves the catalog through `role_catalogs` in the global config and reads `roles/<role>/role.yaml`. An unknown catalog or role fails before anything is written.
2. Initializes the project with the role's targets when it has no `.skillshare/config.yaml` yet. Without targets in the role, run `skillshare init -p` first.
3. When the project already has a role, removes what that role added: its extras from the config, the whole-folder links sync made to its skills or agents folder (`symlink` mode), the per-skill and per-agent links into those folders (`merge` mode), links in the targets of its directory extras, and the targets of its single-file extras. Only links that resolve into the previous role's folders are removed; the catalog is never changed.
4. Writes `role: <catalog>/<role>`, the role's extras and, unless `--keep-targets`, its targets to the project config.
5. Runs `skillshare sync -p --all`, unless `--no-sync` or `--json` is passed.

Sources set under `sources:` in the project config take precedence over the role's. When the project's role cannot be resolved, for example because the catalog is not registered on this machine, project commands fail instead of falling back to `.skillshare/skills/`.

With a target in `symlink` mode, the target folder is a link to the role's skills folder. A skill created in it, such as `.claude/skills/new-skill/SKILL.md`, is written into the catalog checkout. Commit it there to share it.

The role's skills folder is the project's skills source, so `skillshare install -p` installs into it and `skillshare uninstall -p` moves skills out of it to the project trash. Both change the catalog for every project that uses the role. Set `sources.skills` in the project config to keep project-only skills separate.

`role clear` removes the role, its extras and its links the same way, keeps the targets and syncs.

## Options {#options}

| Flag | Applies to | Description |
|------|------------|-------------|
| `--keep-targets` | `apply` | Keep the project's targets instead of the role's |
| `--no-sync` | `apply`, `clear` | Change the config without syncing |
| `--dry-run, -n` | `apply`, `clear` | Preview the change; nothing is written |
| `--json` | all | Output as JSON; `apply` and `clear` do not sync |
| `--help, -h` | all | Show help |

## Global Config {#global-config}

`role catalog add` stores the absolute path of the checkout:

```yaml title="~/.config/skillshare/config.yaml"
role_catalogs:
  team: /home/me/src/team-skills
```

`role catalog remove` forgets the entry and leaves the folder alone.

## Example {#example}

```text
$ skillshare role apply team/developer
✓ Applied role team/developer → ~/src/team-skills/roles/developer
  Role        team/developer
  Skills      ~/src/team-skills/roles/developer/skills
  Agents      /work/app/.skillshare/agents
  Extras      ~/src/team-skills/roles/developer/extras
  Targets     claude
  Extra sets  rules

Skills
✓ claude    symlink created
...
```

## Limitations {#limitations}

- MCP servers, hooks and plugins are not part of a role.
- Copies made by a directory extra in `copy` mode stay in the target after a switch; they cannot be told apart from the project's own files.
- The dashboard shows the resolved sources but cannot apply a role.

## See Also {#see-also}

- [Project skills](../../understand/project-skills.md)
- [extras](./extras.md)
- [link](./link.md)
