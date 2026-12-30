package worktree

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type PR struct {
	Number  int    `json:"number"`
	State   string `json:"state"`
	URL     string `json:"url"`
	HeadSHA string `json:"head_sha"`
}
type Entry struct {
	Repo           string    `json:"repo"`
	Worktree       Worktree  `json:"worktree"`
	Primary        bool      `json:"primary"`
	DefaultBranch  string    `json:"default_branch,omitempty"`
	LastCommit     time.Time `json:"last_commit,omitempty"`
	Classification string    `json:"classification"`
	PRs            []PR      `json:"prs"`
	Warning        string    `json:"warning,omitempty"`
}
type Report struct {
	Worktrees []Entry  `json:"worktrees"`
	Errors    []string `json:"errors"`
}

// Discover finds Git metadata without following symlinks. Linked worktrees are
// deduplicated by their common Git directory, including those outside root.
func Discover(root string) ([]string, []string) {
	repos, _, problems := discover(root)
	return repos, problems
}

func discover(root string) ([]string, []Entry, []string) {
	seen := map[string]bool{}
	var repos, problems []string
	var invalid []Entry
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", path, err))
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		if d.Name() == ".git" {
			return filepath.SkipDir
		}
		// A bare clone has no .git entry; identify its own Git directory.
		if _, headErr := os.Stat(filepath.Join(path, "HEAD")); headErr == nil {
			if objects, objectsErr := os.Stat(filepath.Join(path, "objects")); objectsErr == nil && objects.IsDir() {
				out, gitErr := run(path, "git", "rev-parse", "--is-bare-repository", "--absolute-git-dir")
				lines := strings.Split(strings.TrimSpace(string(out)), "\n")
				if gitErr == nil && len(lines) == 2 && lines[0] == "true" && filepath.Clean(lines[1]) == filepath.Clean(path) {
					if !seen[lines[1]] {
						seen[lines[1]] = true
						repos = append(repos, path)
					}
					return filepath.SkipDir
				}
			}
		}
		_, err = os.Lstat(filepath.Join(path, ".git"))
		if err != nil && !os.IsNotExist(err) {
			problems = append(problems, fmt.Sprintf("%s: %v", path, err))
			return filepath.SkipDir
		}
		if err == nil {
			// Empty .git directories can be ordinary placeholders, not repositories.
			// Continue scanning their siblings and children.
			meta := filepath.Join(path, ".git")
			if info, statErr := os.Stat(meta); statErr == nil && info.IsDir() {
				entries, readErr := os.ReadDir(meta)
				if readErr == nil && len(entries) == 0 {
					return nil
				}
			}
			out, e := run(path, "git", "rev-parse", "--path-format=absolute", "--git-common-dir")
			if e != nil {
				if missingGitDir(meta) {
					invalid = append(invalid, Entry{Worktree: Worktree{Path: path}, Classification: "invalid", Warning: "Git metadata missing; contents unverified", PRs: []PR{}})
				} else {
					problems = append(problems, fmt.Sprintf("%s: invalid Git metadata: %v", path, e))
				}
				return nil
			}
			key := strings.TrimSpace(string(out))
			if !seen[key] {
				seen[key] = true
				repos = append(repos, path)
			}
		}
		return nil
	})
	if err != nil {
		problems = append(problems, err.Error())
	}
	sort.Strings(repos)
	return repos, invalid, problems
}

// missingGitDir recognizes only linked worktrees whose gitdir target is absent.
func missingGitDir(meta string) bool {
	info, err := os.Lstat(meta)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
		return false
	}
	data, err := os.ReadFile(meta) // #nosec G304 -- Read the discovered worktree's Git metadata.
	if err != nil {
		return false
	}
	value, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir: ")
	if !ok || value == "" || strings.ContainsAny(value, "\r\n") {
		return false
	}
	if !filepath.IsAbs(value) {
		value = filepath.Join(filepath.Dir(meta), value)
	}
	_, err = os.Stat(value) // #nosec G703 -- Git metadata intentionally points outside the worktree; only existence is checked.
	return os.IsNotExist(err)
}

// RemoveInvalid only removes a dangling worktree containing no other files.
func RemoveInvalid(e Entry) error {
	if e.Classification != "invalid" || !missingGitDir(filepath.Join(e.Worktree.Path, ".git")) {
		return errors.New("worktree is no longer confirmed invalid")
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(e.Worktree.Path, cwd)
	if err != nil {
		return err
	}
	if rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
		return errors.New("current directory is inside worktree")
	}
	entries, err := os.ReadDir(e.Worktree.Path)
	if err != nil {
		return err
	}
	if len(entries) != 1 || entries[0].Name() != ".git" {
		return errors.New("contains files that cannot be verified; inspect manually")
	}
	if err := os.Remove(filepath.Join(e.Worktree.Path, ".git")); err != nil {
		return err
	}
	if err := os.Remove(e.Worktree.Path); err != nil {
		return fmt.Errorf("metadata removed, directory retained: %w", err)
	}
	return nil
}

