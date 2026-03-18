// Package services provides service factory functions for multi-exchange setups.
package services

import (
	"context"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/multiexchange"
	"github.com/asifr/quant-trading/internal/services/direction"
	"github.com/asifr/quant-trading/internal/services/execution"
	"github.com/asifr/quant-trading/internal/services/liquidation"
	"github.com/asifr/quant-trading/internal/services/order_manager"
)

// DirectionServiceFactory creates direction services for each exchange.
func DirectionServiceFactory(log *logger.Logger) multiexchange.ServiceFactory {
	return func(
		ctx context.Context,
		exchangeAPI interfaces.ExchangeAPI,
		exchangeName string,
		symbols []string,
		cfg *config.Config,
	) (multiexchange.Runnable, error) {
		// ExchangeAPI implements MarketDataProvider
		marketDataAPI, ok := exchangeAPI.(interfaces.MarketDataProvider)
		if !ok {
			// This shouldn't happen if ExchangeAPI embeds MarketDataProvider
			marketDataAPI = exchangeAPI
		}

		// ExchangeAPI implements AccountOperations
		accountAPI, ok := exchangeAPI.(interfaces.AccountOperations)
		if !ok {
			accountAPI = exchangeAPI
		}

		svc, err := direction.NewServiceForExchange(cfg, marketDataAPI, accountAPI, symbols, exchangeName, log)
		if err != nil {
			return nil, err
		}
		return svc, nil
	}
}

// LiquidationServiceFactory creates liquidation services for each exchange.
func LiquidationServiceFactory(log *logger.Logger) multiexchange.ServiceFactory {
	return func(
		ctx context.Context,
		exchangeAPI interfaces.ExchangeAPI,
		exchangeName string,
		symbols []string,
		cfg *config.Config,
	) (multiexchange.Runnable, error) {
		// ExchangeAPI implements MarketDataProvider
		marketDataAPI, ok := exchangeAPI.(interfaces.MarketDataProvider)
		if !ok {
			marketDataAPI = exchangeAPI
		}

		// ExchangeAPI implements AccountOperations
		accountAPI, ok := exchangeAPI.(interfaces.AccountOperations)
		if !ok {
			accountAPI = exchangeAPI
		}

		svc, err := liquidation.NewServiceForExchange(cfg, marketDataAPI, accountAPI, symbols, exchangeName, log)
		if err != nil {
			return nil, err
		}
		return svc, nil
	}
}

// ExecutionServiceFactory creates execution services for each exchange.
func ExecutionServiceFactory(log *logger.Logger) multiexchange.ServiceFactory {
	return func(
		ctx context.Context,
		exchangeAPI interfaces.ExchangeAPI,
		exchangeName string,
		symbols []string,
		cfg *config.Config,
	) (multiexchange.Runnable, error) {
		svc, err := execution.NewServiceForExchange(cfg, exchangeAPI, symbols, exchangeName, log)
		if err != nil {
			return nil, err
		}
		return svc, nil
	}
}

// OrderManagerServiceFactory creates order manager services for each exchange.
func OrderManagerServiceFactory(log *logger.Logger) multiexchange.ServiceFactory {
	return func(
		ctx context.Context,
		exchangeAPI interfaces.ExchangeAPI,
		exchangeName string,
		symbols []string,
		cfg *config.Config,
	) (multiexchange.Runnable, error) {
		// Order manager now needs full ExchangeAPI for trailing SL (candles + TPSL)
		svc, err := order_manager.NewServiceForExchange(cfg, exchangeAPI, exchangeName, log)
		if err != nil {
			return nil, err
		}
		// Wrap the order_manager service since it has a different Run signature
		return multiexchange.WrapSimpleRunnable(svc), nil
	}
}

// RegisterAllServices registers all service factories with the runner.
func RegisterAllServices(runner *multiexchange.Runner, log *logger.Logger) error {
	// Register direction service
	if err := runner.RegisterService("direction", DirectionServiceFactory(log)); err != nil {
		return err
	}

	// Register liquidation service
	if err := runner.RegisterService("liquidation", LiquidationServiceFactory(log)); err != nil {
		return err
	}

	// Register execution service
	if err := runner.RegisterService("execution", ExecutionServiceFactory(log)); err != nil {
		return err
	}

	// Register order manager service
	if err := runner.RegisterService("order_manager", OrderManagerServiceFactory(log)); err != nil {
		return err
	}

	return nil
}
