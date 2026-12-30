package command

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/smedijan/moongate/internal/config"
	"github.com/smedijan/moongate/internal/worktree"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

var ErrReported = errors.New("errors already reported")

func checkWorkspaces(now time.Time) (worktree.Report, error) {
	workspaces, err := configuredWorkspaces(checkOptions{})
	if err != nil {
		return worktree.Report{}, err
	}
	return worktreeReport(workspaces, now), nil
}

func worktreeReport(workspaces []config.Workspace, now time.Time) worktree.Report {
	report := worktree.Report{Worktrees: []worktree.Entry{}, Errors: []string{}}
	for _, workspace := range workspaces {
		part := worktree.Check(workspace.Root, workspace.GitHubAccount, now)
		report.Worktrees = append(report.Worktrees, part.Worktrees...)
		report.Errors = append(report.Errors, part.Errors...)
	}
	return checkIssues(report)
}
func hasProblems(r worktree.Report) bool {
	if len(r.Errors) > 0 {
		return true
	}
	for _, e := range r.Worktrees {
		if e.Classification == "invalid" || (e.Classification == "unknown" && !e.Primary && !e.Worktree.Bare && !e.Worktree.Detached && !e.Worktree.Prunable) {
			return true
		}
	}
	return false
}
func checkIssues(report worktree.Report) worktree.Report {
	filtered := worktree.Report{Worktrees: []worktree.Entry{}, Errors: report.Errors}
	for _, e := range report.Worktrees {
		if e.Classification == "merged" || e.Classification == "stale" || e.Classification == "invalid" || e.Classification == "unknown" || e.Warning != "" {
			filtered.Worktrees = append(filtered.Worktrees, e)
		}
	}
	return filtered
}
func shortPath(path string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	rel, err := filepath.Rel(home, path)
	if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		if rel == "." {
			return "~"
		}
		return "~/" + filepath.ToSlash(rel)
	}
	return path
}

// Limit lines to 140 runes, including indentation, without dropping information.
func line(w io.Writer, indent, text string) {
	width := 140 - len([]rune(indent))
	if width < 1 {
		width = 1
	}
	r := []rune(text)
	if len(r) == 0 {
		_, _ = fmt.Fprintln(w, indent)
		return
	}
	for len(r) > width {
		_, _ = fmt.Fprintf(w, "%s%s\n", indent, string(r[:width]))
		r = r[width:]
	}
	_, _ = fmt.Fprintf(w, "%s%s\n", indent, string(r))
}
func writeCheckReport(out, _ io.Writer, report worktree.Report) error {
	w := bufio.NewWriter(out)
	_, _ = fmt.Fprintln(w, "Worktrees")
	if len(report.Worktrees) == 0 && len(report.Errors) == 0 {
		_, _ = fmt.Fprintln(w, "\n  No issues found.")
		return w.Flush()
	}
	for _, group := range []struct{ key, title string }{{"merged", "Merged"}, {"stale", "Stale"}, {"invalid", "Invalid"}, {"other", "Other warnings"}} {
		started := false
		for _, e := range report.Worktrees {
			kind := e.Classification
			if kind != "merged" && kind != "stale" && kind != "invalid" {
				kind = "other"
			}
			if kind != group.key {
				continue
			}
			if !started {
				_, _ = fmt.Fprintf(w, "\n  %s\n", group.title)
				started = true
			} else {
				_, _ = fmt.Fprintln(w)
			}
			line(w, "    ", shortPath(e.Worktree.Path))
			if e.Classification == "stale" && !e.LastCommit.IsZero() {
				line(w, "      ", "last commit: "+e.LastCommit.Format("2006-01-02"))
			}
			for _, p := range e.PRs {
				line(w, "      ", "PR: "+p.URL)
			}
			if e.Warning != "" {
				line(w, "      ", e.Warning)
			}
		}
	}
	if len(report.Errors) > 0 {
		_, _ = fmt.Fprintln(w, "\n  Errors")
		for _, problem := range report.Errors {
			line(w, "    ", problem)
		}
	}
	return w.Flush()
}
func eligible(e worktree.Entry) bool {
	if e.Classification == "invalid" {
		return true
	}
	if e.Primary || e.Worktree.Locked || e.DefaultBranch == "" || e.Worktree.Branch == e.DefaultBranch {
		return false
	}
	return e.Classification == "merged" || e.Classification == "stale"
}
func newClean() *cobra.Command {
	var force, yes bool
	cmd := &cobra.Command{Use: "clean", Short: "Clean merged, stale and invalid worktrees", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		in, out := cmd.InOrStdin(), cmd.OutOrStdout()
		if !yes {
			input, ok := in.(*os.File)
			if !ok || !term.IsTerminal(int(input.Fd())) {
				return errors.New("clean requires an interactive terminal or --yes")
			}
			output, ok := out.(*os.File)
			if !ok || !term.IsTerminal(int(output.Fd())) {
				return errors.New("clean requires an interactive output terminal or --yes")
			}
		}
		report, err := checkWorkspaces(time.Now())
		if err != nil {
			return err
		}
		return runClean(in, out, cmd.ErrOrStderr(), report, yes, force, func(e worktree.Entry) error {
			if e.Classification == "invalid" {
				return worktree.RemoveInvalid(e)
			}
			return worktree.Remove(e, force)
		})
	}}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "confirm cleanup without prompting")
	cmd.Flags().BoolVar(&force, "force", false, "discard tracked, untracked and ignored files in removed worktrees")
	return cmd
}

func runClean(in io.Reader, out, errOut io.Writer, report worktree.Report, yes, force bool, remove func(worktree.Entry) error) error {
	selected := worktree.Report{Worktrees: []worktree.Entry{}, Errors: report.Errors}
	for _, e := range report.Worktrees {
		if eligible(e) {
			selected.Worktrees = append(selected.Worktrees, e)
		}
	}
	if err := writeCheckReport(out, errOut, selected); err != nil {
		return err
	}
	_, _ = fmt.Fprintln(out, "\nMerged local branches are deleted; stale and remote branches are retained.")
	_, _ = fmt.Fprintln(out, "Invalid worktrees containing files are retained for manual inspection.")
	_, _ = fmt.Fprintln(out, "Choose only worktrees you own and have confirmed are inactive.")
	if force {
		_, _ = fmt.Fprintln(out, "WARNING: tracked, untracked and ignored files will be discarded.")
	}
	if len(selected.Worktrees) == 0 {
		_, _ = fmt.Fprintln(out, "Nothing selected.")
		if hasProblems(report) {
			return ErrReported
		}
		return nil
	}
	if !yes {
		if _, err := fmt.Fprint(out, "Remove the listed worktrees? [y/N]: "); err != nil {
			return err
		}
		choice, err := bufio.NewReader(in).ReadString('\n')
		if err != nil && (err != io.EOF || len(choice) == 0) {
			return err
		}
		choice = strings.ToLower(strings.TrimSpace(choice))
		if choice != "y" && choice != "yes" {
			_, _ = fmt.Fprintln(out, "Cancelled.")
			return nil
		}
	}
	failed := len(report.Errors) > 0
	for _, e := range selected.Worktrees {
		if err := remove(e); err != nil {
			line(errOut, "  ", "Cleanup "+shortPath(e.Worktree.Path)+": "+err.Error())
			failed = true
		} else {
			suffix := ""
			if e.Classification == "merged" {
				suffix = " (local branch " + e.Worktree.Branch + " deleted)"
			}
			line(out, "  ", "Removed "+shortPath(e.Worktree.Path)+suffix)
		}
	}
	if failed {
		return errors.New("some worktrees could not be checked or removed")
	}
	return nil
}
