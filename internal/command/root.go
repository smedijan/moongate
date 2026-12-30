// Package command defines Moongate's CLI and command-specific guidance.
package command

import (
	"encoding/json"
	"errors"

	"github.com/smedijan/moongate/internal/worktree"
	"github.com/spf13/cobra"
)

// NewRoot constructs an independent command tree, suitable for reuse in tests.
func NewRoot() *cobra.Command {
	root := &cobra.Command{
		Use: "moongate", Short: "Tools for working in the agent environment",
		SilenceErrors: true, SilenceUsage: true,
	}
	worktrees := &cobra.Command{
		Use: "worktree", Short: "Discover and clean up task worktrees",
		Long: "Discover and clean up task worktrees. A matching PR or branch alone does not establish ownership. Ask if ownership is unclear; do not enter another agent's worktree.",
	}
	worktrees.AddCommand(newList(), newClean())
	root.AddCommand(worktrees, newCheck())
	return root
}

func newList() *cobra.Command {
	var repo string
	cmd := &cobra.Command{
		Use: "list", Short: "List worktrees as JSON", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if repo == "" {
				return errors.New("--repo must not be empty")
			}
			list, err := worktree.List(repo)
			if err != nil {
				return err
			}
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			return enc.Encode(list)
		},
	}
	cmd.Flags().StringVar(&repo, "repo", "", "path to repository")
	_ = cmd.MarkFlagRequired("repo")
	return cmd
}
