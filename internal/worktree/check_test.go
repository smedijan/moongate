package worktree

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDiscoverCheckAndRemove(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "work", "repo")
	target := filepath.Join(root, "outside")
	bin := filepath.Join(root, "bin")
	for _, p := range []string{repo, bin} {
		if err := os.MkdirAll(p, 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GH_TOKEN", "wrong-inherited-token")
	git(t, repo, "init", "-b", "main")
	git(t, repo, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "initial")
	git(t, repo, "remote", "add", "origin", "git@github.com:owner/repo.git")
	git(t, repo, "worktree", "add", "-b", "feature", target)
	// The feature tip is not an ancestor of main, as with a squash merge.
	git(t, target, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "feature")
	git(t, repo, "config", "branch.feature.remote", "origin")
	shaBytes, err := exec.Command("git", "-C", target, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.TrimSpace(string(shaBytes))
	script := `#!/bin/sh
case "$1" in
 auth) [ "$6" = test-account ] || exit 3; printf token;;
 repo) [ "$GH_TOKEN" = token ] || exit 4; printf '%s' '{"nameWithOwner":"owner/repo","defaultBranchRef":{"name":"main"},"parent":null}';;
 api) printf '%s' '[[{"number":12,"state":"closed","html_url":"https://github.com/owner/repo/pull/12","merged_at":"2024-01-01T00:00:00Z","head":{"sha":"` + sha + `","ref":"feature","repo":{"full_name":"owner/repo"}}}]]';;
 *) exit 1;; esac
`
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	repos, errs := Discover(root)
	if len(errs) != 0 || len(repos) != 1 {
		t.Fatalf("repos %v errors %v", repos, errs)
	}
	r := Check(root, "test-account", time.Now())
	if len(r.Errors) != 0 || len(r.Worktrees) != 2 {
		t.Fatalf("%+v", r)
	}
	e := r.Worktrees[1]
	if e.Classification != "merged" || len(e.PRs) != 1 {
		t.Fatalf("%+v", e)
	}
	// A merged PR for a different head must not authorize deletion as merged.
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(strings.Replace(script, sha, "different-head", 1)), 0755); err != nil {
		t.Fatal(err)
	}
	if got := Check(root, "test-account", e.LastCommit.Add(28*24*time.Hour)).Worktrees[1].Classification; got != "active" {
		t.Fatalf("boundary: %s", got)
	}
	if got := Check(root, "test-account", e.LastCommit.Add(28*24*time.Hour+time.Second)).Worktrees[1].Classification; got != "stale" {
		t.Fatalf("stale: %s", got)
	}
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\nexit 1\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if got := Check(root, "test-account", time.Now()).Worktrees[1].Classification; got != "unknown" {
		t.Fatalf("failed lookup: %s", got)
	}
	if err := Remove(r.Worktrees[0], false); err == nil {
		t.Fatal("removed primary")
	}
	if err := os.WriteFile(filepath.Join(target, "untracked"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := Remove(e, false); err == nil {
		t.Fatal("removed dirty worktree")
	}
	if err := os.Remove(filepath.Join(target, "untracked")); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "worktree", "lock", target)
	if err := Remove(e, false); err == nil {
		t.Fatal("removed locked worktree")
	}
	git(t, repo, "worktree", "unlock", target)
	bad := e
	bad.PRs = []PR{{State: "MERGED", HeadSHA: "different"}}
	if err := Remove(bad, false); err == nil {
		t.Fatal("removed without matching PR tip")
	}
	if err := os.WriteFile(filepath.Join(target, "untracked"), []byte("discard"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := Remove(e, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("worktree still exists: %v", err)
	}
	if err := exec.Command("git", "-C", repo, "show-ref", "--verify", "--quiet", "refs/heads/feature").Run(); err == nil {
		t.Fatal("merged local branch still exists")
	}
	if err := exec.Command("git", "-C", repo, "config", "--local", "--get", "branch.feature.remote").Run(); err == nil {
		t.Fatal("branch configuration still exists")
	}
	git(t, repo, "remote", "get-url", "origin")
	git(t, repo, "worktree", "add", "-b", "stale", target)
	list, err := List(repo)
	if err != nil {
		t.Fatal(err)
	}
	stale := Entry{Repo: repo, Worktree: list[1], Classification: "stale", DefaultBranch: "main"}
	if err := os.WriteFile(filepath.Join(target, "untracked"), []byte("discard"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := Remove(stale, true); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "show-ref", "--verify", "refs/heads/stale")
	git(t, repo, "worktree", "add", target, "stale")
	list, err = List(repo)
	if err != nil {
		t.Fatal(err)
	}
	merged := Entry{Repo: repo, Worktree: list[1], Classification: "merged", DefaultBranch: "main", PRs: []PR{{State: "MERGED", HeadSHA: list[1].Head}}}
	if err := Remove(merged, false); err != nil {
		t.Fatalf("remove branch without config: %v", err)
	}
}
