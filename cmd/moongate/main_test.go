package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMainProcess(t *testing.T) {
	if os.Getenv("MOONGATE_TEST_CHILD") == "1" {
		os.Args = append([]string{"moongate"}, strings.Fields(os.Getenv("MOONGATE_TEST_COMMAND"))...)
		main()
		return
	}
	home := t.TempDir()
	meta := filepath.Join(home, "git", "work", "broken", ".git")
	if err := os.MkdirAll(meta, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(meta, "HEAD"), []byte("invalid"), 0644); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(home, "local.yaml")
	if err := os.WriteFile(config, []byte("version: 1\nworkspaces:\n  - name: work\n    root: ~/git/work\n    inventory: ~/inventory\n    github_account: test-account\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(command string) (string, string, error) {
		c := exec.Command(os.Args[0], "-test.run=^TestMainProcess$")
		for _, value := range os.Environ() {
			if !strings.HasPrefix(value, "GIT_") {
				c.Env = append(c.Env, value)
			}
		}
		c.Env = append(c.Env, "MOONGATE_TEST_CHILD=1", "MOONGATE_TEST_COMMAND="+command, "HOME="+home, "MOONGATE_CONFIG="+config, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		var stdout, stderr strings.Builder
		c.Stdout = &stdout
		c.Stderr = &stderr
		err := c.Run()
		return stdout.String(), stderr.String(), err
	}
	stdout, stderr, err := run("check")
	if err == nil || !strings.Contains(stdout, "broken") || !strings.Contains(stdout, "Worktrees") || stderr != "" || strings.Contains(stdout, "moongate:") {
		t.Fatalf("check: err=%v stdout=%q stderr=%q", err, stdout, stderr)
	}
	stdout, stderr, err = run("check --json")
	if err == nil || stderr != "" {
		t.Fatalf("check --json: err=%v stderr=%q", err, stderr)
	}
	var report struct {
		Checks []struct {
			Name   string `json:"name"`
			Report struct {
				Errors []string `json:"errors"`
			} `json:"report"`
		} `json:"checks"`
	}
	if err := json.Unmarshal([]byte(stdout), &report); err != nil || len(report.Checks) != 2 || report.Checks[0].Name != "worktrees" || len(report.Checks[0].Report.Errors) != 1 || !strings.Contains(report.Checks[0].Report.Errors[0], "broken") {
		t.Fatalf("report=%s error=%v", stdout, err)
	}
	_, stderr, err = run("not-a-command")
	if err == nil || !strings.Contains(stderr, "unknown command") || strings.Contains(stderr, "moongate: ") {
		t.Fatalf("err=%v stderr=%q", err, stderr)
	}
}
