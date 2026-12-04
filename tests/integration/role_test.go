//go:build !online

package integration

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"skillshare/internal/testutil"
)

// setupRoleCatalog writes a catalog with two roles. dev links its skills
// folder into a project's .claude/skills and ships a rules extra; reviewer
// has its own skills and no extras.
func setupRoleCatalog(t *testing.T, sb *testutil.Sandbox) string {
	t.Helper()
	catalog := filepath.Join(sb.Root, "catalog")
	sb.WriteFile(filepath.Join(catalog, "roles", "dev", "role.yaml"), `description: Developer
targets:
  - name: claude
    skills:
      mode: symlink
extras:
  - name: rules
    targets:
      - path: .claude/rules
`)
	sb.WriteFile(filepath.Join(catalog, "roles", "dev", "skills", "build", "SKILL.md"), "---\nname: build\ndescription: Build\n---\n# Build\n")
	sb.WriteFile(filepath.Join(catalog, "roles", "dev", "extras", "rules", "style.md"), "# Style\n")
	sb.WriteFile(filepath.Join(catalog, "roles", "reviewer", "role.yaml"), `description: Reviewer
targets:
  - name: claude
    skills:
      mode: symlink
`)
	sb.WriteFile(filepath.Join(catalog, "roles", "reviewer", "skills", "review", "SKILL.md"), "---\nname: review\ndescription: Review\n---\n# Review\n")
	sb.WriteConfig("source: " + sb.SourcePath + "\ntargets: {}\n")
	sb.RunCLI("role", "catalog", "add", "team", catalog).AssertSuccess(t)
	return catalog
}

func newRoleProject(t *testing.T, sb *testutil.Sandbox) string {
	t.Helper()
	project := filepath.Join(sb.Root, "project")
	if err := os.MkdirAll(project, 0755); err != nil {
		t.Fatal(err)
	}
	return project
}

func TestRole_CatalogAddAndList(t *testing.T) {
	sb := testutil.NewSandbox(t)
	defer sb.Cleanup()
	catalog := setupRoleCatalog(t, sb)

	if cfg := sb.ReadFile(sb.ConfigPath); !strings.Contains(cfg, "role_catalogs:") || !strings.Contains(cfg, catalog) {
		t.Fatalf("global config should record the catalog:\n%s", cfg)
	}
	result := sb.RunCLI("role", "list")
	result.AssertSuccess(t)
	result.AssertRowContains(t, "team/dev", "Developer")
	result.AssertRowContains(t, "team/reviewer", "Reviewer")

	result = sb.RunCLI("role", "catalog", "add", "bad", sb.Root)
	result.AssertFailure(t)
	result.AssertAnyOutputContains(t, "has no roles/ folder")
}

func TestRole_ApplyInitializesAndLinksTheRoleFolder(t *testing.T) {
	sb := testutil.NewSandbox(t)
	defer sb.Cleanup()
	catalog := setupRoleCatalog(t, sb)
	project := newRoleProject(t, sb)

	result := sb.RunCLIInDir(project, "role", "apply", "team/dev")
	result.AssertSuccess(t)

	cfg := sb.ReadFile(filepath.Join(project, ".skillshare", "config.yaml"))
	if !strings.Contains(cfg, "role: team/dev") || strings.Contains(cfg, catalog) {
		t.Fatalf("project config should record only the role reference:\n%s", cfg)
	}
	link := filepath.Join(project, ".claude", "skills")
	if !sb.IsSymlink(link) {
		t.Fatalf("symlink mode should link the target to the role's skills folder")
	}
	if !sb.FileExists(filepath.Join(project, ".claude", "rules", "style.md")) {
		t.Error("the role's rules extra should be synced")
	}

	// Writing through the target lands in the catalog checkout.
	sb.WriteFile(filepath.Join(link, "new-skill", "SKILL.md"), "---\nname: new-skill\n---\n")
	if !sb.FileExists(filepath.Join(catalog, "roles", "dev", "skills", "new-skill", "SKILL.md")) {
		t.Error("a skill created in the target should be written into the role folder")
	}

	show := sb.RunCLIInDir(project, "role", "show", "--json")
	show.AssertSuccess(t)
	var view struct {
		Role   string `json:"role"`
		Skills string `json:"skills"`
	}
	if err := json.Unmarshal([]byte(show.Stdout), &view); err != nil {
		t.Fatalf("role show --json: %v\n%s", err, show.Stdout)
	}
	if view.Role != "team/dev" || view.Skills != filepath.Join(catalog, "roles", "dev", "skills") {
		t.Errorf("role show = %+v", view)
	}
}