func gh(dir, user string, args ...string) ([]byte, error) {
	// Do not change gh's globally active account. Ignore inherited token overrides.
	env := make([]string, 0, len(os.Environ()))
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "GH_TOKEN=") && !strings.HasPrefix(v, "GITHUB_TOKEN=") {
			env = append(env, v)
		}
	}
	tokenCmd := exec.Command("gh", "auth", "token", "--hostname", "github.com", "--user", user) // #nosec G204 -- Account is passed as one argument without a shell.
	tokenCmd.Env = env
	token, err := tokenCmd.Output()
	if err != nil {
		return nil, fmt.Errorf("GitHub credentials unavailable for %s", user)
	}
	c := exec.Command("gh", args...) // #nosec G204 -- Callers provide gh arguments directly, without a shell.
	c.Dir = dir
	c.Env = append(env, "GH_TOKEN="+strings.TrimSpace(string(token)), "GH_PROMPT_DISABLED=1")
	out, err := c.CombinedOutput()
	if err != nil {
		if detail := strings.TrimSpace(string(out)); detail != "" {
			return nil, fmt.Errorf("GitHub query failed for %s: %s", user, detail)
		}
		return nil, fmt.Errorf("GitHub query failed for %s: %w", user, err)
	}
	return out, nil
}

type repoInfo struct {
	NameWithOwner    string `json:"nameWithOwner"`
	DefaultBranchRef struct {
		Name string `json:"name"`
	} `json:"defaultBranchRef"`
	Parent *struct {
		NameWithOwner string `json:"nameWithOwner"`
	} `json:"parent"`
}
type apiPR struct {
	Number   int     `json:"number"`
	State    string  `json:"state"`
	URL      string  `json:"html_url"`
	MergedAt *string `json:"merged_at"`
	Head     struct {
		SHA  string `json:"sha"`
		Ref  string `json:"ref"`
		Repo *struct {
			FullName string `json:"full_name"`
		} `json:"repo"`
	} `json:"head"`
}

// Check reports unknown rather than guessing when a remote, account or PR lookup fails.
func Check(root, user string, now time.Time) Report {
	report := Report{Worktrees: []Entry{}, Errors: []string{}}
	repos, invalid, problems := discover(root)
	report.Worktrees = append(report.Worktrees, invalid...)
	report.Errors = append(report.Errors, problems...)
	for _, repo := range repos {
		list, err := List(repo)
		if err != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("%s: %v", repo, err))
			continue
		}
		// Always address Git through the source, which clean never removes.
		repo = list[0].Path
		rel, relErr := filepath.Rel(root, repo)
		if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue // Only source repositories inside root are in scope.
		}
		for i, w := range list {
			e := Entry{Repo: repo, Worktree: w, Primary: i == 0, Classification: "unknown", PRs: []PR{}}
			if w.Head != "" {
				out, err := run(repo, "git", "show", "-s", "--format=%cI", w.Head)
				if err == nil {
					e.LastCommit, err = time.Parse(time.RFC3339, strings.TrimSpace(string(out)))
				}
				if err != nil {
					e.Warning = err.Error()
				}
			}
			if e.Primary {
				e.Classification = "base"
				report.Worktrees = append(report.Worktrees, e)
				continue
			}
			if w.Bare || w.Detached || w.Prunable || w.Branch == "" {
				e.Warning = "bare, detached or missing worktree; not eligible for cleanup"
				report.Worktrees = append(report.Worktrees, e)
				continue
			}
			if user == "" {
				e.Warning = "GitHub account is not configured"
				report.Worktrees = append(report.Worktrees, e)
				continue
			}
			remote, err := run(repo, "git", "config", "--get", "branch."+w.Branch+".remote")
			if err != nil {
				// An untracked branch is unambiguous only when there is one remote.
				remotes, listErr := run(repo, "git", "remote")
				names := strings.Fields(string(remotes))
				if listErr != nil || len(names) != 1 {
					e.Warning = "branch remote is not configured and cannot be inferred unambiguously"
					report.Worktrees = append(report.Worktrees, e)
					continue
				}
				remote = []byte(names[0])
			}
			u, err := run(repo, "git", "remote", "get-url", strings.TrimSpace(string(remote)))
			if err != nil {
				e.Warning = err.Error()
				report.Worktrees = append(report.Worktrees, e)
				continue
			}
			head, err := githubRepo(string(u))
			if err != nil {
				e.Warning = err.Error()
				report.Worktrees = append(report.Worktrees, e)
				continue
			}
			data, err := gh(repo, user, "repo", "view", head, "--json", "nameWithOwner,defaultBranchRef,parent")
			var info repoInfo
			if err == nil {
				err = json.Unmarshal(data, &info)
			}
			if err != nil {
				e.Warning = err.Error()
				report.Worktrees = append(report.Worktrees, e)
				continue
			}
			e.DefaultBranch = info.DefaultBranchRef.Name
			if e.DefaultBranch == "" {
				e.Warning = "default branch is unknown"
				report.Worktrees = append(report.Worktrees, e)
				continue
			}
			if w.Locked {
				e.Warning = "locked worktree; not eligible for cleanup"
			}
			if w.Branch == e.DefaultBranch {
				e.Warning = "default branch; not eligible for cleanup"
			}
			bases := []string{head}
			if info.Parent != nil && !strings.EqualFold(info.Parent.NameWithOwner, head) {
				bases = append(bases, info.Parent.NameWithOwner)
			}
			owner, _, _ := strings.Cut(head, "/")
			queryFailed := false
			for _, base := range bases {
				out, err := gh(repo, user, "api", "--paginate", "--slurp", "-X", "GET", "repos/"+base+"/pulls", "-f", "state=all", "-f", "per_page=100", "-f", "head="+owner+":"+w.Branch)
				var pages [][]apiPR
				if err == nil {
					err = json.Unmarshal(out, &pages)
				}
				if err != nil {
					e.Warning = err.Error()
					queryFailed = true
					break
				}
				for _, page := range pages {
					for _, p := range page {
						if p.Head.Repo == nil || !strings.EqualFold(p.Head.Repo.FullName, head) || p.Head.Ref != w.Branch {
							continue
						}
						state := strings.ToUpper(p.State)
						if p.MergedAt != nil {
							state = "MERGED"
						}
						e.PRs = append(e.PRs, PR{p.Number, state, p.URL, p.Head.SHA})
					}
				}
			}
			if !queryFailed && !e.LastCommit.IsZero() {
				e.Classification = "active"
				if now.Sub(e.LastCommit) > 28*24*time.Hour {
					e.Classification = "stale"
				}
				for _, p := range e.PRs {
					if p.State == "MERGED" && p.HeadSHA == w.Head {
						e.Classification = "merged"
					}
				}
			}
			report.Worktrees = append(report.Worktrees, e)
		}
	}
	return report
}

