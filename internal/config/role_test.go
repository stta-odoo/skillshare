package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeRoleFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestParseRoleRef(t *testing.T) {
	for _, tc := range []struct {
		ref, catalog, role string
		ok                 bool
	}{
		{"odoo/developer", "odoo", "developer", true},
		{"odoo/odoo_developer", "odoo", "odoo_developer", true},
		{"developer", "", "", false},
		{"odoo/../x", "", "", false},
		{"odoo/a/b", "", "", false},
		{"/developer", "", "", false},
	} {
		catalog, role, err := ParseRoleRef(tc.ref)
		if (err == nil) != tc.ok || catalog != tc.catalog || role != tc.role {
			t.Errorf("ParseRoleRef(%q) = %q, %q, %v", tc.ref, catalog, role, err)
		}
	}
}

func TestLoadRole_DefaultsAndExplicitSources(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "roles", "dev")
	writeRoleFile(t, filepath.Join(dir, "role.yaml"), "description: Dev\nsources:\n  agents: ../../shared/agents\n")
	os.MkdirAll(filepath.Join(dir, "skills"), 0755)
	os.MkdirAll(filepath.Join(root, "shared", "agents"), 0755)

	role, err := LoadRole("team", root, "dev")
	if err != nil {
		t.Fatalf("LoadRole: %v", err)
	}
	if role.Ref != "team/dev" || role.Manifest.Description != "Dev" {
		t.Errorf("role = %+v", role)
	}
	if role.Skills != filepath.Join(dir, "skills") {
		t.Errorf("Skills = %q, want the existing skills folder", role.Skills)
	}
	if role.Agents != filepath.Join(root, "shared", "agents") {
		t.Errorf("Agents = %q", role.Agents)
	}
	if role.Extras != "" {
		t.Errorf("Extras = %q, want empty for a missing folder", role.Extras)
	}
}

func TestLoadRole_RejectsEscapes(t *testing.T) {
	root := t.TempDir()
	for _, manifest := range []string{
		"sources:\n  skills: ../../../outside\n",
		"sources:\n  skills: /abs\n",
		"sources:\n  skills: ~/skills\n",
		"extras:\n  - name: rules\n    source: ./x\n    targets: []\n",
		"extras:\n  - name: rules\n    targets: []\n  - name: rules\n    targets: []\n",
	} {
		writeRoleFile(t, filepath.Join(root, "roles", "dev", "role.yaml"), manifest)
		if _, err := LoadRole("team", root, "dev"); err == nil {
			t.Errorf("LoadRole accepted %q", manifest)
		}
	}
}

func TestResolveRole_UnregisteredCatalog(t *testing.T) {
	_, err := ResolveRole("team/dev", map[string]string{})
	if err == nil || !strings.Contains(err.Error(), "role catalog add team") {
		t.Fatalf("err = %v, want a hint to register the catalog", err)
	}
}

func TestListRoles(t *testing.T) {
	root := t.TempDir()
	writeRoleFile(t, filepath.Join(root, "roles", "b", "role.yaml"), "")
	writeRoleFile(t, filepath.Join(root, "roles", "a", "role.yaml"), "")
	os.MkdirAll(filepath.Join(root, "roles", "no-manifest"), 0755)
	names, err := ListRoles(root)
	if err != nil || !slices.Equal(names, []string{"a", "b"}) {
		t.Fatalf("ListRoles = %v, %v", names, err)
	}
}

