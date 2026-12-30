// Package inventory loads the repository map and checks it against local clones.
package inventory

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Area groups organizations and repositories by task area.
type Area struct {
	Area          string         `yaml:"area"`
	Organizations []Organization `yaml:"organizations"`
}

// Organization describes a hosting organization and its workspace-relative container.
type Organization struct {
	Path         string       `yaml:"path"`
	Description  string       `yaml:"description"`
	Repositories []Repository `yaml:"repositories"`
}

// Repository describes a primary clone. Path defaults to Name within its organization.
type Repository struct {
	Name        string `yaml:"name"`
	Path        string `yaml:"path,omitempty"`
	Description string `yaml:"description"`
	Group       string `yaml:"group,omitempty"`
	Evidence    string `yaml:"evidence,omitempty"`
}

// Map holds validated, absolute paths; organization containers are not repositories.
type Map struct {
	Roots         []string
	Repositories  map[string]Repository
	Organizations map[string]Organization
}

func decode(path string, value any) error {
	f, err := os.Open(path) // #nosec G304 -- Inventory files are explicitly selected in the local configuration.
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	d := yaml.NewDecoder(f)
	d.KnownFields(true)
	if err := d.Decode(value); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	var extra any
	if err := d.Decode(&extra); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%s: expected one YAML document", path)
	}
	return nil
}

func within(parent, path string) bool {
	rel, err := filepath.Rel(parent, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func relativePath(base, rel string) (string, error) {
	if strings.TrimSpace(rel) == "" || filepath.IsAbs(rel) || rel == "~" || strings.HasPrefix(rel, "~/") {
		return "", fmt.Errorf("inventory path must be workspace-relative: %q", rel)
	}
	full := filepath.Join(base, rel)
	if !within(base, full) {
		return "", fmt.Errorf("inventory path escapes its parent: %s", rel)
	}
	return full, nil
}

// Load reads a single YAML area or all YAML areas in a directory. Root comes
// exclusively from workspace configuration; inventories remain portable maps.
// Unknown fields, duplicates, escaping paths and incomplete records are errors.
func Load(location, root string) (Map, error) {
	m := Map{Repositories: map[string]Repository{}, Organizations: map[string]Organization{}}
	if !filepath.IsAbs(root) {
		return m, errors.New("inventory requires an absolute workspace root")
	}
	m.Roots = []string{filepath.Clean(root)}
	info, err := os.Stat(location)
	if err != nil {
		return m, err
	}
	files := []string{location}
	if info.IsDir() {
		files = nil
		entries, err := os.ReadDir(location)
		if err != nil {
			return m, err
		}
		for _, entry := range entries {
			if !entry.IsDir() && (filepath.Ext(entry.Name()) == ".yaml" || filepath.Ext(entry.Name()) == ".yml") {
				files = append(files, filepath.Join(location, entry.Name()))
			}
		}
	}
	areas := map[string]bool{}
	for _, file := range files {
		var area Area
		if err := decode(file, &area); err != nil {
			return m, err
		}
		if strings.TrimSpace(area.Area) == "" || len(area.Organizations) == 0 {
			return m, fmt.Errorf("%s: area and organizations are required", file)
		}
		if areas[area.Area] {
			return m, fmt.Errorf("duplicate area: %s", area.Area)
		}
		areas[area.Area] = true
		for _, org := range area.Organizations {
			path, err := relativePath(root, org.Path)
			if err != nil {
				return m, err
			}
			if strings.TrimSpace(org.Description) == "" {
				return m, fmt.Errorf("%s: organization description is required", path)
			}
			if previous, exists := m.Organizations[path]; exists && previous.Description != org.Description {
				return m, fmt.Errorf("conflicting organization descriptions: %s", path)
			}
			m.Organizations[path] = org
			for _, repo := range org.Repositories {
				if strings.TrimSpace(repo.Name) == "" || strings.ContainsAny(repo.Name, "/\\") || repo.Name == "." || repo.Name == ".." || strings.TrimSpace(repo.Description) == "" {
					return m, fmt.Errorf("%s: repository name and description are required", file)
				}
				rel := repo.Path
				if rel == "" {
					rel = repo.Name
				}
				full, err := relativePath(path, rel)
				if err != nil {
					return m, err
				}
				if _, exists := m.Repositories[full]; exists {
					return m, fmt.Errorf("duplicate repository: %s", full)
				}
				m.Repositories[full] = repo
			}
		}
	}
	if len(m.Repositories) == 0 {
		return m, errors.New("inventory contains no repositories")
	}
	return m, nil
}
