package command

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"time"

	"github.com/smedijan/moongate/internal/config"
	"github.com/smedijan/moongate/internal/inventory"
	"github.com/smedijan/moongate/internal/worktree"
	"github.com/spf13/cobra"
)

type checkOptions struct{ inventoryDir, workspace string }

func configuredWorkspaces(opts checkOptions) ([]config.Workspace, error) {
	path, err := config.Find()
	if err != nil {
		return nil, err
	}
	cfg, err := config.Load(path)
	if err != nil {
		return nil, err
	}
	if opts.workspace == "" {
		return cfg.Workspaces, nil
	}
	for _, workspace := range cfg.Workspaces {
		if workspace.Name == opts.workspace {
			return []config.Workspace{workspace}, nil
		}
	}
	return nil, fmt.Errorf("unknown workspace %q", opts.workspace)
}

type checkResult struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Report any    `json:"report"`
	render func(io.Writer) error
}

type checkDefinition struct {
	name, summary string
	run           func(checkOptions) checkResult
}

// checkCatalog is the sole registration point: entries become subcommands and
// participate in the default run, with shared output and exit-code handling.
func checkCatalog() []checkDefinition {
	return []checkDefinition{
		{"worktrees", "Check worktree status in configured workspaces", checkWorktrees},
		{"inventory", "Check repository inventory against local primary clones", checkInventory},
	}
}

func result(name string, report any, failed bool, render func(io.Writer) error) checkResult {
	status := "passed"
	if failed {
		status = "failed"
	}
	return checkResult{Name: name, Status: status, Report: report, render: render}
}

func checkWorktrees(opts checkOptions) checkResult {
	workspaces, err := configuredWorkspaces(opts)
	report := worktree.Report{Worktrees: []worktree.Entry{}, Errors: []string{}}
	if err != nil {
		report.Errors = append(report.Errors, err.Error())
	} else {
		report = worktreeReport(workspaces, time.Now())
	}
	return result("worktrees", report, hasProblems(report), func(out io.Writer) error { return writeCheckReport(out, out, report) })
}

func checkInventory(opts checkOptions) checkResult {
	report := inventory.Report{Missing: []string{}, Unlisted: []string{}, Errors: []string{}}
	workspaces, err := configuredWorkspaces(opts)
	if err == nil && opts.inventoryDir != "" && len(workspaces) != 1 {
		err = errors.New("--inventory requires a single workspace; select one with --workspace")
	}
	if err != nil {
		report.Errors = append(report.Errors, err.Error())
	} else {
		for _, workspace := range workspaces {
			location := workspace.Inventory
			if opts.inventoryDir != "" {
				location = opts.inventoryDir
			}
			m, err := inventory.Load(location, workspace.Root)
			if err != nil {
				report.Errors = append(report.Errors, fmt.Sprintf("%s: %v", workspace.Name, err))
				continue
			}
			part := inventory.Check(m)
			report.Missing = append(report.Missing, part.Missing...)
			report.Unlisted = append(report.Unlisted, part.Unlisted...)
			report.Errors = append(report.Errors, part.Errors...)
		}
	}
	sort.Strings(report.Missing)
	sort.Strings(report.Unlisted)
	sort.Strings(report.Errors)
	return result("inventory", report, report.Failed(), func(out io.Writer) error { return writeInventoryReport(out, report) })
}

func writeInventoryReport(out io.Writer, report inventory.Report) error {
	w := bufio.NewWriter(out)
	_, _ = fmt.Fprintln(w, "Inventory")
	if !report.Failed() {
		_, _ = fmt.Fprintln(w, "\n  No issues found.")
	}
	for _, group := range []struct {
		title string
		paths []string
	}{
		{"Missing primary clones", report.Missing}, {"Unlisted primary clones", report.Unlisted}, {"Errors", report.Errors},
	} {
		if len(group.paths) == 0 {
			continue
		}
		_, _ = fmt.Fprintf(w, "\n  %s\n", group.title)
		for _, path := range group.paths {
			line(w, "    ", shortPath(path))
		}
	}
	return w.Flush()
}

func newCheck() *cobra.Command {
	var jsonOutput bool
	opts := checkOptions{}
	catalog := checkCatalog()
	cmd := &cobra.Command{
		Use: "check", Short: "Run repository health checks",
		Long:    "Run all repository health checks, or select a check by subcommand. Checks are read-only; findings are not exempted or automatically repaired.",
		Example: "  moongate check\n  moongate check inventory --json\n  moongate check worktrees",
		Args:    cobra.NoArgs,
	}
	cmd.PersistentFlags().BoolVar(&jsonOutput, "json", false, "output check results as JSON")
	cmd.PersistentFlags().StringVar(&opts.inventoryDir, "inventory", "", "override the YAML inventory file or directory for one workspace")
	cmd.PersistentFlags().StringVar(&opts.workspace, "workspace", "", "check only the named configured workspace")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		return runChecks(cmd.OutOrStdout(), catalog, opts, jsonOutput)
	}
	for _, definition := range catalog {
		cmd.AddCommand(&cobra.Command{
			Use: definition.name, Short: definition.summary, Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return runChecks(cmd.OutOrStdout(), []checkDefinition{definition}, opts, jsonOutput)
			},
		})
	}
	return cmd
}

func runChecks(out io.Writer, checks []checkDefinition, opts checkOptions, jsonOutput bool) error {
	results := make([]checkResult, 0, len(checks))
	failed := false
	for i, check := range checks {
		r := check.run(opts)
		results = append(results, r)
		failed = failed || r.Status == "failed"
		if !jsonOutput {
			if i > 0 {
				if _, err := fmt.Fprintln(out); err != nil {
					return err
				}
			}
			if err := r.render(out); err != nil {
				return err
			}
		}
	}
	if jsonOutput {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(struct {
			Checks []checkResult `json:"checks"`
		}{results}); err != nil {
			return err
		}
	}
	if failed {
		return ErrReported
	}
	return nil
}
