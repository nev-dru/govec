package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"govec/internal/embed"
	"govec/internal/pipeline"
	"govec/internal/rerank"
	"govec/internal/store"
)

var searchCmd = &cobra.Command{
	Use:   "search [query]",
	Short: "Search across indexed projects",
	Long:  "Search for code using natural language queries across all indexed projects.",
	Args:  cobra.ExactArgs(1),
	RunE:  runSearch,
}

func init() {
	searchCmd.Flags().StringP("service", "s", "", "filter results to a specific service")
	searchCmd.Flags().StringP("type", "t", "", "filter by chunk type (function, method, struct, interface)")
	searchCmd.Flags().IntP("limit", "n", 10, "number of results")
	searchCmd.Flags().Bool("json", false, "output as JSON")
	searchCmd.Flags().BoolP("verbose", "v", false, "show full code snippets")

	rootCmd.AddCommand(searchCmd)
}

func runSearch(cmd *cobra.Command, args []string) error {
	query := args[0]
	service, _ := cmd.Flags().GetString("service")
	chunkType, _ := cmd.Flags().GetString("type")
	limit, _ := cmd.Flags().GetInt("limit")
	jsonOutput, _ := cmd.Flags().GetBool("json")
	verbose, _ := cmd.Flags().GetBool("verbose")

	ctx := context.Background()

	// Initialize embedder
	embedder, err := embed.NewHugotEmbedder(embed.HugotConfig{
		ModelName: viper.GetString("model"),
		ModelDir:  modelDir(),
		Dim:       384,
	})
	if err != nil {
		return fmt.Errorf("init embedder: %w", err)
	}
	defer embedder.Close()

	// Scan all project DBs
	dbBase := filepath.Join(dataDir(), "db")
	entries, err := os.ReadDir(dbBase)
	if err != nil {
		return fmt.Errorf("no indexed projects found (run 'govec index' first)")
	}

	registry := pipeline.NewRegistry()
	registry.RegisterReranker(rerank.NewNoOpReranker())

	var allResults []pipeline.SearchResult

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		projectDB := filepath.Join(dbBase, entry.Name())
		vectorStore, err := store.NewStore(ctx, projectDB)
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: could not open %s: %v\n", entry.Name(), err)
			continue
		}

		if err := vectorStore.EnsureTable(ctx); err != nil {
			vectorStore.Close()
			fmt.Fprintf(os.Stderr, "warning: could not open table in %s: %v\n", entry.Name(), err)
			continue
		}

		searcher := pipeline.NewSearcher(registry, embedder, vectorStore)
		results, err := searcher.Search(ctx, pipeline.SearchConfig{
			Query:     query,
			Service:   service,
			ChunkType: chunkType,
			Limit:     limit,
			Reranker:  "none",
		})
		vectorStore.Close()

		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: search failed in %s: %v\n", entry.Name(), err)
			continue
		}

		allResults = append(allResults, results...)
	}

	// Sort by score descending
	sortResultsByScore(allResults)

	// Trim to limit
	if len(allResults) > limit {
		allResults = allResults[:limit]
	}

	if jsonOutput {
		return printJSON(allResults)
	}

	printHuman(allResults, verbose)
	return nil
}

func sortResultsByScore(results []pipeline.SearchResult) {
	for i := 1; i < len(results); i++ {
		for j := i; j > 0 && results[j].Score > results[j-1].Score; j-- {
			results[j], results[j-1] = results[j-1], results[j]
		}
	}
}

func printJSON(results []pipeline.SearchResult) error {
	type jsonResult struct {
		Score      float32  `json:"score"`
		FilePath   string   `json:"file_path"`
		LineStart  int      `json:"line_start"`
		LineEnd    int      `json:"line_end"`
		Service    string   `json:"service"`
		ChunkType  string   `json:"chunk_type"`
		Name       string   `json:"name"`
		Receiver   string   `json:"receiver,omitempty"`
		Package    string   `json:"package"`
		Preamble   string   `json:"preamble"`
		Code       string   `json:"code"`
		Params     []string `json:"params,omitempty"`
		Returns    []string `json:"returns,omitempty"`
		Implements []string `json:"implements,omitempty"`
		CallsOut   []string `json:"calls_out,omitempty"`
		CalledBy   []string `json:"called_by,omitempty"`
		Imports    []string `json:"imports,omitempty"`
	}

	out := make([]jsonResult, len(results))
	for i, r := range results {
		out[i] = jsonResult{
			Score:      r.Score,
			FilePath:   r.FilePath,
			LineStart:  r.LineStart,
			LineEnd:    r.LineEnd,
			Service:    r.Service,
			ChunkType:  r.ChunkType,
			Name:       r.Name,
			Receiver:   r.Receiver,
			Package:    r.Package,
			Preamble:   r.Preamble,
			Code:       r.Code,
			Params:     r.Params,
			Returns:    r.Returns,
			Implements: r.Implements,
			CallsOut:   r.CallsOut,
			CalledBy:   r.CalledBy,
			Imports:    r.Imports,
		}
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

func printHuman(results []pipeline.SearchResult, verbose bool) {
	if len(results) == 0 {
		fmt.Println("No results found.")
		return
	}

	for i, r := range results {
		fmt.Printf("\n %d. [%.2f] %s:%d-%d  (%s)\n",
			i+1, r.Score, r.FilePath, r.LineStart, r.LineEnd, r.Service)

		label := r.ChunkType + " " + r.Name
		if r.Receiver != "" {
			label = r.ChunkType + " " + r.Name + " on " + r.Receiver
		}
		fmt.Printf("    %s\n", label)
		if len(r.Implements) > 0 {
			fmt.Printf("    implements %s\n", strings.Join(r.Implements, ", "))
		}
		fmt.Printf("    %s\n", r.Preamble)

		if verbose {
			if len(r.CallsOut) > 0 {
				fmt.Printf("    calls: %s\n", strings.Join(r.CallsOut, ", "))
			}
			if len(r.CalledBy) > 0 {
				fmt.Printf("    called by: %s\n", strings.Join(r.CalledBy, ", "))
			}
			fmt.Println("    ──────")
			for _, line := range strings.Split(r.Code, "\n") {
				fmt.Printf("    %s\n", line)
			}
		}
	}
	fmt.Println()
}