func TestLoadProject_ResolvesRoleSources(t *testing.T) {
	home := t.TempDir()
	cfgPath := filepath.Join(home, "config.yaml")
	t.Setenv("SKILLSHARE_CONFIG", cfgPath)
	catalog := filepath.Join(home, "catalog")
	writeRoleFile(t, filepath.Join(catalog, "roles", "dev", "role.yaml"), "")
	os.MkdirAll(filepath.Join(catalog, "roles", "dev", "skills"), 0755)
	writeRoleFile(t, cfgPath, "role_catalogs:\n  team: "+catalog+"\ntargets: {}\n")

	project := t.TempDir()
	writeRoleFile(t, filepath.Join(project, ".skillshare", "config.yaml"), "role: team/dev\ntargets:\n  - claude\n")
	cfg, err := LoadProject(project)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	if got := cfg.EffectiveSkillsSource(project); got != filepath.Join(catalog, "roles", "dev", "skills") {
		t.Errorf("skills source = %q", got)
	}
	if got := cfg.EffectiveAgentsSource(project); got != filepath.Join(project, ".skillshare", "agents") {
		t.Errorf("agents source = %q, want the project default when the role has none", got)
	}

	// An explicit project source wins over the role.
	writeRoleFile(t, filepath.Join(project, ".skillshare", "config.yaml"), "role: team/dev\nsources:\n  skills: ./docs\ntargets: []\n")
	cfg, err = LoadProject(project)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	if got := cfg.EffectiveSkillsSource(project); got != filepath.Join(project, "docs") {
		t.Errorf("skills source = %q, want the explicit source", got)
	}
}

func TestLoadProject_UnresolvedRoleFailsClosed(t *testing.T) {
	t.Setenv("SKILLSHARE_CONFIG", filepath.Join(t.TempDir(), "missing.yaml"))
	project := t.TempDir()
	writeRoleFile(t, filepath.Join(project, ".skillshare", "config.yaml"), "role: team/dev\ntargets: []\n")
	if _, err := LoadProject(project); err == nil {
		t.Fatal("LoadProject should fail instead of falling back to the default source")
	}
	cfg, err := LoadProjectWithoutRole(project)
	if err != nil || cfg.Role != "team/dev" || cfg.ResolvedRole() != nil {
		t.Fatalf("LoadProjectWithoutRole = %+v, %v", cfg, err)
	}
}

func TestApplyRole_ReplacesPreviousRoleParts(t *testing.T) {
	prev := &ResolvedRole{Ref: "team/a", Manifest: RoleManifest{
		FollowSourceLinks: true,
		Extras:            []ExtraConfig{{Name: "rules"}, {Name: "commands"}},
	}}
	next := &ResolvedRole{Ref: "team/b", Manifest: RoleManifest{
		Targets: []ProjectTargetEntry{{Name: "cursor"}},
		Extras:  []ExtraConfig{{Name: "rules", File: "AGENTS.md"}},
	}}
	cfg := &ProjectConfig{
		Role:              "team/a",
		FollowSourceLinks: true,
		Targets:           []ProjectTargetEntry{{Name: "claude"}},
		Extras:            []ExtraConfig{{Name: "rules"}, {Name: "commands"}, {Name: "own"}},
	}
	cfg.ApplyRole(prev, next, false)

	if cfg.Role != "team/b" || cfg.ResolvedRole() != next {
		t.Errorf("role = %q", cfg.Role)
	}
	if len(cfg.Targets) != 1 || cfg.Targets[0].Name != "cursor" {
		t.Errorf("targets = %+v", cfg.Targets)
	}
	var names []string
	for _, e := range cfg.Extras {
		names = append(names, e.Name)
	}
	if !slices.Equal(names, []string{"own", "rules"}) || cfg.Extras[1].File != "AGENTS.md" {
		t.Errorf("extras = %+v", cfg.Extras)
	}
	if cfg.FollowSourceLinks {
		t.Error("follow_source_links set by the previous role should be cleared")
	}

	cfg.ApplyRole(next, nil, false)
	if cfg.Role != "" || len(cfg.Extras) != 1 || len(cfg.Targets) != 1 {
		t.Errorf("after clear: role=%q extras=%+v targets=%+v", cfg.Role, cfg.Extras, cfg.Targets)
	}
}

func TestApplyRole_KeepTargets(t *testing.T) {
	cfg := &ProjectConfig{Targets: []ProjectTargetEntry{{Name: "claude"}}}
	cfg.ApplyRole(nil, &ResolvedRole{Ref: "team/b", Manifest: RoleManifest{Targets: []ProjectTargetEntry{{Name: "cursor"}}}}, true)
	if cfg.Targets[0].Name != "claude" {
		t.Errorf("targets = %+v, want kept", cfg.Targets)
	}
}
