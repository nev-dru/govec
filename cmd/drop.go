package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var dropCmd = &cobra.Command{
	Use:   "drop [project]",
	Short: "Remove a project's index",
	Args:  cobra.ExactArgs(1),
	RunE:  runDrop,
}

func init() {
	rootCmd.AddCommand(dropCmd)
}

func runDrop(cmd *cobra.Command, args []string) error {
	name := args[0]
	projectDB := dbDir(name)

	if _, err := os.Stat(projectDB); os.IsNotExist(err) {
		return fmt.Errorf("project %q is not indexed", name)
	}

	if err := os.RemoveAll(projectDB); err != nil {
		return fmt.Errorf("remove %s: %w", name, err)
	}

	fmt.Printf("Dropped index for %s\n", name)
	return nil
}
