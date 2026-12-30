package command

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/smedijan/moongate/internal/worktree"
)

func TestCheckConfiguredWorkspaces(t *testing.T) {
	dir := t.TempDir()
	for _, workspace := range []string{"work", "personal"} {
		meta := filepath.Join(dir, workspace, "broken", ".git")
		if err := os.MkdirAll(meta, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(meta, "HEAD"), []byte("invalid"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "local.yaml")
	data := "version: 1\nworkspaces:\n  - name: work\n    root: work\n    inventory: ~/shared\n    github_account: work-user\n  - name: personal\n    root: personal\n    inventory: ~/private\n    github_account: personal-user\n"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MOONGATE_CONFIG", path)
	report, err := checkWorkspaces(time.Now())
	if err != nil || len(report.Errors) != 2 {
		t.Fatalf("report=%+v err=%v", report, err)
	}
}

func TestCheckIssuesAndHumanOutput(t *testing.T) {
	entries := []worktree.Entry{
		{Classification: "base", Primary: true, Worktree: worktree.Worktree{Path: "/base"}},
		{Classification: "active", Worktree: worktree.Worktree{Path: "/active"}},
		{Classification: "merged", Worktree: worktree.Worktree{Path: "/merged", Branch: "feature"}, LastCommit: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), PRs: []worktree.PR{{Number: 42, State: "MERGED", URL: "https://example.test/42"}}},
		{Classification: "stale", Worktree: worktree.Worktree{Path: "/stale", Branch: "old"}},
		{Classification: "unknown", Worktree: worktree.Worktree{Path: "/unknown", Branch: "unresolved"}, Warning: "GitHub unavailable"},
	}
	report := checkIssues(worktree.Report{Worktrees: entries, Errors: []string{"/broken: bad metadata"}})
	if len(report.Worktrees) != 3 {
		t.Fatalf("filtered entries: %+v", report.Worktrees)
	}
	var out, errOut bytes.Buffer
	if err := writeCheckReport(&out, &errOut, report); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, s := range []string{"Worktrees\n\n  Merged", "/merged", "PR: https://example.test/42", "\n\n  Stale", "/stale", "GitHub unavailable", "\n\n  Errors", "/broken: bad metadata"} {
		if !strings.Contains(text, s) {
			t.Errorf("missing %q: %s", s, text)
		}
	}
	for _, s := range []string{"/base", "/active", "\"worktrees\"", "branch:", "PR #", "(MERGED)"} {
		if strings.Contains(text, s) {
			t.Errorf("unexpected %q: %s", s, text)
		}
	}
	if errOut.Len() != 0 {
		t.Fatalf("stderr: %s", errOut.String())
	}
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "/base") || strings.Contains(string(raw), "/active") {
		t.Fatalf("JSON contains healthy worktrees: %s", raw)
	}
}
func TestReportWidthAndSelection(t *testing.T) {
	t.Setenv("HOME", "/home/example")
	long := strings.Repeat("long", 80)
	r := checkIssues(worktree.Report{Worktrees: []worktree.Entry{{Classification: "invalid", Worktree: worktree.Worktree{Path: "/home/example/git/work/" + long}}}})
	var out, errOut bytes.Buffer
	if err := writeCheckReport(&out, &errOut, r); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "~/git/work/") || !strings.Contains(out.String(), "\n\n  Invalid\n") {
		t.Fatal(out.String())
	}
	for _, line := range strings.Split(out.String(), "\n") {
		if len([]rune(line)) > 140 {
			t.Fatalf("line too wide: %d", len([]rune(line)))
		}
	}
	if !eligible(r.Worktrees[0]) {
		t.Fatal("invalid selection")
	}
}

func TestCheckNoIssues(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := writeCheckReport(&out, &errOut, checkIssues(worktree.Report{Worktrees: []worktree.Entry{{Classification: "base"}, {Classification: "active"}}, Errors: []string{}})); err != nil {
		t.Fatal(err)
	}
	if out.String() != "Worktrees\n\n  No issues found.\n" || errOut.Len() != 0 {
		t.Fatalf("%q %q", out.String(), errOut.String())
	}
}
