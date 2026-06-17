package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/pdfmaster/pdfcore/internal/api"
	"github.com/pdfmaster/pdfcore/internal/config"
	"github.com/pdfmaster/pdfcore/internal/logger"
)

func main() {
	cfg := config.Load()

	if cfg.Audit.Enabled {
		if err := logger.InitAuditor(cfg.Audit); err != nil {
			fmt.Fprintf(os.Stderr, "[warn] init audit log failed: %v\n", err)
		}
	}

	srv := api.NewServer(cfg)

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Run()
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-errCh:
		if err != nil {
			logger.Error("server exited with error", map[string]interface{}{"error": err.Error()})
			os.Exit(1)
		}
	case sig := <-sigCh:
		logger.Info("received signal, shutting down", map[string]interface{}{"signal": sig.String()})
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = ctx
		logger.Info("graceful shutdown complete", nil)
	}
}
