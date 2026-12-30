package command

import (
	"bytes"
	"strings"
	"testing"

	"github.com/smedijan/moongate/internal/worktree"
)

func TestCleanConfirmation(t *testing.T) {
	entries := []worktree.Entry{
		{Classification: "merged", DefaultBranch: "main", Worktree: worktree.Worktree{Path: "/merged", Branch: "feature"}},
		{Classification: "stale", DefaultBranch: "main", Worktree: worktree.Worktree{Path: "/stale", Branch: "old"}},
		{Classification: "invalid", Worktree: worktree.Worktree{Path: "/invalid"}},
		{Classification: "active", DefaultBranch: "main", Worktree: worktree.Worktree{Path: "/active", Branch: "active"}},
	}
	for _, tc := range []struct {
		name, input, want string
		yes               bool
	}{
		{"confirm", "y\n", "/merged,/stale,/invalid", false},
		{"cancel", "n\n", "", false},
		{"noninteractive", "", "/merged,/stale,/invalid", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			var removed []string
			err := runClean(strings.NewReader(tc.input), &out, &errOut, worktree.Report{Worktrees: entries}, tc.yes, true, func(e worktree.Entry) error { removed = append(removed, e.Worktree.Path); return nil })
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(removed, ","); got != tc.want {
				t.Fatalf("removed %q, want %q", got, tc.want)
			}
			if strings.Contains(out.String(), "/active") {
				t.Fatal("presented ineligible worktree")
			}
			if !strings.Contains(out.String(), "discarded") {
				t.Fatal("missing force warning")
			}
			if tc.yes && strings.Contains(out.String(), "[y/N]") {
				t.Fatal("unexpected prompt")
			}
		})
	}
}
