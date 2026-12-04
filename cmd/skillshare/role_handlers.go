package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"skillshare/internal/config"
	"skillshare/internal/oplog"
	"skillshare/internal/ui"
	"skillshare/internal/utils"
)

func roleCatalogAdd(opts roleOptions) error {
	start := time.Now()
	name, path := opts.args[0], opts.args[1]
	if err := config.ValidateRoleName("catalog", name); err != nil {
		return err
	}
	root, err := filepath.Abs(config.ExpandPath(path))
	if err != nil {
		return fmt.Errorf("cannot resolve %s: %w", path, err)
	}
	if info, err := os.Stat(filepath.Join(root, config.RolesDirName)); err != nil || !info.IsDir() {
		return fmt.Errorf("%s has no %s/ folder; a catalog holds %s/<role>/%s", utils.FoldHomePath(root), config.RolesDirName, config.RolesDirName, config.RoleManifestFile)
	}
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}
	previous, replaced := cfg.RoleCatalogs[name]
	if cfg.RoleCatalogs == nil {
		cfg.RoleCatalogs = map[string]string{}
	}
	cfg.RoleCatalogs[name] = root
	err = cfg.Save()
	logRoleOp(config.ConfigPath(), "role catalog add", map[string]any{"name": name, "path": root}, start, err)
	if err != nil {
		return fmt.Errorf("failed to save config: %w", err)
	}
	roles, _ := config.ListRoles(root)
	if opts.json {
		return writeJSON(roleCatalogJSON{Name: name, Path: root, Roles: roles})
	}
	verb := "Registered"
	if replaced && previous != root {
		verb = "Re-pointed"
	}
	fmt.Printf("%s %s catalog %s %s\n", ui.StyledMark(ui.MarkOK), verb, name, ui.DimText("→ "+utils.FoldHomePath(root)+" · "+plural(len(roles), "role")))
	ui.Next("skillshare role list "+name, "see its roles")
	return nil
}

func roleCatalogRemove(opts roleOptions) error {
	start := time.Now()
	name := opts.args[0]
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}
	if _, ok := cfg.RoleCatalogs[name]; !ok {
		return fmt.Errorf("role catalog %q is not registered", name)
	}
	delete(cfg.RoleCatalogs, name)
	err = cfg.Save()
	logRoleOp(config.ConfigPath(), "role catalog remove", map[string]any{"name": name}, start, err)
	if err != nil {
		return fmt.Errorf("failed to save config: %w", err)
	}
	if opts.json {
		return writeJSON(map[string]any{"removed": name})
	}
	fmt.Printf("%s Removed catalog %s %s\n", ui.StyledMark(ui.MarkOK), name, ui.DimText("· its folder is untouched"))
	ui.Note("Projects that use a " + name + "/ role fail to load until it is registered again.")
	return nil
}

type roleCatalogJSON struct {
	Name  string   `json:"name"`
	Path  string   `json:"path"`
	Roles []string `json:"roles"`
	Error string   `json:"error,omitempty"`
}

// loadRoleCatalogList returns the registered catalogs sorted by name, with
// their roles; a catalog whose folder cannot be read carries the error.
func loadRoleCatalogList(only string) ([]roleCatalogJSON, error) {
	catalogs, err := config.LoadRoleCatalogs()
	if err != nil {
		return nil, err
	}
	if only != "" {
		if _, ok := catalogs[only]; !ok {
			return nil, fmt.Errorf("role catalog %q is not registered", only)
		}
	}
	var list []roleCatalogJSON
	for name, root := range catalogs {
		if only != "" && name != only {
			continue
		}
		entry := roleCatalogJSON{Name: name, Path: root}
		roles, err := config.ListRoles(root)
		if err != nil {
			entry.Error = err.Error()
		}
		entry.Roles = roles
		list = append(list, entry)
	}
	slices.SortFunc(list, func(a, b roleCatalogJSON) int {
		if a.Name < b.Name {
			return -1
		}
		if a.Name > b.Name {
			return 1
		}
		return 0
	})
	return list, nil
}

func roleCatalogList(opts roleOptions) error {
	list, err := loadRoleCatalogList("")
	if err != nil {
		return err
	}
	if opts.json {
		return writeJSON(list)
	}
	if len(list) == 0 {
		fmt.Println("No role catalogs registered.")
		ui.Next("skillshare role catalog add <name> <path>", "register a catalog checkout")
		return nil
	}
	names := make([]string, len(list))
	for i, c := range list {
		names[i] = c.Name
	}
	width := ui.RowWidth(names...)
	for _, c := range list {
		if c.Error != "" {
			ui.Row(ui.MarkWarn, c.Name, utils.FoldHomePath(c.Path)+"  "+ui.DimText("unreadable: "+c.Error), width)
			continue
		}
		ui.Row(ui.MarkNone, c.Name, utils.FoldHomePath(c.Path)+"  "+ui.DimText(plural(len(c.Roles), "role")), width)
	}
	return nil
}

type roleListJSON struct {
	Ref         string `json:"ref"`
	Description string `json:"description,omitempty"`
	Error       string `json:"error,omitempty"`
}

func roleList(opts roleOptions) error {
	only := ""
	if len(opts.args) == 1 {
		only = opts.args[0]
	}
	list, err := loadRoleCatalogList(only)
	if err != nil {
		return err
	}
	var roles []roleListJSON
	for _, c := range list {
		for _, name := range c.Roles {
			entry := roleListJSON{Ref: c.Name + "/" + name}
			if role, err := config.LoadRole(c.Name, c.Path, name); err != nil {
				entry.Error = err.Error()
			} else {
				entry.Description = role.Manifest.Description
			}
			roles = append(roles, entry)
		}
	}
	if opts.json {
		return writeJSON(roles)
	}
	if len(roles) == 0 {
		if len(list) == 0 {
			fmt.Println("No role catalogs registered.")
			ui.Next("skillshare role catalog add <name> <path>", "register a catalog checkout")
			return nil
		}
		fmt.Println("No roles found.")
		return nil
	}
	refs := make([]string, len(roles))
	for i, r := range roles {
		refs[i] = r.Ref
	}
	width := ui.RowWidth(refs...)
	current := currentProjectRole()
	for _, r := range roles {
		mark, desc := ui.MarkNone, ui.DimText(r.Description)
		if r.Error != "" {
			mark, desc = ui.MarkWarn, ui.DimText(r.Error)
		} else if r.Ref == current {
			mark, desc = ui.MarkOK, ui.DimText(r.Description+"  (this project)")
		}
		ui.Row(mark, r.Ref, desc, width)
	}
	ui.Next("skillshare role apply <catalog>/<role>", "apply one to this project")
	return nil
}

// currentProjectRole returns the role of the project in the working
// directory, or "" when there is none.
func currentProjectRole() string {
	cwd, err := os.Getwd()
	if err != nil || !projectConfigExists(cwd) {
		return ""
	}
	cfg, err := config.LoadProjectWithoutRole(cwd)
	if err != nil {
		return ""
	}
	return cfg.Role
}

func logRoleOp(cfgPath, op string, args map[string]any, start time.Time, cmdErr error) {
	e := oplog.NewEntry(op, statusFromErr(cmdErr), time.Since(start))
	e.Args = args
	if cmdErr != nil {
		e.Message = cmdErr.Error()
	}
	oplog.WriteWithLimit(cfgPath, oplog.OpsFile, e, logMaxEntries()) //nolint:errcheck
}
