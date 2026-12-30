package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	if err := os.Mkdir(filepath.Join(dir, "work"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "personal"), 0755); err != nil {
		t.Fatal(err)
	}
	configDir := filepath.Join(dir, ".config")
	if err := os.Mkdir(configDir, 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(configDir, "local.yaml")
	valid := "version: 1\nworkspaces:\n  - name: work\n    root: ~/work\n    inventory: inventory\n    github_account: work-user\n  - name: personal\n    root: ../personal\n    inventory: .config/private.yaml\n    github_account: personal-user\n"
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(valid)
	external := filepath.Join(dir, "external.yaml")
	if err := os.WriteFile(external, []byte(valid), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(external); err == nil || !strings.Contains(err.Error(), "inventory must be absolute") {
		t.Fatalf("external config: %v", err)
	}
	cfg, err := Load(file)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Workspaces[0].Root != filepath.Join(dir, "work") || cfg.Workspaces[0].Inventory != filepath.Join(dir, "inventory") || cfg.Workspaces[1].Inventory != filepath.Join(dir, ".config", "private.yaml") || cfg.Workspaces[1].GitHubAccount != "personal-user" {
		t.Fatalf("%+v", cfg)
	}
	for name, value := range map[string]string{
		"unknown key":     valid + "unknown: true\n",
		"missing account": strings.Replace(valid, "    github_account: work-user\n", "", 1),
		"duplicate name":  strings.Replace(valid, "name: personal", "name: work", 1),
		"duplicate root":  strings.Replace(valid, "root: ../personal", "root: ../work", 1),
		"nested root":     strings.Replace(valid, "root: ~/work", "root: ~", 1),
		"extra document":  valid + "---\nversion: 1\n",
		"bad version":     strings.Replace(valid, "version: 1", "version: 2", 1),
	} {
		t.Run(name, func(t *testing.T) {
			write(value)
			if _, err := Load(file); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestFindFromCheckout(t *testing.T) {
	dir := t.TempDir()
	configDir := filepath.Join(dir, ".config")
	if err := os.Mkdir(configDir, 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(configDir, "local.yaml")
	if err := os.WriteFile(file, []byte("version: 1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	deep := filepath.Join(dir, "cli", "internal")
	if err := os.MkdirAll(deep, 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MOONGATE_CONFIG", "")
	t.Chdir(deep)
	if got, err := Find(); err != nil || got != file {
		t.Fatalf("%s %v", got, err)
	}
	t.Chdir(t.TempDir())
	if _, err := Find(); err == nil || !strings.Contains(err.Error(), "MOONGATE_CONFIG") {
		t.Fatalf("%v", err)
	}
}

func TestFind(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MOONGATE_CONFIG", filepath.Join(dir, "explicit.yaml"))
	if path, err := Find(); err != nil || path != filepath.Join(dir, "explicit.yaml") {
		t.Fatalf("%s %v", path, err)
	}
}
