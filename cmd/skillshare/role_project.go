package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"skillshare/internal/config"
	"skillshare/internal/ui"
	"skillshare/internal/utils"
)

type roleProjectJSON struct {
	Role         string   `json:"role"`
	PreviousRole string   `json:"previousRole,omitempty"`
	Catalog      string   `json:"catalog,omitempty"`
	Dir          string   `json:"dir,omitempty"`
	Skills       string   `json:"skills,omitempty"`
	Agents       string   `json:"agents,omitempty"`
	Extras       string   `json:"extras,omitempty"`
	Targets      []string `json:"targets"`
	ExtraNames   []string `json:"extraNames"`
	DryRun       bool     `json:"dryRun,omitempty"`
	Synced       bool     `json:"synced"`
	Error        string   `json:"error,omitempty"`
}

func roleProjectView(cfg *config.ProjectConfig, root string) roleProjectJSON {
	view := roleProjectJSON{Role: cfg.Role, Targets: []string{}, ExtraNames: []string{}}
	if role := cfg.ResolvedRole(); role != nil {
		view.Catalog, view.Dir = role.Root, role.Dir
	}
	view.Skills = cfg.EffectiveSkillsSource(root)
	view.Agents = cfg.EffectiveAgentsSource(root)
	view.Extras = cfg.EffectiveExtrasSource(root)
	for _, t := range cfg.Targets {
		view.Targets = append(view.Targets, t.Name)
	}
	for _, e := range cfg.Extras {
		view.ExtraNames = append(view.ExtraNames, e.Name)
	}
	return view
}

func renderRoleProject(view roleProjectJSON) {
	labels := []string{"Role", "Skills", "Agents", "Extras", "Targets", "Extra sets"}
	width := ui.RowWidth(labels...)
	role := view.Role
	if view.PreviousRole != "" && view.PreviousRole != view.Role {
		role = view.PreviousRole + " → " + view.Role
	}
	if role == "" {
		role = "none"
	}
	ui.Row(ui.MarkNone, "Role", role, width)
	for _, row := range [][2]string{{"Skills", view.Skills}, {"Agents", view.Agents}, {"Extras", view.Extras}} {
		ui.Row(ui.MarkNone, row[0], utils.FoldHomePath(row[1]), width)
	}
	if len(view.Targets) > 0 {
		ui.Row(ui.MarkNone, "Targets", strings.Join(view.Targets, ", "), width)
	}
	if len(view.ExtraNames) > 0 {
		ui.Row(ui.MarkNone, "Extra sets", strings.Join(view.ExtraNames, ", "), width)
	}
}

func roleShow(opts roleOptions) error {
	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("cannot determine working directory: %w", err)
	}
	if !projectConfigExists(cwd) {
		return fmt.Errorf("no project config in %s: run 'skillshare role apply <catalog>/<role>' or 'skillshare init -p'", cwd)
	}
	applyModeLabel(modeProject)
	cfg, err := config.LoadProjectWithoutRole(cwd)
	if err != nil {
		return fmt.Errorf("failed to load project config: %w", err)
	}
	var resolveErr error
	if cfg.Role != "" {
		catalogs, err := config.LoadRoleCatalogs()
		if err != nil {
			return err
		}
		role, err := config.ResolveRole(cfg.Role, catalogs)
		if err != nil {
			resolveErr = err
		} else {
			cfg.SetResolvedRole(role)
		}
	}
	view := roleProjectView(cfg, cwd)
	if resolveErr != nil {
		view.Error = resolveErr.Error()
		view.Skills, view.Agents, view.Extras = "", "", ""
	}
	if opts.json {
		return writeJSON(view)
	}
	if resolveErr != nil {
		ui.Row(ui.MarkFail, "Role", cfg.Role, ui.RowWidth("Role"))
		return resolveErr
	}
	renderRoleProject(view)
	if cfg.Role == "" {
		ui.Next("skillshare role list", "see available roles")
	}
	return nil
}

func roleApply(opts roleOptions) error {
	catalogs, err := config.LoadRoleCatalogs()
	if err != nil {
		return err
	}
	next, err := config.ResolveRole(opts.args[0], catalogs)
	if err != nil {
		return err
	}
	return changeProjectRole(opts, catalogs, next)
}