// Remove rechecks Git state before removing a worktree. A merged branch is
// deleted only when its PR evidence and current ref match the confirmed tip.
func Remove(e Entry, force bool) error {
	list, err := List(e.Repo)
	if err != nil {
		return err
	}
	var current *Worktree
	for i := range list {
		if list[i].Path == e.Worktree.Path {
			current = &list[i]
			if i == 0 {
				return errors.New("primary worktree")
			}
			break
		}
	}
	if current == nil || current.Branch != e.Worktree.Branch || current.Head != e.Worktree.Head || current.Locked || current.Prunable || current.Detached || current.Bare || current.Branch == "" {
		return errors.New("worktree changed or is protected")
	}
	if e.DefaultBranch == "" || current.Branch == e.DefaultBranch || current.Branch == list[0].Branch {
		return errors.New("default branch is protected or unknown")
	}
	if e.Classification != "stale" && e.Classification != "merged" {
		return errors.New("worktree is not classified as stale or merged")
	}
	if e.Classification == "merged" {
		verified := false
		for _, pr := range e.PRs {
			if pr.State == "MERGED" && pr.HeadSHA != "" && pr.HeadSHA == current.Head {
				verified = true
				break
			}
		}
		if !verified {
			return errors.New("merged PR does not match the worktree tip")
		}
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(current.Path, cwd)
	if err != nil {
		return err
	}
	if rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
		return errors.New("current directory is inside worktree")
	}
	status, err := run(current.Path, "git", "status", "--porcelain=v1", "--untracked-files=all", "--ignored=matching")
	if err != nil {
		return err
	}
	if len(status) != 0 && !force {
		return errors.New("worktree has changes, untracked or ignored files; use --force to discard them")
	}
	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	args = append(args, "--", current.Path)
	if _, err = run(e.Repo, "git", args...); err != nil {
		return err
	}
	if e.Classification != "merged" {
		return nil
	}

	// Refuse to delete a branch that has since been checked out elsewhere.
	remaining, err := List(e.Repo)
	if err != nil {
		return fmt.Errorf("worktree removed; branch %s retained: %w", current.Branch, err)
	}
	for _, other := range remaining {
		if other.Branch == current.Branch {
			return fmt.Errorf("worktree removed; branch %s retained: checked out in %s", current.Branch, other.Path)
		}
	}
	// Compare-and-delete prevents losing commits if the branch moved meanwhile,
	// and works for squash merges where git branch -d rejects the merged PR.
	ref := "refs/heads/" + current.Branch
	if _, err := run(e.Repo, "git", "update-ref", "--no-deref", "-d", ref, current.Head); err != nil {
		return fmt.Errorf("worktree removed; branch %s retained: %w", current.Branch, err)
	}
	// Remove branch-specific configuration, as git branch -d normally does.
	keys, err := run(e.Repo, "git", "config", "--local", "--name-only", "--list")
	if err != nil {
		return fmt.Errorf("worktree and branch %s removed; could not inspect branch configuration: %w", current.Branch, err)
	}
	for _, key := range strings.Split(string(keys), "\n") {
		if strings.HasPrefix(key, "branch."+current.Branch+".") {
			if _, err := run(e.Repo, "git", "config", "--local", "--remove-section", "branch."+current.Branch); err != nil {
				return fmt.Errorf("worktree and branch %s removed, but branch configuration remains: %w", current.Branch, err)
			}
			break
		}
	}
	return nil
}
