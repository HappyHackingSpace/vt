// Package main is the entry point for the vulnerable target application.
package main

import (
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

	application := app.NewApp(registry.NewProviders(), cfg)

	if err := cli.New(application).Run(); err != nil {
		log.Fatal().Msgf("%v", err)
	}
}
