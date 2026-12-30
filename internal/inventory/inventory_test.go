package inventory_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/smedijan/moongate/internal/inventory"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) (string, string, string) {
	t.Helper()
	base := t.TempDir()
	dir := filepath.Join(base, "inventory")
	root := filepath.Join(base, "workspace")
	org := filepath.Join(root, "github.com", "org")
	if err := os.MkdirAll(org, 0755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "tools.yaml"), "area: Tools\norganizations:\n  - path: github.com/org\n    description: Shared tools\n    repositories:\n      - name: tool\n        description: A tool\n")
	return dir, root, org
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "core.hooksPath=/dev/null", "-C", dir}, args...)...)
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "GIT_") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func TestLoadAndBidirectionalCheck(t *testing.T) {
	dir, root, org := fixture(t)
	git(t, org, "init", "-b", "main")
	tool := filepath.Join(org, "tool")
	git(t, org, "init", "-b", "main", tool)
	git(t, tool, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "initial")
	git(t, tool, "worktree", "add", "-b", "task", filepath.Join(org, "tool.task"))
	git(t, tool, "init", filepath.Join(tool, ".gc", "runtime", "nested"))
	git(t, tool, "init", filepath.Join(tool, "visible-runtime", "nested"))
	git(t, org, "init", "--bare", filepath.Join(org, "unlisted.git"))
	git(t, org, "init", filepath.Join(org, "unlisted"))
	git(t, org, "init", filepath.Join(org, ".hidden", "ignored"))
	write(t, filepath.Join(org, "dangling", ".git"), "gitdir: /does-not-exist\n")
	if err := os.Symlink(tool, filepath.Join(org, "alias")); err != nil {
		t.Fatal(err)
	}
	m, err := inventory.Load(dir, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Repositories) != 1 || m.Repositories[tool].Description != "A tool" {
		t.Fatalf("%+v", m)
	}
	r := inventory.Check(m)
	want := []string{filepath.Join(org, "unlisted"), filepath.Join(org, "unlisted.git")}
	if !r.Failed() || !reflect.DeepEqual(r.Unlisted, want) || len(r.Missing) != 0 || len(r.Errors) != 0 {
		t.Fatalf("%+v", r)
	}
	m.Repositories[want[0]] = inventory.Repository{Name: "unlisted"}
	m.Repositories[want[1]] = inventory.Repository{Name: "unlisted.git"}
	if r := inventory.Check(m); r.Failed() {
		t.Fatalf("%+v", r)
	}
	m.Repositories[filepath.Join(org, "absent")] = inventory.Repository{Name: "absent"}
	r = inventory.Check(m)
	if !reflect.DeepEqual(r.Missing, []string{filepath.Join(org, "absent")}) {
		t.Fatalf("%+v", r)
	}
}

func TestLoadRejectsInvalidInventory(t *testing.T) {
	for _, tt := range []struct{ name, old, replacement, want string }{
		{"unknown field", "area: Tools", "area: Tools\ntypo: value", "field typo"},
		{"empty area", "area: Tools", "area: ''", "area and organizations"},
		{"no organizations", "organizations:", "unused:", "field unused"},
		{"outside roots", "github.com/org", "../outside", "escapes its parent"},
		{"absolute organization", "github.com/org", "/absolute/org", "must be workspace-relative"},
		{"home organization", "github.com/org", "~/github.com/org", "must be workspace-relative"},
		{"empty organization", "github.com/org", "''", "must be workspace-relative"},
		{"missing organization description", "description: Shared tools", "description: ''", "organization description"},
		{"missing repo description", "description: A tool", "description: ''", "name and description"},
		{"repo escape", "name: tool", "name: tool\n        path: ../escape", "escapes its parent"},
		{"absolute repo", "name: tool", "name: tool\n        path: /tmp/tool", "must be workspace-relative"},
		{"invalid name", "name: tool", "name: ../tool", "name and description"},
		{"duplicate", "description: A tool", "description: A tool\n      - name: tool\n        description: Another", "duplicate repository"},
		{"multiple documents", "area: Tools", "---\narea: Tools", "expected one YAML document"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir, root, _ := fixture(t)
			path := filepath.Join(dir, "tools.yaml")
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			text := strings.Replace(string(data), tt.old, tt.replacement, 1)
			if tt.name == "multiple documents" {
				text += "---\narea: Extra\n"
			}
			write(t, path, text)
			_, err = inventory.Load(dir, root)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error: %v, want %q", err, tt.want)
			}
		})
	}
}

