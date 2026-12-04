package config

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// RoleManifestFile is the file that marks a role directory in a catalog.
const RoleManifestFile = "role.yaml"

// RolesDirName is the directory under a catalog root that holds its roles.
const RolesDirName = "roles"

var roleNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// ValidateRoleName checks a catalog or role name: a single path segment of
// letters, digits, dots, underscores and dashes.
func ValidateRoleName(kind, name string) error {
	if !roleNamePattern.MatchString(name) || name == "." || name == ".." {
		return fmt.Errorf("invalid %s name %q: use letters, digits, '.', '_' and '-'", kind, name)
	}
	return nil
}

// RoleManifest is a role's role.yaml. Source paths are relative to the role
// directory and must stay inside the catalog.
type RoleManifest struct {
	Description       string               `yaml:"description,omitempty"`
	Sources           RoleSources          `yaml:"sources,omitempty"`
	FollowSourceLinks bool                 `yaml:"follow_source_links,omitempty"`
	Targets           []ProjectTargetEntry `yaml:"targets,omitempty"`
	Extras            []ExtraConfig        `yaml:"extras,omitempty"`
}

// RoleSources are a role's source directories, relative to the role directory.
// An empty field defaults to the folder of the same name when it exists.
type RoleSources struct {
	Skills string `yaml:"skills,omitempty"`
	Agents string `yaml:"agents,omitempty"`
	Extras string `yaml:"extras,omitempty"`
}

// ResolvedRole is a role reference resolved against this machine's catalogs.
// Source fields are absolute; empty means the role provides no such source.
type ResolvedRole struct {
	Ref      string
	Catalog  string
	Name     string
	Root     string // catalog root
	Dir      string // role directory
	Manifest RoleManifest
	Skills   string
	Agents   string
	Extras   string
}

// ExtraNames returns the names of the extras the role declares.
func (r *ResolvedRole) ExtraNames() []string {
	names := make([]string, 0, len(r.Manifest.Extras))
	for _, extra := range r.Manifest.Extras {
		names = append(names, extra.Name)
	}
	return names
}

// ParseRoleRef splits "<catalog>/<role>" and validates both names.
func ParseRoleRef(ref string) (catalog, role string, err error) {
	catalog, role, ok := strings.Cut(ref, "/")
	if !ok {
		return "", "", fmt.Errorf("role %q must be written <catalog>/<role>", ref)
	}
	if err := ValidateRoleName("catalog", catalog); err != nil {
		return "", "", err
	}
	if err := ValidateRoleName("role", role); err != nil {
		return "", "", err
	}
	return catalog, role, nil
}

// LoadRoleCatalogs reads the role_catalogs map of the global config without
// loading or migrating the rest of it. A missing global config has none.
func LoadRoleCatalogs() (map[string]string, error) {
	data, err := os.ReadFile(ReadOnlyConfigPath())
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]string{}, nil
		}
		return nil, fmt.Errorf("failed to read global config: %w", err)
	}
	var partial struct {
		RoleCatalogs map[string]string `yaml:"role_catalogs"`
	}
	if err := yaml.Unmarshal(data, &partial); err != nil {
		return nil, fmt.Errorf("failed to parse global config: %w", err)
	}
	catalogs := make(map[string]string, len(partial.RoleCatalogs))
	for name, path := range partial.RoleCatalogs {
		catalogs[name] = expandPath(path)
	}
	return catalogs, nil
}

// ResolveRole resolves "<catalog>/<role>" against catalogs (name → root).
func ResolveRole(ref string, catalogs map[string]string) (*ResolvedRole, error) {
	catalogName, roleName, err := ParseRoleRef(ref)
	if err != nil {
		return nil, err
	}
	root, ok := catalogs[catalogName]
	if !ok {
		return nil, fmt.Errorf("role catalog %q is not registered on this machine: run 'skillshare role catalog add %s <path>'", catalogName, catalogName)
	}
	return LoadRole(catalogName, root, roleName)
}

