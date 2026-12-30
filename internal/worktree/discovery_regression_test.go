package worktree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDiscoverEmptyGitDirectoryAndNestedRepository(t *testing.T) {
	root := t.TempDir()
	container := filepath.Join(root, "work", "organization")
	repo := filepath.Join(container, "repo")
	if err := os.MkdirAll(filepath.Join(container, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(repo, 0755); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "init", "-b", "main")
	git(t, repo, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "test")
	report := Check(root, "test-account", time.Now())
	if len(report.Errors) > 0 {
		t.Fatalf("unexpected discovery errors: %v", report.Errors)
	}
	if len(report.Worktrees) != 1 {
		t.Fatalf("nested repository not discovered: %+v", report)
	}
	e := report.Worktrees[0]
	if !e.Primary || e.Classification != "base" || e.Warning != "" {
		t.Fatalf("primary worktree should be base without warning: %+v", e)
	}
}

func TestDiscoverBrokenGitMetadataIsReported(t *testing.T) {
	root := t.TempDir()
	metadata := filepath.Join(root, ".git")
	if err := os.Mkdir(metadata, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(metadata, "HEAD"), []byte("invalid"), 0644); err != nil {
		t.Fatal(err)
	}
	_, problems := Discover(root)
	if len(problems) != 1 || !strings.Contains(problems[0], root) {
		t.Fatalf("expected actionable error: %v", problems)
	}
}
