# CLI E2E Runbook: Role Catalogs

Validates applying, switching and clearing a project role from a catalog, and that a skill created in a symlinked target lands in the catalog.

## Scope

- `ss role catalog add` registers a catalog in the global config
- `ss role list` lists roles with their descriptions
- `ss role apply` initializes the project, writes only `role:` (no machine path) and syncs skills and extras
- A skill created in `.claude/skills/` is written into the catalog
- `ss role apply` to another role re-points the target and removes the previous role's extra links and instruction blocks
- `ss role clear` removes the role and keeps targets
- An unregistered catalog makes project commands fail closed

## Environment

Run inside the devcontainer with `ssenv` isolation. No network needed.

## Steps

### 1. Create a catalog with two roles

```bash
C=$(mktemp -d)/team-skills
mkdir -p $C/roles/dev/skills/build $C/roles/dev/extras/rules $C/roles/dev/extras/instructions $C/roles/rev/skills/review
printf -- '---\nname: build\ndescription: Build\n---\n' > $C/roles/dev/skills/build/SKILL.md
printf -- '---\nname: review\ndescription: Review\n---\n' > $C/roles/rev/skills/review/SKILL.md
echo '# Style' > $C/roles/dev/extras/rules/style.md
echo '# Team rules' > $C/roles/dev/extras/instructions/AGENTS.md
cat > $C/roles/dev/role.yaml <<'YAML'
description: Developer
targets:
  - name: claude
    skills:
      mode: symlink
extras:
  - name: rules
    targets:
      - path: .claude/rules
  - name: instructions
    file: AGENTS.md
    targets:
      - path: .
        mode: append
YAML
printf 'description: Reviewer\ntargets:\n  - name: claude\n    skills:\n      mode: symlink\n' > $C/roles/rev/role.yaml
ss role catalog add team $C
```

**Expected**: exit_code 0, output contains `Registered catalog team` and `2 roles`.

### 2. Apply a role to a new project

```bash
P=$(mktemp -d) && cd $P && printf '# Own\n' > AGENTS.md
ss role apply team/dev
grep -c "role: team/dev" .skillshare/config.yaml
readlink .claude/skills
grep -c "Team rules" AGENTS.md
```

**Expected**: exit_code 0, `1`, a path ending in `roles/dev/skills`, `1`. `.skillshare/config.yaml` contains no catalog path.

### 3. Create a skill through the target

```bash
mkdir -p .claude/skills/new && printf -- '---\nname: new\n---\n' > .claude/skills/new/SKILL.md
ls $C/roles/dev/skills
```

**Expected**: output lists `new`.

### 4. Switch roles

```bash
ss role apply team/rev
readlink .claude/skills
ls .claude/rules
cat AGENTS.md
```

**Expected**: exit_code 0, a path ending in `roles/rev/skills`, `.claude/rules` empty, `AGENTS.md` is `# Own` only.

### 5. Fail closed without the catalog

```bash
ss role catalog remove team
ss sync -p
```

**Expected**: exit_code 1, output contains `role catalog add team`.

### 6. Clear

```bash
ss role catalog add team $C
ss role clear --no-sync
grep -c "role:" .skillshare/config.yaml
```

**Expected**: `0`; targets still list `claude`.

## Pass Criteria

- [ ] All steps match their expected results
- [ ] The catalog folder is unchanged except for the skill created in step 3
