package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"govec/internal/embed"
	"govec/internal/enrich"
	"govec/internal/extract"
	"govec/internal/pipeline"
	"govec/internal/rerank"
	"govec/internal/store"
)

var indexCmd = &cobra.Command{
	Use:   "index",
	Short: "Index a project's source code",
	Long:  "Index Go source files into a local vector database for semantic search.",
	RunE:  runIndex,
}

func init() {
	indexCmd.Flags().String("name", "", "project name (required)")
	indexCmd.Flags().String("path", "", "path to project root (required)")
	indexCmd.Flags().String("service", "", "service name (defaults to --name)")
	indexCmd.MarkFlagRequired("name")
	indexCmd.MarkFlagRequired("path")

	rootCmd.AddCommand(indexCmd)
}

func runIndex(cmd *cobra.Command, args []string) error {
	name, _ := cmd.Flags().GetString("name")
	projPath, _ := cmd.Flags().GetString("path")
	service, _ := cmd.Flags().GetString("service")

	absPath, err := filepath.Abs(projPath)
	if err != nil {
		return fmt.Errorf("resolve path: %w", err)
	}

	if _, err := os.Stat(absPath); os.IsNotExist(err) {
		return fmt.Errorf("path does not exist: %s", absPath)
	}

	ctx := context.Background()

	// Initialize embedder
	fmt.Println("Loading embedding model...")
	embedder, err := embed.NewHugotEmbedder(embed.HugotConfig{
		ModelName: viper.GetString("model"),
		ModelDir:  modelDir(),
		Dim:       384,
	})
	if err != nil {
		return fmt.Errorf("init embedder: %w", err)
	}
	defer embedder.Close()

	// Initialize store
	projectDB := dbDir(name)
	os.MkdirAll(projectDB, 0755)

	vectorStore, err := store.NewStore(ctx, projectDB)
	if err != nil {
		return fmt.Errorf("init store: %w", err)
	}
	defer vectorStore.Close()

	if err := vectorStore.EnsureTable(ctx); err != nil {
		return fmt.Errorf("ensure table: %w", err)
	}

	// Build registry
	registry := pipeline.NewRegistry()
	registry.RegisterExtractor(extract.NewGoASTExtractor())
	registry.RegisterEnricher(enrich.NewBasicEnricher())
	registry.RegisterEnricher(enrich.NewGoTypeEnricher())
	registry.RegisterReranker(rerank.NewNoOpReranker())

	// Run indexer
	indexer := pipeline.NewIndexer(registry, embedder, vectorStore)
	return indexer.Index(ctx, pipeline.IndexConfig{
		Name:      name,
		Path:      absPath,
		Service:   service,
		BatchSize: viper.GetInt("batch_size"),
	})
}