func TestRole_SwitchReplacesSourcesAndRoleExtras(t *testing.T) {
	sb := testutil.NewSandbox(t)
	defer sb.Cleanup()
	catalog := setupRoleCatalog(t, sb)
	project := newRoleProject(t, sb)
	sb.RunCLIInDir(project, "role", "apply", "team/dev").AssertSuccess(t)

	result := sb.RunCLIInDir(project, "role", "apply", "team/reviewer")
	result.AssertSuccess(t)

	cfg := sb.ReadFile(filepath.Join(project, ".skillshare", "config.yaml"))
	if !strings.Contains(cfg, "role: team/reviewer") || strings.Contains(cfg, "name: rules") {
		t.Fatalf("switch should drop the previous role's extras:\n%s", cfg)
	}
	link := filepath.Join(project, ".claude", "skills")
	if !sb.FileExists(filepath.Join(link, "review", "SKILL.md")) || sb.FileExists(filepath.Join(link, "build")) {
		t.Errorf("target should now show the reviewer skills only: %v", sb.ListDir(link))
	}
	if !sb.FileExists(filepath.Join(catalog, "roles", "dev", "skills", "build", "SKILL.md")) {
		t.Error("switching must leave the previous role's folder untouched")
	}
	if _, err := os.Lstat(filepath.Join(project, ".claude", "rules", "style.md")); !os.IsNotExist(err) {
		t.Error("the previous role's rules links should be removed")
	}
	if !sb.FileExists(filepath.Join(catalog, "roles", "dev", "extras", "rules", "style.md")) {
		t.Error("removing the link must keep the catalog file")
	}
}

func TestRole_DryRunWritesNothing(t *testing.T) {
	sb := testutil.NewSandbox(t)
	defer sb.Cleanup()
	setupRoleCatalog(t, sb)
	project := newRoleProject(t, sb)

	result := sb.RunCLIInDir(project, "role", "apply", "team/dev", "--dry-run")
	result.AssertSuccess(t)
	result.AssertAnyOutputContains(t, "initialized first")
	if sb.FileExists(filepath.Join(project, ".skillshare")) {
		t.Error("dry run should not initialize the project")
	}
}

func TestRole_UnregisteredCatalogFailsClosed(t *testing.T) {
	sb := testutil.NewSandbox(t)
	defer sb.Cleanup()
	setupRoleCatalog(t, sb)
	project := newRoleProject(t, sb)
	sb.RunCLIInDir(project, "role", "apply", "team/dev").AssertSuccess(t)
	sb.RunCLI("role", "catalog", "remove", "team").AssertSuccess(t)

	result := sb.RunCLIInDir(project, "sync", "-p")
	result.AssertFailure(t)
	result.AssertAnyOutputContains(t, "role catalog add team")

	result = sb.RunCLIInDir(project, "role", "apply", "other/dev")
	result.AssertFailure(t)
	result.AssertAnyOutputContains(t, "not registered")
}

func TestRole_ClearRemovesRoleAndItsExtras(t *testing.T) {
	sb := testutil.NewSandbox(t)
	defer sb.Cleanup()
	setupRoleCatalog(t, sb)
	project := newRoleProject(t, sb)
	sb.RunCLIInDir(project, "role", "apply", "team/dev", "--no-sync").AssertSuccess(t)

	result := sb.RunCLIInDir(project, "role", "clear", "--no-sync")
	result.AssertSuccess(t)
	cfg := sb.ReadFile(filepath.Join(project, ".skillshare", "config.yaml"))
	if strings.Contains(cfg, "role:") || strings.Contains(cfg, "name: rules") {
		t.Fatalf("clear should remove the role and its extras:\n%s", cfg)
	}
	if !strings.Contains(cfg, "claude") {
		t.Fatalf("clear should keep the targets:\n%s", cfg)
	}
}

func TestRole_JSONOnNewProjectDoesNotInitialize(t *testing.T) {
	sb := testutil.NewSandbox(t)
	defer sb.Cleanup()
	setupRoleCatalog(t, sb)
	project := newRoleProject(t, sb)

	result := sb.RunCLIInDir(project, "role", "apply", "team/dev", "--json")
	result.AssertFailure(t)
	if sb.FileExists(filepath.Join(project, ".skillshare")) {
		t.Error("--json must not initialize the project")
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(result.Stdout), &payload); err != nil {
		t.Fatalf("stdout should be one JSON document: %v\n%s", err, result.Stdout)
	}
}

func TestRole_SwitchInMergeModeRemovesPreviousRoleLinks(t *testing.T) {
	sb := testutil.NewSandbox(t)
	defer sb.Cleanup()
	setupRoleCatalog(t, sb)
	project := newRoleProject(t, sb)
	sb.WriteProjectConfig(project, "targets:\n  - claude\n")
	sb.WriteFile(filepath.Join(project, ".claude", "skills", "own", "SKILL.md"), "---\nname: own\n---\n")
	sb.RunCLIInDir(project, "role", "apply", "team/dev", "--keep-targets").AssertSuccess(t)
	skills := filepath.Join(project, ".claude", "skills")
	if !sb.IsSymlink(filepath.Join(skills, "build")) {
		t.Fatalf("merge mode should link each skill: %v", sb.ListDir(skills))
	}

	sb.RunCLIInDir(project, "role", "apply", "team/reviewer", "--keep-targets").AssertSuccess(t)
	if _, err := os.Lstat(filepath.Join(skills, "build")); !os.IsNotExist(err) {
		t.Errorf("the previous role's skill link should be removed: %v", sb.ListDir(skills))
	}
	if !sb.FileExists(filepath.Join(skills, "review", "SKILL.md")) || !sb.FileExists(filepath.Join(skills, "own", "SKILL.md")) {
		t.Errorf("the new role's skills and the project's own should stay: %v", sb.ListDir(skills))
	}
}
