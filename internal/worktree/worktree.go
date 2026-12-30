// Package worktree provides conservative Git worktree discovery and cleanup.
package worktree

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type Worktree struct {
	Path        string `json:"path"`
	Head        string `json:"head,omitempty"`
	Branch      string `json:"branch,omitempty"`
	Bare        bool   `json:"bare,omitempty"`
	Detached    bool   `json:"detached,omitempty"`
	Locked      bool   `json:"locked,omitempty"`
	LockReason  string `json:"lock_reason,omitempty"`
	Prunable    bool   `json:"prunable,omitempty"`
	PruneReason string `json:"prune_reason,omitempty"`
}

func run(dir, name string, args ...string) ([]byte, error) {
	c := exec.Command(name, args...) // #nosec G204 -- Callers select git or gh; arguments are not executed by a shell.
	c.Dir = dir
	out, err := c.CombinedOutput()
	if err != nil {
		if detail := strings.TrimSpace(string(out)); detail != "" {
			return nil, fmt.Errorf("%s: %s", name, detail)
		}
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return out, nil
}

// List returns all worktrees, including the primary worktree, in Git's order.
func List(repo string) ([]Worktree, error) {
	out, err := run(repo, "git", "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	return parseList(string(out))
}

func parseList(s string) ([]Worktree, error) {
	if !strings.HasSuffix(s, "\x00\x00") {
		return nil, errors.New("unterminated worktree list")
	}
	var result []Worktree
	var w Worktree
	for _, field := range strings.Split(s, "\x00") {
		if field == "" {
			if w.Path != "" {
				result = append(result, w)
				w = Worktree{}
			}
			continue
		}
		key, val, _ := strings.Cut(field, " ")
		switch key {
		case "worktree":
			if w.Path != "" {
				return nil, errors.New("malformed worktree list")
			}
			w.Path = val
		case "HEAD":
			w.Head = val
		case "branch":
			w.Branch = strings.TrimPrefix(val, "refs/heads/")
		case "bare":
			w.Bare = true
		case "detached":
			w.Detached = true
		case "locked":
			w.Locked = true
			w.LockReason = val
		case "prunable":
			w.Prunable = true
			w.PruneReason = val
		}
	}
	if w.Path != "" {
		return nil, errors.New("unterminated worktree list")
	}
	if len(result) == 0 {
		return nil, errors.New("empty worktree list")
	}
	return result, nil
}

type pullRequest struct {
	State          string `json:"state"`
	HeadRefName    string `json:"headRefName"`
	HeadRepository struct {
		Name string `json:"name"`
	} `json:"headRepository"`
	HeadRepositoryOwner struct {
		Login string `json:"login"`
	} `json:"headRepositoryOwner"`
}

// githubRepo recognizes only GitHub.com URLs; ambiguous remotes fail closed.
func githubRepo(remote string) (string, error) {
	remote = strings.TrimSpace(remote)
	var host, path string
	if user, remainder, ok := strings.Cut(remote, "@"); ok && user != "" && !strings.ContainsAny(user, ":/") && !strings.Contains(remote, "://") {
		host, path, _ = strings.Cut(remainder, ":")
	} else {
		u, err := url.Parse(remote)
		if err != nil {
			return "", err
		}
		if u.Scheme != "https" && u.Scheme != "ssh" {
			return "", errors.New("unsupported remote URL")
		}
		host, path = u.Hostname(), strings.TrimPrefix(u.Path, "/")
	}
	path = strings.TrimSuffix(path, ".git")
	parts := strings.Split(path, "/")
	if !strings.EqualFold(host, "github.com") || len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", errors.New("remote must identify a GitHub.com owner/repository")
	}
	return path, nil
}

// Cleanup removes one explicitly selected worktree after checking a merged PR.
// Authorization asserts that the caller has confirmed ownership and inactivity;
// neither Git nor this package can establish whether an agent is still using it.
func Cleanup(repo, path, prRepo, pr string, authorized bool) error {
	if !authorized {
		return errors.New("explicit ownership and inactivity confirmation is required")
	}
	if path == "" || prRepo == "" || pr == "" {
		return errors.New("path, PR repository, and PR number are required")
	}
	list, err := List(repo)
	if err != nil {
		return err
	}
	target, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	target = filepath.Clean(target)
	var w *Worktree
	for i := range list {
		if filepath.Clean(list[i].Path) == target {
			w = &list[i]
			break
		}
	}
	if w == nil {
		return errors.New("path is not an exact listed worktree")
	}
	if w.Path == list[0].Path || w.Bare || w.Detached || w.Locked || w.Prunable || w.Branch == "" {
		return errors.New("primary, bare, detached, locked, or prunable worktrees cannot be removed")
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(w.Path, cwd)
	if err != nil {
		return err
	}
	if rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
		return errors.New("run cleanup from outside the target worktree")
	}
	status, err := run(w.Path, "git", "status", "--porcelain=v1", "--untracked-files=all", "--ignored=matching")
	if err != nil {
		return err
	}
	if len(status) != 0 {
		return errors.New("worktree contains tracked changes, untracked, or ignored files")
	}
	remote, err := run(repo, "git", "config", "--get", "branch."+w.Branch+".remote")
	if err != nil {
		return fmt.Errorf("branch has no configured remote: %w", err)
	}
	remoteURL, err := run(repo, "git", "remote", "get-url", strings.TrimSpace(string(remote)))
	if err != nil {
		return err
	}
	headRepo, err := githubRepo(string(remoteURL))
	if err != nil {
		return err
	}
	out, err := run(repo, "gh", "pr", "view", pr, "--repo", prRepo, "--json", "state,headRefName,headRepository,headRepositoryOwner")
	if err != nil {
		return err
	}
	var p pullRequest
	if err := json.Unmarshal(out, &p); err != nil {
		return fmt.Errorf("invalid PR response: %w", err)
	}
	if p.State != "MERGED" || p.HeadRefName != w.Branch || !strings.EqualFold(p.HeadRepositoryOwner.Login+"/"+p.HeadRepository.Name, headRepo) {
		return errors.New("PR is not merged or its head repository/branch does not match the worktree")
	}
	_, err = run(repo, "git", "worktree", "remove", w.Path)
	return err
}
