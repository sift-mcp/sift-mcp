package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"sift/internal/database"
	"sift/internal/server"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "sift: %v\n", err)
		os.Exit(1)
	}
}

func run() (err error) {
	dbPath := "sift.db"
	if envPath := os.Getenv("SIFT_DB_PATH"); envPath != "" {
		dbPath = envPath
	}

	dbProvider, err := database.NewSQLiteProvider(dbPath)
	if err != nil {
		return fmt.Errorf("initializing database: %w", err)
	}
	defer func() {
		err = errors.Join(err, dbProvider.Close())
	}()

	if err := database.Migrate(dbProvider); err != nil {
		return fmt.Errorf("running migrations: %w", err)
	}

	mcpServer := server.NewFactory(dbProvider).CreateMCPServer()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	fmt.Fprintln(os.Stderr, "Sift MCP server starting (stdio transport)")

	if err := mcpServer.Start(ctx); err != nil && !errors.Is(err, context.Canceled) {
		return fmt.Errorf("mcp server: %w", err)
	}
	return nil
}
