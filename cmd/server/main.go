package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/saroel01/aether-cbt/internal/config"
	"github.com/saroel01/aether-cbt/internal/server"
)

func main() {
	// Load .env file manually if exists (zero-dependency loader, LF/CRLF-safe).
	loadDotEnv()

	shouldServe, exitCode := dispatchCLI(os.Args[1:])
	if !shouldServe {
		os.Exit(exitCode)
	}

	cfg, err := config.LoadWithError()
	if err != nil {
		log.Fatalf("FATAL configuration error: %v", err)
	}
	// Explicit security check for production startup (P0-3).
	if cfg.Environment == "production" || cfg.Environment == "prod" {
		if err := config.ValidateJWTSecret(cfg.JWTSecret, cfg.Environment); err != nil {
			log.Fatalf("FATAL production configuration rejected: %v", err)
		}
	}

	engine := server.NewEngine()
	if err := engine.Start(context.Background(), server.Options{
		Config:        cfg,
		AppVersion:    AppVersion,
		MigrationsDir: os.Getenv("MIGRATIONS_DIR"),
		DesktopMode:   false,
	}); err != nil {
		log.Fatalf("Server failed to start: %v", err)
	}

	// Graceful shutdown listener (Clause 2.23).
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
	sig := <-sigChan
	log.Printf("Received signal %s, initiating graceful shutdown...", sig)

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := engine.Stop(shutdownCtx); err != nil {
		log.Printf("Graceful shutdown warning: %v", err)
	}
	log.Println("Aether CBT shutdown complete")
}

func getEnvString(key, fallback string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	return value
}

func proxyConfig(raw string) []string {
	return server.ProxyConfig(raw)
}

func getEnvInt(key string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}
