package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"govec/internal/store"
)

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show indexed projects and stats",
	RunE:  runStatus,
}

func init() {
	rootCmd.AddCommand(statusCmd)
}

func runStatus(cmd *cobra.Command, args []string) error {
	ctx := context.Background()
	dbBase := filepath.Join(dataDir(), "db")

	entries, err := os.ReadDir(dbBase)
	if err != nil {
		fmt.Println("No indexed projects found. Run 'govec index' to get started.")
		return nil
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "PROJECT\tCHUNKS\tPATH")
	fmt.Fprintln(w, "-------\t------\t----")

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		projectDB := filepath.Join(dbBase, entry.Name())
		vectorStore, err := store.NewStore(ctx, projectDB)
		if err != nil {
			fmt.Fprintf(w, "%s\t%s\t%s\n", entry.Name(), "error", projectDB)
			continue
		}

		if err := vectorStore.EnsureTable(ctx); err != nil {
			vectorStore.Close()
			fmt.Fprintf(w, "%s\t%s\t%s\n", entry.Name(), "error", projectDB)
			continue
		}

		count, err := vectorStore.Count(ctx)
		vectorStore.Close()

		if err != nil {
			fmt.Fprintf(w, "%s\t%s\t%s\n", entry.Name(), "error", projectDB)
			continue
		}

		fmt.Fprintf(w, "%s\t%d\t%s\n", entry.Name(), count, projectDB)
	}

	w.Flush()
	return nil
}
