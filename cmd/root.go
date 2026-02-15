package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var rootCmd = &cobra.Command{
	Use:   "govec",
	Short: "Semantic code search for Go microservices",
	Long:  "govec indexes Go source code into a local vector database and enables semantic search across the entire codebase.",
}

func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func init() {
	cobra.OnInitialize(initConfig)

	rootCmd.PersistentFlags().String("data-dir", "", "data directory (default ~/.cache/govec)")
	rootCmd.PersistentFlags().String("model", "BAAI/bge-small-en-v1.5", "embedding model name")
	rootCmd.PersistentFlags().Int("batch-size", 32, "embedding batch size")

	viper.BindPFlag("data_dir", rootCmd.PersistentFlags().Lookup("data-dir"))
	viper.BindPFlag("model", rootCmd.PersistentFlags().Lookup("model"))
	viper.BindPFlag("batch_size", rootCmd.PersistentFlags().Lookup("batch-size"))
}

func initConfig() {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not find home dir:", err)
		return
	}

	configDir := filepath.Join(home, ".config", "govec")
	viper.AddConfigPath(configDir)
	viper.SetConfigName("config")
	viper.SetConfigType("yaml")

	// Defaults
	viper.SetDefault("data_dir", filepath.Join(home, ".cache", "govec"))
	viper.SetDefault("model", "BAAI/bge-small-en-v1.5")
	viper.SetDefault("batch_size", 32)

	viper.ReadInConfig() // ignore error — config file is optional
}

// dataDir returns the base data directory.
func dataDir() string {
	return viper.GetString("data_dir")
}

// dbDir returns the database directory for a given project.
func dbDir(project string) string {
	return filepath.Join(dataDir(), "db", project)
}

// modelDir returns the directory for cached models.
func modelDir() string {
	return filepath.Join(dataDir(), "models")
}
