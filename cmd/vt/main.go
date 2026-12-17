// Package main is the entry point for the vulnerable target application.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/happyhackingspace/vt/internal/app"
	"github.com/happyhackingspace/vt/internal/cli"
	"github.com/happyhackingspace/vt/internal/logger"
	"github.com/happyhackingspace/vt/pkg/provider/registry"
	"github.com/rs/zerolog/log"
)

func main() {
	cfg := app.DefaultConfig()

	appLogger := logger.NewWithLevel(cfg.LogLevel)
	logger.SetGlobal(appLogger)

	application := app.NewApp(registry.NewProviders(cfg.TemplatesPath), cfg)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	// The first signal cancels the command, which then cleans up. The second one
	// ends the process at once.
	context.AfterFunc(ctx, stop)

	if err := cli.New(application).Run(ctx); err != nil {
		if ctx.Err() != nil {
			log.Fatal().Msgf("interrupted: %v", err)
		}
		log.Fatal().Msgf("%v", err)
	}
}
