package command

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/smedijan/moongate/internal/inventory"
)

func TestCatalogRunsAllChecksAndAggregatesFailure(t *testing.T) {
	for _, jsonOutput := range []bool{false, true} {
		var called []string
		checks := []checkDefinition{}
		for _, name := range []string{"first", "second"} {
			checks = append(checks, checkDefinition{name: name, run: func(checkOptions) checkResult {
				called = append(called, name)
				return result(name, map[string]string{"finding": name}, name == "first", func(out io.Writer) error { _, err := fmt.Fprintln(out, name); return err })
			}})
		}
		var out bytes.Buffer
		if err := runChecks(&out, checks, checkOptions{}, jsonOutput); !errors.Is(err, ErrReported) {
			t.Fatalf("error: %v", err)
		}
		if !reflect.DeepEqual(called, []string{"first", "second"}) {
			t.Fatalf("called: %v", called)
		}
		if jsonOutput {
			var parsed struct {
				Checks []checkResult `json:"checks"`
			}
			if err := json.Unmarshal(out.Bytes(), &parsed); err != nil {
				t.Fatal(err)
			}
			if len(parsed.Checks) != 2 || parsed.Checks[0].Status != "failed" || parsed.Checks[1].Status != "passed" {
				t.Fatalf("%+v", parsed)
			}
		} else if out.String() != "first\n\nsecond\n" {
			t.Fatal(out.String())
		}
	}
}

func TestCheckInventorySelection(t *testing.T) {
	dir := t.TempDir()
	workspace := inventoryWorkspace(t, "work", false)
	configureWorkspaces(t, workspace)
	for _, args := range [][]string{
		{"check", "inventory", "--inventory", dir},
		{"check", "--json", "--inventory", dir, "inventory"},
	} {
		var out, stderr bytes.Buffer
		cmd := NewRoot()
		cmd.SetArgs(args)
		cmd.SetOut(&out)
		cmd.SetErr(&stderr)
		if err := cmd.Execute(); !errors.Is(err, ErrReported) {
			t.Fatalf("error: %v", err)
		}
		if strings.Contains(out.String(), "Worktrees") || !strings.Contains(out.String(), "inventory contains no repositories") || stderr.Len() != 0 {
			t.Fatalf("%s %s", &out, &stderr)
		}
	}
	cmd := NewRoot()
	cmd.SetArgs([]string{"check", "inventroy"})
	if err := cmd.Execute(); err == nil {
		t.Fatal("accepted unknown selector")
	}
}

func TestInventoryHumanOutput(t *testing.T) {
	var out bytes.Buffer
	if err := writeInventoryReport(&out, inventory.Report{}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "Inventory\n\n  No issues found.\n" {
		t.Fatal(out.String())
	}
	out.Reset()
	if err := writeInventoryReport(&out, inventory.Report{Missing: []string{"/absent"}, Unlisted: []string{"/extra"}, Errors: []string{"bad metadata"}}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Missing primary clones", "/absent", "Unlisted primary clones", "/extra", "Errors", "bad metadata"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q: %s", want, &out)
		}
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestCheckOutputErrors(t *testing.T) {
	checks := []checkDefinition{{name: "test", run: func(checkOptions) checkResult {
		return result("test", struct{}{}, false, func(w io.Writer) error { _, err := fmt.Fprintln(w, "result"); return err })
	}}}
	for _, jsonOutput := range []bool{false, true} {
		if err := runChecks(brokenWriter{}, checks, checkOptions{}, jsonOutput); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("error: %v", err)
		}
	}
	if err := writeInventoryReport(brokenWriter{}, inventory.Report{}); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("error: %v", err)
	}
	var out bytes.Buffer
	if err := runChecks(&out, checks, checkOptions{}, false); err != nil {
		t.Fatal(err)
	}
}

func TestCatalogMatchesCommands(t *testing.T) {
	cmd := newCheck()
	for _, definition := range checkCatalog() {
		found, _, err := cmd.Find([]string{definition.name})
		if err != nil || found == cmd || found.Short != definition.summary {
			t.Fatalf("missing catalog entry %s", definition.name)
		}
	}
}