func roleClear(opts roleOptions) error {
	catalogs, err := config.LoadRoleCatalogs()
	if err != nil {
		return err
	}
	return changeProjectRole(opts, catalogs, nil)
}

// changeProjectRole applies next to the project in the working directory, or
// clears its role when next is nil, then syncs unless told not to.
func changeProjectRole(opts roleOptions, catalogs map[string]string, next *config.ResolvedRole) error {
	start := time.Now()
	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("cannot determine working directory: %w", err)
	}
	applyModeLabel(modeProject)
	initialized := projectConfigExists(cwd)
	if !initialized && next == nil {
		return fmt.Errorf("no project config in %s", cwd)
	}
	if !initialized && opts.json && !opts.dryRun {
		// Initialization prints its own report, which would break the JSON document.
		return fmt.Errorf("no project config in %s: run 'skillshare init -p' first, or apply without --json", cwd)
	}
	if !initialized && len(next.Manifest.Targets) == 0 {
		return fmt.Errorf("role %s sets no targets: run 'skillshare init -p' first, then apply it", next.Ref)
	}

	cfg := &config.ProjectConfig{}
	if initialized {
		if cfg, err = config.LoadProjectWithoutRole(cwd); err != nil {
			return fmt.Errorf("failed to load project config: %w", err)
		}
	}
	var previous *config.ResolvedRole
	previousRef := cfg.Role
	if previousRef != "" {
		if previous, err = config.ResolveRole(previousRef, catalogs); err != nil {
			// Its extras cannot be told apart from the project's own; keep them.
			msg := fmt.Sprintf("Previous role %s cannot be resolved (%v); its links and extras are kept", previousRef, err)
			if opts.json {
				fmt.Fprintln(os.Stderr, "! "+msg) // stdout carries only the JSON document
			} else {
				ui.Warning("%s", msg)
			}
			previous = nil
		}
	}
	if next == nil && previousRef == "" {
		if opts.json {
			return writeJSON(roleProjectView(cfg, cwd))
		}
		fmt.Println("This project has no role.")
		return nil
	}

	before := *cfg
	before.Targets = slices.Clone(cfg.Targets)
	before.SetResolvedRole(previous)
	cfg.ApplyRole(previous, next, opts.keepTargets)
	view := roleProjectView(cfg, cwd)
	view.PreviousRole = previousRef
	view.DryRun = opts.dryRun

	if opts.dryRun {
		if opts.json {
			return writeJSON(view)
		}
		ui.Section("Dry run: role change")
		renderRoleProject(view)
		if !initialized {
			ui.Note("The project would be initialized first.")
		}
		return nil
	}

	op := "role apply"
	opArgs := map[string]any{"role": cfg.Role, "previous": previousRef}
	if next == nil {
		op = "role clear"
	}
	fail := func(err error) error {
		logRoleOp(config.ProjectConfigPath(cwd), op, opArgs, start, err)
		return err
	}

	if !initialized {
		names := make([]string, 0, len(next.Manifest.Targets))
		for _, t := range next.Manifest.Targets {
			names = append(names, t.Name)
		}
		if err := performProjectInit(cwd, projectInitOptions{targets: names}); err != nil {
			return fail(fmt.Errorf("failed to initialize project: %w", err))
		}
		// Keep what init wrote (gitignore entries, defaults) and apply on top.
		fresh, err := config.LoadProjectWithoutRole(cwd)
		if err != nil {
			return fail(fmt.Errorf("failed to load project config: %w", err))
		}
		fresh.ApplyRole(nil, next, opts.keepTargets)
		cfg = fresh
	}

	if previous != nil {
		if err := releasePreviousRole(cwd, &before, previous, next); err != nil {
			return fail(err)
		}
	}

	err = cfg.Save(cwd)
	logRoleOp(config.ProjectConfigPath(cwd), op, opArgs, start, err)
	if err != nil {
		return fmt.Errorf("failed to save project config: %w", err)
	}

	// JSON keeps stdout to one document, so it never runs sync itself.
	if opts.json {
		return writeJSON(view)
	}
	if next == nil {
		fmt.Printf("%s Cleared role %s\n", ui.StyledMark(ui.MarkOK), previousRef)
	} else {
		fmt.Printf("%s Applied role %s %s\n", ui.StyledMark(ui.MarkOK), next.Ref, ui.DimText("→ "+utils.FoldHomePath(next.Dir)))
	}
	renderRoleProject(view)
	if opts.noSync {
		ui.Next("skillshare sync -p", "link the role into your targets")
		return nil
	}
	fmt.Println()
	return cmdSync([]string{"--project", "--all"})
}

