package command

import (
	"bytes"
	"strings"
	"testing"
)

func TestCommands(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
		fail bool
	}{
		{"root help", []string{"--help"}, "worktree", false},
		{"worktree guidance", []string{"worktree", "--help"}, "ownership", false},
		{"clean guidance", []string{"worktree", "clean", "--help"}, "--force", false},
		{"non-interactive clean", []string{"worktree", "clean"}, "interactive terminal", true},
		{"unknown command", []string{"unknown"}, "unknown command", true},
		{"required repo", []string{"worktree", "list"}, "repo", true},
		{"extra argument", []string{"worktree", "list", "--repo", ".", "extra"}, "unknown command", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := NewRoot()
			var output bytes.Buffer
			root.SetOut(&output)
			root.SetErr(&output)
			root.SetArgs(tt.args)
			err := root.Execute()
			if (err != nil) != tt.fail {
				t.Fatalf("error = %v", err)
			}
			text := output.String()
			if err != nil {
				text += err.Error()
			}
			if !strings.Contains(text, tt.want) {
				t.Fatalf("expected %q in %q", tt.want, text)
			}
		})
	}
}
