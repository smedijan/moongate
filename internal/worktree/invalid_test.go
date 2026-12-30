package worktree

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestInvalidWorktreeDiscoveryAndSafeRemoval(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "work", "orphan")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	meta := filepath.Join(dir, ".git")
	if err := os.WriteFile(meta, []byte("gitdir: /nonexistent/moongate-test-gitdir\n"), 0644); err != nil {
		t.Fatal(err)
	}
	r := Check(root, "test-account", time.Now())
	if len(r.Errors) != 0 || len(r.Worktrees) != 1 || r.Worktrees[0].Classification != "invalid" {
		t.Fatalf("%+v", r)
	}
	e := r.Worktrees[0]
	file := filepath.Join(dir, "unsaved")
	if err := os.WriteFile(file, []byte("important"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := RemoveInvalid(e); err == nil {
		t.Fatal("removed files with unknown status")
	}
	if _, err := os.Stat(meta); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := RemoveInvalid(e); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("directory remains: %v", err)
	}
}
func TestInvalidWorktreeRevalidation(t *testing.T) {
	dir := t.TempDir()
	e := Entry{Worktree: Worktree{Path: dir}, Classification: "invalid"}
	if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("not a linked worktree"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := RemoveInvalid(e); err == nil {
		t.Fatal("removed unrecognized git file")
	}
}