// releasePreviousRole undoes what sync linked from the previous role and
// would otherwise block or outlive the switch: a whole-folder symlink to its
// skills or agents folder, the per-item links merge mode made into them (sync
// keeps a link into a folder that is no longer the source), and the targets of
// extras the next role does not keep. Only links into the previous role's
// folders are removed.
func releasePreviousRole(cwd string, before *config.ProjectConfig, previous, next *config.ResolvedRole) error {
	targets, _ := config.ResolveValidProjectTargets(cwd, before)
	for _, target := range targets {
		for _, pair := range [][2]string{
			{target.SkillsConfig().Path, previous.Skills},
			{target.AgentsConfig().Path, previous.Agents},
		} {
			if err := removeLinkTo(pair[0], pair[1]); err != nil {
				return err
			}
			if err := removeLinksInto(pair[0], pair[1]); err != nil {
				return err
			}
		}
	}
	extrasParent := before.EffectiveExtrasSource(cwd)
	for _, extra := range previous.Manifest.Extras {
		if next != nil && slices.Contains(next.ExtraNames(), extra.Name) {
			continue // the next role's extra of the same name takes over its targets
		}
		sourceDir := config.ResolveExtrasSourceDirProject(extra, extrasParent, cwd)
		if extra.File != "" {
			if _, err := restoreExtraFileTargets(extra, sourceDir, modeProject, cwd); err != nil {
				return fmt.Errorf("failed to restore the targets of extra %q: %w", extra.Name, err)
			}
			continue
		}
		// Sync no longer visits a dropped directory extra, so its links would
		// stay behind. Copies cannot be told from the project's own files.
		for _, target := range extra.Targets {
			dir := canonicalExtraTargetPath(modeProject, cwd, target.Path)
			if err := removeLinkTo(dir, sourceDir); err != nil {
				return err
			}
			if err := removeLinksInto(dir, sourceDir); err != nil {
				return err
			}
		}
	}
	return nil
}

// removeLinksInto removes the symlinks under dir that point inside source,
// either as written or once resolved. A dir that is itself a link is left to
// removeLinkTo: walking through it could reach another role's folder.
func removeLinksInto(dir, source string) error {
	if dir == "" || source == "" {
		return nil
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return nil
	}
	roots := []string{filepath.Clean(source)}
	if resolved, err := filepath.EvalSymlinks(source); err == nil {
		roots = append(roots, resolved)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		if entry.Type()&os.ModeSymlink == 0 {
			if entry.IsDir() {
				if err := removeLinksInto(path, source); err != nil {
					return err
				}
			}
			continue
		}
		candidates := []string{}
		if target, err := os.Readlink(path); err == nil {
			if !filepath.IsAbs(target) {
				target = filepath.Join(dir, target)
			}
			candidates = append(candidates, filepath.Clean(target))
		}
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			candidates = append(candidates, resolved)
		}
		if !anyWithin(candidates, roots) {
			continue
		}
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("failed to unlink %s: %w", path, err)
		}
	}
	return nil
}

func anyWithin(paths, roots []string) bool {
	for _, p := range paths {
		for _, root := range roots {
			if rel, err := filepath.Rel(root, p); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return true
			}
		}
	}
	return false
}

// removeLinkTo removes link when it is a symlink that resolves to dir.
func removeLinkTo(link, dir string) error {
	if link == "" || dir == "" {
		return nil
	}
	info, err := os.Lstat(link)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		return nil
	}
	resolved, err := filepath.EvalSymlinks(link)
	if err != nil {
		return nil
	}
	want, err := filepath.EvalSymlinks(dir)
	if err != nil || !utils.PathsEqual(resolved, want) {
		return nil
	}
	if err := os.Remove(link); err != nil {
		return fmt.Errorf("failed to unlink %s: %w", link, err)
	}
	return nil
}
