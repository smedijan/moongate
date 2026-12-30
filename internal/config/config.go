// Package config loads developer-specific Moongate workspace configuration.
package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
)

type Workspace struct {
	Name          string `yaml:"name"`
	Root          string `yaml:"root"`
	Inventory     string `yaml:"inventory"`
	GitHubAccount string `yaml:"github_account"`
}
type Config struct {
	Version    int         `yaml:"version"`
	Workspaces []Workspace `yaml:"workspaces"`
}

// Find locates the explicit config or searches from cwd towards the filesystem root.
func Find() (string, error) {
	if path := os.Getenv("MOONGATE_CONFIG"); path != "" {
		return filepath.Abs(path)
	}
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		path := filepath.Join(dir, ".config", "local.yaml")
		if _, err := os.Stat(path); err == nil {
			return path, nil
		} else if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", errors.New("moongate config not found; create .config/local.yaml or set MOONGATE_CONFIG")
}

func Load(path string) (Config, error) {
	var c Config
	f, err := os.Open(path) // #nosec G304 -- The user explicitly selects the configuration file.
	if err != nil {
		return c, fmt.Errorf("open config: %w", err)
	}
	defer func() { _ = f.Close() }()
	dec := yaml.NewDecoder(f)
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		return c, fmt.Errorf("parse config: %w", err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return c, errors.New("config must contain exactly one YAML document")
	}
	if c.Version != 1 || len(c.Workspaces) == 0 {
		return c, errors.New("config requires version 1 and at least one workspace")
	}
	names := map[string]bool{}
	for i := range c.Workspaces {
		w := &c.Workspaces[i]
		if strings.TrimSpace(w.Name) == "" || names[w.Name] || strings.TrimSpace(w.GitHubAccount) == "" || strings.TrimSpace(w.Root) == "" || strings.TrimSpace(w.Inventory) == "" {
			return c, fmt.Errorf("workspace %d requires a unique name, root, inventory and github_account", i+1)
		}
		names[w.Name] = true
		w.Root, err = expand(w.Root, filepath.Dir(path))
		if err != nil {
			return c, err
		}
		inventoryBase := filepath.Dir(path)
		if filepath.Base(inventoryBase) == ".config" {
			inventoryBase = filepath.Dir(inventoryBase)
		} else if !filepath.IsAbs(w.Inventory) && w.Inventory != "~" && !strings.HasPrefix(w.Inventory, "~/") {
			return c, fmt.Errorf("workspace %s inventory must be absolute or use ~ when config is outside .config", w.Name)
		}
		w.Inventory, err = expand(w.Inventory, inventoryBase)
		if err != nil {
			return c, err
		}
		w.Root, err = filepath.EvalSymlinks(w.Root)
		if err != nil {
			return c, fmt.Errorf("workspace %s root: %w", w.Name, err)
		}
		info, e := os.Stat(w.Root)
		if e != nil || !info.IsDir() {
			return c, fmt.Errorf("workspace %s root must be a directory", w.Name)
		}
		for _, prev := range c.Workspaces[:i] {
			if contains(prev.Root, w.Root) || contains(w.Root, prev.Root) {
				return c, fmt.Errorf("workspace roots overlap: %s and %s", prev.Name, w.Name)
			}
		}
	}
	return c, nil
}
func contains(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
func expand(path, base string) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if path == "~" {
			path = home
		} else {
			path = filepath.Join(home, strings.TrimPrefix(path, "~/"))
		}
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(base, path)
	}
	return filepath.Abs(path)
}