// LoadRole reads roles/<name>/role.yaml under a catalog root.
func LoadRole(catalogName, root, name string) (*ResolvedRole, error) {
	if err := ValidateRoleName("role", name); err != nil {
		return nil, err
	}
	root = filepath.Clean(root)
	dir := filepath.Join(root, RolesDirName, name)
	data, err := os.ReadFile(filepath.Join(dir, RoleManifestFile))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("role %q not found in catalog %q (%s)", name, catalogName, root)
		}
		return nil, fmt.Errorf("failed to read role %q: %w", name, err)
	}
	var manifest RoleManifest
	if err := yaml.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("failed to parse %s of role %q: %w", RoleManifestFile, name, err)
	}
	role := &ResolvedRole{
		Ref:      catalogName + "/" + name,
		Catalog:  catalogName,
		Name:     name,
		Root:     root,
		Dir:      dir,
		Manifest: manifest,
	}
	for _, src := range []struct {
		kind, value string
		dest        *string
	}{
		{"skills", manifest.Sources.Skills, &role.Skills},
		{"agents", manifest.Sources.Agents, &role.Agents},
		{"extras", manifest.Sources.Extras, &role.Extras},
	} {
		path, err := resolveRoleSource(root, dir, src.kind, src.value)
		if err != nil {
			return nil, fmt.Errorf("role %q: %w", role.Ref, err)
		}
		*src.dest = path
	}
	if err := validateRoleManifest(manifest); err != nil {
		return nil, fmt.Errorf("role %q: %w", role.Ref, err)
	}
	return role, nil
}

// resolveRoleSource resolves a role source relative to its directory. An
// empty value means the folder named after kind, when it exists.
func resolveRoleSource(root, dir, kind, value string) (string, error) {
	if value == "" {
		path := filepath.Join(dir, kind)
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			return path, nil
		}
		return "", nil
	}
	if filepath.IsAbs(value) || filepath.VolumeName(value) != "" || strings.HasPrefix(value, "~") {
		return "", fmt.Errorf("sources.%s %q must be relative to the role directory", kind, value)
	}
	path := filepath.Join(dir, filepath.FromSlash(value))
	if rel, err := filepath.Rel(root, path); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("sources.%s %q leaves the catalog", kind, value)
	}
	return path, nil
}

func validateRoleManifest(manifest RoleManifest) error {
	seen := map[string]bool{}
	for _, target := range manifest.Targets {
		if strings.TrimSpace(target.Name) == "" {
			return fmt.Errorf("target with empty name")
		}
	}
	for _, extra := range manifest.Extras {
		if err := ValidateRoleName("extra", extra.Name); err != nil {
			return err
		}
		if seen[extra.Name] {
			return fmt.Errorf("extra %q is declared twice", extra.Name)
		}
		seen[extra.Name] = true
		if extra.Source != "" {
			return fmt.Errorf("extra %q: source is not supported in a role; put the folder under the role's extras source", extra.Name)
		}
	}
	return nil
}

// ListRoles returns the role names under a catalog root, sorted.
func ListRoles(root string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(root, RolesDirName))
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if !entry.IsDir() || ValidateRoleName("role", entry.Name()) != nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, RolesDirName, entry.Name(), RoleManifestFile)); err == nil {
			names = append(names, entry.Name())
		}
	}
	slices.Sort(names)
	return names, nil
}

// ResolvedRole returns the role resolved when the config was loaded, or nil.
func (c *ProjectConfig) ResolvedRole() *ResolvedRole { return c.role }

// SetResolvedRole sets the role and the resolution the effective sources use.
// A nil role clears both.
func (c *ProjectConfig) SetResolvedRole(role *ResolvedRole) {
	c.role = role
	c.Role = ""
	if role != nil {
		c.Role = role.Ref
	}
}

// ApplyRole replaces the parts of the config the previous role contributed
// with those of next: its extras, and, unless keepTargets, the targets.
// previous may be nil when it is unknown or could not be resolved.
func (c *ProjectConfig) ApplyRole(previous, next *ResolvedRole, keepTargets bool) {
	if previous != nil {
		names := previous.ExtraNames()
		c.Extras = slices.DeleteFunc(c.Extras, func(e ExtraConfig) bool { return slices.Contains(names, e.Name) })
		if previous.Manifest.FollowSourceLinks && (next == nil || !next.Manifest.FollowSourceLinks) {
			c.FollowSourceLinks = false
		}
	}
	if next == nil {
		c.SetResolvedRole(nil)
		return
	}
	for _, extra := range next.Manifest.Extras {
		if i := slices.IndexFunc(c.Extras, func(e ExtraConfig) bool { return e.Name == extra.Name }); i >= 0 {
			c.Extras[i] = extra
		} else {
			c.Extras = append(c.Extras, extra)
		}
	}
	if len(next.Manifest.Targets) > 0 && !keepTargets {
		c.Targets = append([]ProjectTargetEntry(nil), next.Manifest.Targets...)
	}
	if next.Manifest.FollowSourceLinks {
		c.FollowSourceLinks = true
	}
	c.SetResolvedRole(next)
}
