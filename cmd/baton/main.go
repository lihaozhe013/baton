package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/lihaozhe013/baton/internal/config"
	"github.com/lihaozhe013/baton/internal/db"
	"github.com/lihaozhe013/baton/internal/git"
	"github.com/lihaozhe013/baton/internal/runner"
	"github.com/lihaozhe013/baton/internal/scheduler"
	"github.com/lihaozhe013/baton/internal/server"
	webui "github.com/lihaozhe013/baton/web"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "baton: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	log.SetFlags(log.LstdFlags)

	addr := flag.String("addr", envOr("BATON_ADDR", "127.0.0.1:8080"), "HTTP listen address")
	repoFlag := flag.String("repo", envOr("BATON_REPO", ""), "Repository directory to operate in (default current directory)")
	dataFlag := flag.String("data-dir", envOr("BATON_DATA_DIR", ""), "Directory for Baton data (default <repo>/.baton)")
	versionFlag := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *versionFlag {
		fmt.Println(config.Version)
		return nil
	}

	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("resolve working directory: %w", err)
	}

	repoPath := cwd
	if *repoFlag != "" {
		repoPath, err = absPath(*repoFlag)
		if err != nil {
			return fmt.Errorf("resolve repository path: %w", err)
		}
	}
	info, err := os.Stat(repoPath)
	if err != nil {
		return fmt.Errorf("inspect repository path: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("repository path %s is not a directory", repoPath)
	}

	dataDir := *dataFlag
	if dataDir == "" {
		dataDir = filepath.Join(repoPath, ".baton")
	} else {
		dataDir, err = absPath(dataDir)
		if err != nil {
			return fmt.Errorf("resolve data directory: %w", err)
		}
	}
	dbPath := filepath.Join(dataDir, "baton.db")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	store, err := db.Open(ctx, dbPath)
	if err != nil {
		return err
	}
	defer store.Close()

	repo := git.New(repoPath)
	broker := runner.NewBroker()
	sched, err := scheduler.New(ctx, store, repo, broker, repoPath)
	if err != nil {
		return err
	}

	srv := server.New(store, sched, repo, broker, repoPath, webui.Dist())
	agent := config.DefaultAgent()
	fmt.Printf("%s %s\n", config.AppName, config.Version)
	fmt.Printf("Repository: %s (git repository: %t)\n", repoPath, repo.IsRepo(ctx))
	fmt.Printf("Database:   %s\n", dbPath)
	fmt.Printf("Agent:      %s | %s | %s | reasoning %s\n", agent.Name, agent.Command, agent.Model, agent.Reasoning)
	fmt.Printf("Listen:     http://%s\n", *addr)

	serveErr := server.Serve(ctx, *addr, srv.Handler())

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := sched.Shutdown(shutdownCtx); err != nil {
		log.Printf("scheduler shutdown: %v", err)
	}
	return serveErr
}

func absPath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