func TestInventoryLocationsAndRelocation(t *testing.T) {
	dir, root, org := fixture(t)
	file := filepath.Join(dir, "tools.yaml")
	m, err := inventory.Load(file, root)
	if err != nil || len(m.Repositories) != 1 {
		t.Fatalf("%+v %v", m, err)
	}
	otherRoot := t.TempDir()
	m, err = inventory.Load(file, otherRoot)
	if err != nil || m.Repositories[filepath.Join(otherRoot, "github.com", "org", "tool")].Name != "tool" {
		t.Fatalf("%+v %v", m, err)
	}
	for _, location := range []string{filepath.Join(org, "missing.yaml"), t.TempDir()} {
		if _, err := inventory.Load(location, root); err == nil {
			t.Fatal("accepted missing or empty inventory")
		}
	}
	if _, err := inventory.Load(file, "relative"); err == nil {
		t.Fatal("accepted relative root")
	}
	if err := os.Rename(file, filepath.Join(dir, "tools.yml")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "notes.md"), "Not an area")
	if _, err := inventory.Load(dir, root); err != nil {
		t.Fatal(err)
	}
}

func TestDuplicateAreasAndConflictingOrganizations(t *testing.T) {
	dir, root, _ := fixture(t)
	data, err := os.ReadFile(filepath.Join(dir, "tools.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(dir, "second.yaml")
	write(t, second, string(data))
	if _, err := inventory.Load(dir, root); err == nil || !strings.Contains(err.Error(), "duplicate area") {
		t.Fatalf("%v", err)
	}
	text := strings.Replace(string(data), "area: Tools", "area: Other", 1)
	text = strings.Replace(text, "Shared tools", "Conflicting description", 1)
	write(t, second, text)
	if _, err := inventory.Load(dir, root); err == nil || !strings.Contains(err.Error(), "conflicting organization") {
		t.Fatalf("%v", err)
	}
}

func TestMissingAndMalformedRepositories(t *testing.T) {
	dir, root, org := fixture(t)
	write(t, filepath.Join(org, "tool", ".git", "HEAD"), "not git\n")
	caller := filepath.Join(root, "caller")
	git(t, root, "init", caller)
	t.Setenv("GIT_DIR", filepath.Join(caller, ".git"))
	t.Setenv("GIT_COMMON_DIR", filepath.Join(caller, ".git"))
	t.Setenv("GIT_WORK_TREE", caller)
	m, err := inventory.Load(dir, root)
	if err != nil {
		t.Fatal(err)
	}
	r := inventory.Check(m)
	if len(r.Errors) != 1 || len(r.Missing) != 1 || len(r.Unlisted) != 1 {
		t.Fatalf("%+v", r)
	}
	m.Roots = []string{filepath.Join(root, "missing-root")}
	if r := inventory.Check(m); len(r.Errors) != 1 {
		t.Fatalf("%+v", r)
	}
}

func TestRepositoryAtOrganizationPath(t *testing.T) {
	dir, root, org := fixture(t)
	data, err := os.ReadFile(filepath.Join(dir, "tools.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "tools.yaml"), strings.Replace(string(data), "name: tool", "name: tool\n        path: .", 1))
	git(t, org, "init", "-b", "main")
	m, err := inventory.Load(dir, root)
	if err != nil {
		t.Fatal(err)
	}
	if r := inventory.Check(m); r.Failed() {
		t.Fatalf("%+v", r)
	}
}
