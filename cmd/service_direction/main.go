// Command service_direction runs the Direction Determination Service for all configured exchanges.
package main

import (
	"context"
	"flag"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/asifr/go-scalping/internal/config"
	"github.com/asifr/go-scalping/internal/exchange"
	"github.com/asifr/go-scalping/internal/interfaces"
	"github.com/asifr/go-scalping/internal/multiexchange"
	"github.com/asifr/go-scalping/internal/services/direction"
	"github.com/asifr/go-scalping/pkg/logger"
)

func main() {
	// Parse flags
	configPath := flag.String("config", "", "Path to service config YAML (merged with configs/shared.yaml if present)")
	envPath := flag.String("env", "", "Path to .env file")
	once := flag.Bool("once", false, "Run one analysis cycle and exit (for API calls)")
	flag.Parse()

	// Find config file
	cfgPath := *configPath
	if cfgPath == "" {
		// Default to configs/service_direction.yaml near executable or CWD
		exePath, err := os.Executable()
		if err == nil {
			exeDir := filepath.Dir(exePath)
			candidate := filepath.Join(exeDir, "configs", "service_direction.yaml")
			if _, err := os.Stat(candidate); err == nil {
				cfgPath = candidate
			} else {
				cfgPath = config.FindConfigPath(exeDir)
			}
		}
		if cfgPath == "" || cfgPath == "config.yaml" {
			// Try current directory
			cwd, _ := os.Getwd()
			candidate := filepath.Join(cwd, "configs", "service_direction.yaml")
			if _, err := os.Stat(candidate); err == nil {
				cfgPath = candidate
			} else {
				cfgPath = config.FindConfigPath(cwd)
			}
		}
	}

	// Load configuration
	cfg, err := config.Load(cfgPath)
	if err != nil {
		panic("Failed to load config: " + err.Error())
	}

	// Load multi-exchange credentials
	exchangeNames := cfg.GetEnabledExchangeNames()
	creds, err := config.LoadMultiExchangeCredentials(*envPath, exchangeNames)
	if err != nil {
		panic("Failed to load API credentials: " + err.Error())
	}

	// Setup logger
	log := logger.New(logger.Config{
		Name:        "service_a_direction",
		Level:       cfg.Logging.Level,
		LogFile:     "logs/service_a_direction.log",
		Console:     true,
		MaxBytes:    cfg.Logging.MaxBytes,
		BackupCount: cfg.Logging.BackupCount,
	})

	log.Info().Str("config", cfgPath).Int("exchanges", len(exchangeNames)).Msg("Configuration loaded")

	// Create exchange registry
	registry, err := exchange.CreateExchangeRegistry(cfg, creds, log)
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to create exchange registry")
	}

	log.Info().Int("exchanges", registry.Count()).Strs("names", registry.Names()).Msg("Exchange registry created")

	// Setup context with cancellation
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Handle shutdown signals
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		sig := <-sigChan
		log.Info().Str("signal", sig.String()).Msg("Received shutdown signal")
		cancel()
	}()

	if *once {
		// Run single analysis cycle for each exchange
		log.Info().Msg("Running single direction analysis cycle for all exchanges")
		for _, ex := range registry.GetAll() {
			exLog := log.WithField("exchange", ex.Name)
			svc, err := direction.NewServiceForExchange(cfg, ex.API, ex.Symbols, ex.Name, exLog)
			if err != nil {
				exLog.Error().Err(err).Msg("Failed to create service")
				continue
			}
			if err := svc.RunAnalysisCycle(ctx); err != nil {
				exLog.Error().Err(err).Msg("Analysis cycle failed")
			}
			svc.Close()
		}
		log.Info().Msg("Single analysis cycle completed for all exchanges")
	} else {
		// Create runner for multi-exchange operation
		runner := multiexchange.NewRunner(registry, cfg)

		// Register direction service factory
		err := runner.RegisterService("direction", func(
			ctx context.Context,
			api interfaces.ExchangeAPI,
			exchangeName string,
			symbols []string,
			cfg *config.Config,
		) (multiexchange.Runnable, error) {
			exLog := log.WithField("exchange", exchangeName)
			return direction.NewServiceForExchange(cfg, api, symbols, exchangeName, exLog)
		})
		if err != nil {
			log.Fatal().Err(err).Msg("Failed to register direction service")
		}

		// Run all services
		if err := runner.Run(ctx); err != nil {
			if err == context.Canceled {
				log.Info().Msg("Service shut down gracefully")
			} else {
				log.Fatal().Err(err).Msg("Service failed")
			}
		}
	}
}
