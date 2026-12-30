package inventory

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// Report lists discrepancies in both directions. Errors mean the scan was incomplete.
type Report struct {
	Missing  []string `json:"missing"`
	Unlisted []string `json:"unlisted"`
	Errors   []string `json:"errors"`
}

// Failed reports whether inventory or discovery needs attention.
func (r Report) Failed() bool { return len(r.Missing)+len(r.Unlisted)+len(r.Errors) > 0 }

// Check scans primary clones without entering linked worktrees, repository
// contents (including runtime clones), hidden directories, or symlinked trees.
// Described organization containers are traversed even if they have Git metadata.
func Check(m Map) Report {
	r := Report{Missing: []string{}, Unlisted: []string{}, Errors: []string{}}
	found := map[string]bool{}
	for _, root := range m.Roots {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				r.Errors = append(r.Errors, fmt.Sprintf("%s: %v", path, walkErr))
				return nil
			}
			if !d.IsDir() {
				return nil
			}
			if path != root && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			if _, container := m.Organizations[path]; container {
				if _, repo := m.Repositories[path]; !repo {
					return nil
				}
			}
			meta, err := os.Lstat(filepath.Join(path, ".git"))
			if err != nil && !os.IsNotExist(err) {
				r.Errors = append(r.Errors, fmt.Sprintf("%s: %v", path, err))
				return filepath.SkipDir
			}
			bare := false
			if os.IsNotExist(err) {
				_, headErr := os.Stat(filepath.Join(path, "HEAD"))
				objects, objectsErr := os.Stat(filepath.Join(path, "objects"))
				bare = headErr == nil && objectsErr == nil && objects.IsDir()
				if !bare {
					return nil
				}
			}
			// A .git file denotes a linked worktree or a submodule, not a primary clone.
			if !bare && !meta.IsDir() {
				return filepath.SkipDir
			}
			cmd := exec.Command("git", "-C", path, "rev-parse", "--absolute-git-dir") // #nosec G204 -- The path is a separate argument, not shell code.
			// Git hooks export repository-local overrides. Each discovered clone
			// must be checked through its own metadata, not the caller's repository.
			for _, value := range os.Environ() {
				key, _, _ := strings.Cut(value, "=")
				switch key {
				case "GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE", "GIT_PREFIX", "GIT_SHALLOW_FILE", "GIT_IMPLICIT_WORK_TREE":
					continue
				}
				cmd.Env = append(cmd.Env, value)
			}
			out, gitErr := cmd.CombinedOutput()
			if gitErr != nil {
				r.Errors = append(r.Errors, fmt.Sprintf("%s: invalid Git repository: %s", path, strings.TrimSpace(string(out))))
				return filepath.SkipDir
			}
			found[path] = true
			if _, listed := m.Repositories[path]; !listed {
				r.Unlisted = append(r.Unlisted, path)
			}
			return filepath.SkipDir
		})
		if err != nil {
			r.Errors = append(r.Errors, err.Error())
		}
	}
	for path := range m.Repositories {
		if !found[path] {
			r.Missing = append(r.Missing, path)
		}
	}
	sort.Strings(r.Missing)
	sort.Strings(r.Unlisted)
	sort.Strings(r.Errors)
	return r
}
