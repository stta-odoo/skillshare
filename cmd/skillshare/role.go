package main

import (
	"fmt"
	"slices"
	"strings"
)

// roleOptions is a parsed role command line.
type roleOptions struct {
	action      string // catalog-add, catalog-remove, catalog-list, list, show, apply, clear
	args        []string
	json        bool
	dryRun      bool
	noSync      bool
	keepTargets bool
}

// roleActionFlags lists the flags each action accepts.
var roleActionFlags = map[string][]string{
	"catalog-add":    {"--json"},
	"catalog-remove": {"--json"},
	"catalog-list":   {"--json"},
	"list":           {"--json"},
	"show":           {"--json"},
	"apply":          {"--dry-run", "-n", "--no-sync", "--keep-targets", "--json"},
	"clear":          {"--dry-run", "-n", "--no-sync", "--json"},
}

// roleActionArgs is the number of positional arguments each action takes.
var roleActionArgs = map[string][2]int{ // min, max
	"catalog-add":    {2, 2},
	"catalog-remove": {1, 1},
	"catalog-list":   {0, 0},
	"list":           {0, 1},
	"show":           {0, 0},
	"apply":          {1, 1},
	"clear":          {0, 0},
}

func parseRoleArgs(args []string) (roleOptions, error) {
	var opts roleOptions
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		opts.action = "help"
		return opts, nil
	}
	opts.action, args = args[0], args[1:]
	if opts.action == "catalog" {
		if len(args) == 0 {
			return opts, fmt.Errorf("role catalog requires add, remove or list")
		}
		opts.action, args = "catalog-"+args[0], args[1:]
	}
	allowed, ok := roleActionFlags[opts.action]
	if !ok {
		return opts, fmt.Errorf("unknown role command: %s", strings.TrimPrefix(opts.action, "catalog-"))
	}
	options := true
	for _, arg := range args {
		switch {
		case options && arg == "--":
			options = false
		case options && (arg == "--help" || arg == "-h"):
			opts.action = "help"
			return opts, nil
		case options && strings.HasPrefix(arg, "-"):
			if !slices.Contains(allowed, arg) {
				return opts, fmt.Errorf("unknown option for role %s: %s", strings.ReplaceAll(opts.action, "-", " "), arg)
			}
			switch arg {
			case "--json":
				opts.json = true
			case "--dry-run", "-n":
				opts.dryRun = true
			case "--no-sync":
				opts.noSync = true
			case "--keep-targets":
				opts.keepTargets = true
			}
		default:
			opts.args = append(opts.args, arg)
		}
	}
	limits := roleActionArgs[opts.action]
	if len(opts.args) < limits[0] || len(opts.args) > limits[1] {
		return opts, fmt.Errorf("role %s: expected %s", strings.ReplaceAll(opts.action, "-", " "), roleUsage(opts.action))
	}
	return opts, nil
}

func roleUsage(action string) string {
	switch action {
	case "catalog-add":
		return "<name> <path>"
	case "catalog-remove":
		return "<name>"
	case "list":
		return "at most one catalog name"
	case "apply":
		return "<catalog>/<role>"
	}
	return "no arguments"
}

func cmdRole(args []string) error {
	opts, err := parseRoleArgs(args)
	if err != nil {
		if hasFlag(args, "--json") {
			return writeJSONError(err)
		}
		return err
	}
	if opts.action == "help" {
		printRoleHelp()
		return nil
	}
	err = runRole(opts)
	if err != nil && opts.json {
		if _, ok := err.(*jsonSilentError); !ok {
			return writeJSONError(err)
		}
	}
	return err
}

func runRole(opts roleOptions) error {
	switch opts.action {
	case "catalog-add":
		return roleCatalogAdd(opts)
	case "catalog-remove":
		return roleCatalogRemove(opts)
	case "catalog-list":
		return roleCatalogList(opts)
	case "list":
		return roleList(opts)
	case "show":
		return roleShow(opts)
	case "apply":
		return roleApply(opts)
	case "clear":
		return roleClear(opts)
	}
	return fmt.Errorf("unknown role command: %s", opts.action)
}

func printRoleHelp() {
	printHelp("skillshare role <command> [options]", "Apply a named role from a role catalog to the current project. A catalog is\na folder, usually a Git checkout, with roles/<role>/role.yaml. A role names\nits skills, agents and extras folders, and may set targets and extras.\nThe project records only <catalog>/<role>; each machine registers where its\ncatalog checkout lives, so the project config stays portable.",
		helpGroup{title: "Commands", rows: []helpRow{
			{"catalog add <name> <path>", "Register a catalog checkout on this machine"},
			{"catalog remove <name>", "Forget a catalog (its folder is untouched)"},
			{"catalog list", "List registered catalogs"},
			{"list [catalog]", "List the roles in registered catalogs"},
			{"show", "Show the project's role and the sources it resolves to"},
			{"apply <catalog>/<role>", "Apply or switch the project's role, then sync"},
			{"clear", "Remove the role and the extras it added, then sync"},
		}},
		helpGroup{title: "Options", rows: []helpRow{
			{"--keep-targets", "apply: keep the project's targets instead of the role's"},
			{"--no-sync", "apply, clear: change the config without syncing"},
			{"-n, --dry-run", "apply, clear: preview the change"},
			{"--json", "Output as JSON"},
		}},
		helpNotes("Notes",
			"Role sources apply where the project config leaves sources unset.",
			"With a target in symlink mode, a skill created in the target folder is",
			"written into the role's folder in the catalog checkout.",
		),
		helpExamples(
			helpRow{"skillshare role catalog add team ~/src/team-skills", "Register a checkout"},
			helpRow{"skillshare role list", "See available roles"},
			helpRow{"skillshare role apply team/developer", "Apply a role and sync"},
			helpRow{"skillshare role apply team/reviewer --dry-run", "Preview a switch"},
		),
	)
}
