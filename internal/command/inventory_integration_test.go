package command

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/smedijan/moongate/internal/config"
	"github.com/smedijan/moongate/internal/inventory"
	"github.com/smedijan/moongate/internal/worktree"
	"go.yaml.in/yaml/v3"
)

func configureWorkspaces(t *testing.T, workspaces ...config.Workspace) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), ".config")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, workspace := range workspaces {
		if err := os.MkdirAll(workspace.Root, 0755); err != nil {
			t.Fatal(err)
		}
	}
	data, err := yaml.Marshal(config.Config{Version: 1, Workspaces: workspaces})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "local.yaml")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MOONGATE_CONFIG", path)
}

func inventoryWorkspace(t *testing.T, name string, singleFile bool) config.Workspace {
	t.Helper()
	base := t.TempDir()
	location := filepath.Join(base, "inventory")
	if err := os.Mkdir(location, 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(location, "tools.yaml")
	data := "area: Tools\norganizations:\n  - path: github.com/org\n    description: Tools\n    repositories:\n      - name: tool\n        description: A tool\n"
	if err := os.WriteFile(file, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
	if singleFile {
		location = file
	}
	return config.Workspace{Name: name, Root: filepath.Join(base, "clones"), Inventory: location, GitHubAccount: name + "-account"}
}

func TestInventoryCheckExecutesLoadedMap(t *testing.T) {
	workspace := inventoryWorkspace(t, "work", false)
	configureWorkspaces(t, workspace)
	r := checkInventory(checkOptions{})
	report, ok := r.Report.(inventory.Report)
	tool := filepath.Join(workspace.Root, "github.com", "org", "tool")
	if r.Status != "failed" || !ok || len(report.Missing) != 1 || report.Missing[0] != tool {
		t.Fatalf("%+v", r)
	}
	cmd := exec.Command("git", "init", "--bare", tool)
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "GIT_") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, args := range [][]string{
		{"check", "inventory", "--json"},
		{"check", "inventory", "--inventory", filepath.Join(workspace.Inventory, "tools.yaml"), "--json"},
	} {
		command := NewRoot()
		command.SetArgs(args)
		var out bytes.Buffer
		command.SetOut(&out)
		if err := command.Execute(); err != nil {
			t.Fatalf("%v: %s", err, &out)
		}
		if !strings.Contains(out.String(), `"status": "passed"`) || strings.Contains(out.String(), `"name": "worktrees"`) {
			t.Fatal(out.String())
		}
	}
}

func TestInventoryChecksEachConfiguredWorkspace(t *testing.T) {
	work := inventoryWorkspace(t, "work", false)
	personal := inventoryWorkspace(t, "personal", true)
	configureWorkspaces(t, work, personal)
	report := checkInventory(checkOptions{}).Report.(inventory.Report)
	if len(report.Missing) != 2 || len(report.Errors) != 0 {
		t.Fatalf("%+v", report)
	}
	for _, name := range []string{"work", "personal"} {
		report := checkInventory(checkOptions{workspace: name}).Report.(inventory.Report)
		if len(report.Missing) != 1 || len(report.Errors) != 0 {
			t.Fatalf("%s: %+v", name, report)
		}
		root := work.Root
		if name == "personal" {
			root = personal.Root
		}
		if !strings.HasPrefix(report.Missing[0], root+string(filepath.Separator)) {
			t.Fatalf("wrong workspace: %+v", report)
		}
	}
	report = checkInventory(checkOptions{inventoryDir: work.Inventory}).Report.(inventory.Report)
	if len(report.Errors) != 1 || !strings.Contains(report.Errors[0], "--workspace") {
		t.Fatalf("%+v", report)
	}
	report = checkInventory(checkOptions{workspace: "personal", inventoryDir: work.Inventory}).Report.(inventory.Report)
	if len(report.Errors) != 0 || len(report.Missing) != 1 || !strings.HasPrefix(report.Missing[0], personal.Root) {
		t.Fatalf("%+v", report)
	}
	report = checkInventory(checkOptions{workspace: "unknown"}).Report.(inventory.Report)
	if len(report.Errors) != 1 || !strings.Contains(report.Errors[0], "unknown workspace") {
		t.Fatalf("%+v", report)
	}
	work.Inventory = filepath.Join(t.TempDir(), "missing.yaml")
	configureWorkspaces(t, work, personal)
	report = checkInventory(checkOptions{}).Report.(inventory.Report)
	if len(report.Errors) != 1 || !strings.Contains(report.Errors[0], "work:") || len(report.Missing) != 1 || !strings.HasPrefix(report.Missing[0], personal.Root) {
		t.Fatalf("%+v", report)
	}
}

func TestWorktreeCheckRunsWithoutInventory(t *testing.T) {
	workspace := inventoryWorkspace(t, "work", false)
	workspace.Inventory = filepath.Join(t.TempDir(), "missing.yaml")
	configureWorkspaces(t, workspace)
	cmd := NewRoot()
	cmd.SetArgs([]string{"check", "worktrees", "--inventory", "/does-not-exist"})
	var out bytes.Buffer
	cmd.SetOut(&out)
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if out.String() != "Worktrees\n\n  No issues found.\n" {
		t.Fatal(out.String())
	}
	if r := checkWorktrees(checkOptions{workspace: "unknown"}); r.Status != "failed" {
		t.Fatalf("%+v", r)
	}
	t.Setenv("MOONGATE_CONFIG", filepath.Join(t.TempDir(), "missing.yaml"))
	if r := checkWorktrees(checkOptions{}); r.Status != "failed" {
		t.Fatalf("%+v", r)
	}
	if r := checkInventory(checkOptions{}); r.Status != "failed" {
		t.Fatalf("%+v", r)
	}
}

func TestWorktreeWorkspaceSelection(t *testing.T) {
	work := inventoryWorkspace(t, "work", false)
	personal := inventoryWorkspace(t, "personal", true)
	configureWorkspaces(t, work, personal)
	for _, workspace := range []config.Workspace{work, personal} {
		meta := filepath.Join(workspace.Root, "broken", ".git")
		if err := os.MkdirAll(meta, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(meta, "HEAD"), []byte("invalid"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, workspace := range []config.Workspace{work, personal} {
		r := checkWorktrees(checkOptions{workspace: workspace.Name})
		report := r.Report.(worktree.Report)
		if r.Status != "failed" || len(report.Errors) != 1 || !strings.Contains(report.Errors[0], workspace.Root) {
			t.Fatalf("%s: %+v", workspace.Name, r)
		}
	}
}

func TestWorktreeFailureSemantics(t *testing.T) {
	for _, tt := range []struct {
		entry worktree.Entry
		want  bool
	}{
		{worktree.Entry{Classification: "merged"}, false},
		{worktree.Entry{Classification: "stale"}, false},
		{worktree.Entry{Classification: "invalid"}, true},
		{worktree.Entry{Classification: "unknown"}, true},
		{worktree.Entry{Classification: "unknown", Primary: true}, false},
		{worktree.Entry{Classification: "unknown", Worktree: worktree.Worktree{Bare: true}}, false},
		{worktree.Entry{Classification: "unknown", Worktree: worktree.Worktree{Detached: true}}, false},
		{worktree.Entry{Classification: "unknown", Worktree: worktree.Worktree{Prunable: true}}, false},
	} {
		if got := hasProblems(worktree.Report{Worktrees: []worktree.Entry{tt.entry}}); got != tt.want {
			t.Fatalf("%+v: %v", tt.entry, got)
		}
	}
	if !hasProblems(worktree.Report{Errors: []string{"failed"}}) {
		t.Fatal("scan errors must fail")
	}
}
