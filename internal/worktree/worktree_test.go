package worktree

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseList(t *testing.T) {
	got, err := parseList("worktree /a space\x00HEAD abc\x00branch refs/heads/main\x00\x00worktree /b\x00locked busy\x00detached\x00\x00")
	if err != nil || len(got) != 2 || got[0].Branch != "main" || !got[1].Locked || got[1].LockReason != "busy" || !got[1].Detached {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := parseList("worktree /unfinished\x00"); err == nil {
		t.Fatal("accepted unterminated record")
	}
}

func TestGithubRepo(t *testing.T) {
	for _, s := range []string{"git@github.com:owner/repo.git", "org-123@github.com:owner/repo.git", "https://github.com/owner/repo.git", "ssh://git@github.com/owner/repo"} {
		got, err := githubRepo(s)
		if err != nil || got != "owner/repo" {
			t.Fatalf("%s: %s %v", s, got, err)
		}
	}
	for _, s := range []string{"/local/repo", "https://evil.com/owner/repo", "git@github.com:owner/repo/extra", "https://github.com/owner"} {
		if _, err := githubRepo(s); err == nil {
			t.Fatalf("accepted %s", s)
		}
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command("git", args...)
	c.Dir = dir
	c.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %s: %v", args, out, err)
	}
}
func TestCleanup(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	target := filepath.Join(root, "task")
	bin := filepath.Join(root, "bin")
	for _, d := range []string{repo, bin} {
		if err := os.Mkdir(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	git(t, repo, "init", "-b", "main")
	git(t, repo, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "initial")
	git(t, repo, "remote", "add", "origin", "git@github.com:owner/repo.git")
	git(t, repo, "worktree", "add", "-b", "feature", target)
	git(t, repo, "config", "branch.feature.remote", "origin")
	gh := filepath.Join(bin, "gh")
	response := `{"state":"MERGED","headRefName":"feature","headRepository":{"name":"repo"},"headRepositoryOwner":{"login":"owner"}}`
	writeGH := func(s string) {
		t.Helper()
		if err := os.WriteFile(gh, []byte("#!/bin/sh\nprintf '%s' '"+s+"'\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	writeGH(response)
	call := func(confirm bool) error { return Cleanup(repo, target, "base/project", "123", confirm) }
	if err := call(false); err == nil {
		t.Fatal("accepted without confirmation")
	}
	if err := Cleanup(repo, repo, "base/project", "123", true); err == nil {
		t.Fatal("accepted primary")
	}
	writeGH(strings.Replace(response, "MERGED", "OPEN", 1))
	if err := call(true); err == nil {
		t.Fatal("accepted open PR")
	}
	writeGH(response)
	writeGH(strings.Replace(response, `"name":"repo"`, `"name":"other"`, 1))
	if err := call(true); err == nil {
		t.Fatal("accepted different head repository")
	}
	writeGH(response)
	if err := os.WriteFile(filepath.Join(target, "untracked"), []byte("work"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := call(true); err == nil {
		t.Fatal("accepted untracked file")
	}
	if err := os.Remove(filepath.Join(target, "untracked")); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "config", "core.excludesfile", filepath.Join(root, "exclude"))
	if err := os.WriteFile(filepath.Join(root, "exclude"), []byte("ignored\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "ignored"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	if err := call(true); err == nil {
		t.Fatal("accepted ignored file")
	}
	if err := os.Remove(filepath.Join(target, "ignored")); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "worktree", "lock", target)
	if err := call(true); err == nil {
		t.Fatal("accepted locked worktree")
	}
	git(t, repo, "worktree", "unlock", target)
	if err := call(true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("worktree still exists: %v", err)
	}
	git(t, repo, "show-ref", "--verify", "refs/heads/feature")
}
