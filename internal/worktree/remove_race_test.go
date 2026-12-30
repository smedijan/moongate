package worktree

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoveRetainsBranchMovedAfterWorktreeRemoval(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	target := filepath.Join(root, "task")
	bin := filepath.Join(root, "bin")
	for _, p := range []string{repo, bin} {
		if err := os.MkdirAll(p, 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	git(t, repo, "init", "-b", "main")
	git(t, repo, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "initial")
	git(t, repo, "worktree", "add", "-b", "feature", target)
	list, err := List(repo)
	if err != nil {
		t.Fatal(err)
	}
	head := list[1].Head
	git(t, repo, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "new tip")
	moved, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nif [ \"$1\" = update-ref ] && [ \"$2\" = --no-deref ]; then \"$REAL_GIT\" update-ref refs/heads/feature \"$MOVED_SHA\"; fi\nexec \"$REAL_GIT\" \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("REAL_GIT", realGit)
	t.Setenv("MOVED_SHA", strings.TrimSpace(string(moved)))
	e := Entry{Repo: repo, Worktree: list[1], Classification: "merged", DefaultBranch: "main", PRs: []PR{{State: "MERGED", HeadSHA: head}}}
	err = Remove(e, false)
	if err == nil || !strings.Contains(err.Error(), "worktree removed; branch feature retained") {
		t.Fatalf("error: %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("worktree still exists: %v", err)
	}
	out, err := exec.Command(realGit, "-C", repo, "rev-parse", "refs/heads/feature").Output()
	if err != nil || strings.TrimSpace(string(out)) != strings.TrimSpace(string(moved)) {
		t.Fatalf("branch changed: %s %v", out, err)
	}
}
