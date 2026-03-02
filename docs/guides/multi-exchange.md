# Multi-Exchange Architecture

This document describes how to configure and extend the trading system to support multiple cryptocurrency exchanges running in parallel.

## Overview

The multi-exchange architecture enables running the same trading services (Direction, Liquidation, Execution, Order Manager) across multiple exchanges simultaneously. Each exchange operates independently with:

- **Isolated Redis keys**: Data is prefixed with the exchange name (e.g., `scalping:coindcx:direction:BTCUSDT`)
- **Separate API instances**: Each exchange has its own authenticated API client
- **Independent symbols**: Each exchange can trade different symbol sets
- **Parallel execution**: All exchanges run concurrently in separate goroutines

## Configuration

### 1. YAML Configuration (`configs/shared.yaml`)

Configure exchanges under the `exchanges` section:

```yaml
exchanges:
  exchanges:
    - name: coindcx
      enabled: true
      base_url: "https://api.coindcx.com"
      use_futures: true
      symbols: []  # Empty = use global market.symbols

    - name: binance
      enabled: true
      base_url: "https://fapi.binance.com"
      use_futures: true
      symbols:
        - BTCUSDT
        - ETHUSDT

    - name: bybit
      enabled: false  # Disabled - won't run
      base_url: "https://api.bybit.com"
      use_futures: true
```

#### Configuration Fields

| Field | Type | Description |
|-------|------|-------------|
| `name` | string | Exchange identifier (lowercase): `coindcx`, `binance`, `bybit` |
| `enabled` | bool | Whether this exchange is active |
| `base_url` | string | API base URL for the exchange |
| `use_futures` | bool | Enable futures/derivatives trading |
| `symbols` | []string | Symbols to trade (empty = use global `market.symbols`) |

### 2. Environment Variables (`.env`)

Set API credentials for each exchange using the naming convention `{EXCHANGE}_API_KEY` and `{EXCHANGE}_API_SECRET`:

```bash
# CoinDCX
COINDCX_API_KEY=your_coindcx_api_key
COINDCX_API_SECRET=your_coindcx_api_secret

# Binance
BINANCE_API_KEY=your_binance_api_key
BINANCE_API_SECRET=your_binance_api_secret

# Bybit
BYBIT_API_KEY=your_bybit_api_key
BYBIT_API_SECRET=your_bybit_api_secret
```

The exchange name in the environment variable must match the `name` field in the YAML config (case-insensitive).

## Architecture Components

### Exchange Registry

The `ExchangeRegistry` manages all active exchange instances:

```go
// internal/exchange/factory.go
type ExchangeInstance struct {
    Name       string                 // Exchange identifier
    API        interfaces.ExchangeAPI // The exchange API implementation
    Symbols    []string               // Symbols to trade
    UseFutures bool                   // Futures trading enabled
}

type ExchangeRegistry struct {
    instances map[string]*ExchangeInstance
}
```

### Multi-Exchange Runner

The `Runner` orchestrates parallel execution across exchanges:

```go
// internal/multiexchange/runner.go
type Runner struct {
    registry *exchange.ExchangeRegistry
    services map[string]map[string]Runnable  // exchange -> service -> instance
}
```

### Service Factory

Each service provides a factory function for creating exchange-specific instances:

```go
// internal/services/factory.go
func DirectionServiceFactory() multiexchange.ServiceFactory {
    return func(ex *exchange.ExchangeInstance) (multiexchange.Runnable, error) {
        return direction.NewServiceForExchange(cfg, ex.API, ex.Symbols, ex.Name, log)
    }
}
```

## Usage

### Running Services

The main service binaries automatically handle multi-exchange operation:

```bash
# Run direction service for all enabled exchanges
./bin/service_direction

# Run liquidation service for all enabled exchanges
./bin/service_liquidation

# Run execution service for all enabled exchanges
./bin/service_execution

# Run order manager for all enabled exchanges
./bin/service_order_manager
```

Or using make commands:

```bash
make direction      # Direction Service
make liquidation    # Liquidation Service
make execution      # Execution Service
make order-manager  # Order Manager Service
```

### Programmatic Usage

```go
package main

import (
    "context"
    "os"
    "os/signal"
    "syscall"

    "github.com/asifr/quant-trading/internal/config"
    "github.com/asifr/quant-trading/internal/exchange"
    "github.com/asifr/quant-trading/internal/multiexchange"
    "github.com/asifr/quant-trading/internal/services/direction"
    "github.com/asifr/quant-trading/internal/logger"
)

func main() {
    // Load configuration
    cfg, _ := config.Load("configs/shared.yaml")

    // Load credentials for all enabled exchanges
    exchangeNames := cfg.GetEnabledExchangeNames()
    creds, _ := config.LoadMultiExchangeCredentials("", exchangeNames)

    // Create logger
    log := logger.New(logger.Config{Name: "trading-bot"})

    // Create exchange registry
    registry, _ := exchange.CreateExchangeRegistry(cfg, creds, log)

    // Create multi-exchange runner
    runner := multiexchange.NewRunner(registry)

    // Register services
    runner.RegisterService("direction", func(ex *exchange.ExchangeInstance) (multiexchange.Runnable, error) {
        exLog := log.WithField("exchange", ex.Name)
        return direction.NewServiceForExchange(cfg, ex.API, ex.Symbols, ex.Name, exLog)
    })

    // Setup graceful shutdown
    ctx, cancel := context.WithCancel(context.Background())
    go func() {
        sigCh := make(chan os.Signal, 1)
        signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
        <-sigCh
        cancel()
    }()

    // Run all services for all exchanges in parallel
    runner.Run(ctx, 0)
}
```

## Adding a New Exchange

To add support for a new exchange (e.g., Kraken):

### Step 1: Create Exchange Implementation

Create `internal/exchange/kraken.go`:

```go
package exchange

import (
    "context"
    "github.com/asifr/quant-trading/internal/core"
    "github.com/asifr/quant-trading/internal/interfaces"
    "github.com/asifr/quant-trading/internal/models"
    "github.com/asifr/quant-trading/internal/logger"
)

// KrakenAPI implements the Kraken exchange API
type KrakenAPI struct {
    apiKey     string
    apiSecret  string
    baseURL    string
    logger     *logger.Logger
    useFutures bool
}

// NewKrakenAPI creates a new Kraken API client
func NewKrakenAPI(apiKey, apiSecret, baseURL string, log *logger.Logger, useFutures bool) *KrakenAPI {
    return &KrakenAPI{
        apiKey:     apiKey,
        apiSecret:  apiSecret,
        baseURL:    baseURL,
        logger:     log,
        useFutures: useFutures,
    }
}

// Implement all required methods...
func (api *KrakenAPI) GetKlines(ctx context.Context, symbol, interval string, limit int) (core.CandleSlice, error) {
    // Implementation
}

func (api *KrakenAPI) GetTicker(ctx context.Context, symbol string) (*models.Ticker, error) {
    // Implementation
}

// ... implement remaining methods from interfaces.ExchangeAPI

// KrakenAPIAdapter wraps KrakenAPI to implement interfaces.ExchangeAPI
type KrakenAPIAdapter struct {
    *KrakenAPI
}

func NewKrakenAPIAdapter(api *KrakenAPI) *KrakenAPIAdapter {
    return &KrakenAPIAdapter{KrakenAPI: api}
}

// Implement adapter methods if needed...
```

### Step 2: Register in Factory

Update `internal/exchange/factory.go`:

```go
func NewExchangeAPI(exchangeName, baseURL, apiKey, apiSecret string, log *logger.Logger, useFutures bool) (interfaces.ExchangeAPI, error) {
    switch strings.ToLower(exchangeName) {
    case "coindcx":
        api := NewCoinDCXAPI(apiKey, apiSecret, baseURL, log, useFutures)
        return NewCoinDCXAPIAdapter(api), nil

    case "kraken":  // Add new case
        api := NewKrakenAPI(apiKey, apiSecret, baseURL, log, useFutures)
        return NewKrakenAPIAdapter(api), nil

    default:
        return nil, fmt.Errorf("unsupported exchange: %s", exchangeName)
    }
}
```

### Step 3: Add Configuration

Update `configs/shared.yaml`:

```yaml
exchanges:
  exchanges:
    - name: coindcx
      enabled: true
      base_url: "https://api.coindcx.com"
      use_futures: true

    - name: kraken
      enabled: true
      base_url: "https://api.kraken.com"
      use_futures: true
      symbols:
        - XBTUSD
        - ETHUSD
```

### Step 4: Add Credentials

Update `.env`:

```bash
KRAKEN_API_KEY=your_kraken_api_key
KRAKEN_API_SECRET=your_kraken_api_secret
```

### Step 5: Build and Run

```bash
make build
./bin/service_direction  # Will now run for CoinDCX and Kraken
```

## Interface Requirements

New exchange implementations must satisfy `interfaces.ExchangeAPI`:

```go
type ExchangeAPI interface {
    MarketDataProvider
    TradingOperations
}

type MarketDataProvider interface {
    GetKlines(ctx context.Context, symbol, interval string, limit int) (core.CandleSlice, error)
    GetTicker(ctx context.Context, symbol string) (*models.Ticker, error)
}

type TradingOperations interface {
    PlaceFuturesOrder(ctx context.Context, req PlaceOrderRequest) (*OrderResponse, error)
    CancelFuturesOrder(ctx context.Context, orderID string) error
    GetFuturesOrders(ctx context.Context, status, side string, page, pageSize int) ([]FuturesOrder, error)
    GetFuturesPositions(ctx context.Context) ([]FuturesPosition, error)
}
```

## Redis Key Isolation

Each exchange has isolated Redis keys to prevent data conflicts:

| Service | Key Pattern |
|---------|-------------|
| Direction | `{prefix}:{exchange}:direction:{symbol}` |
| Liquidation | `{prefix}:{exchange}:liquidation:{symbol}` |
| Execution | `{prefix}:{exchange}:execution:{symbol}` |
| Trade Cooldown | `{prefix}:{exchange}:trade_cooldown:{symbol}` |

Example keys for CoinDCX:
```
scalping:coindcx:direction:B-BTC_USDT
scalping:coindcx:liquidation:B-BTC_USDT
```

Example keys for Binance:
```
scalping:binance:direction:BTCUSDT
scalping:binance:liquidation:BTCUSDT
```

## Logging

Each exchange instance has contextual logging with the exchange name:

```
{"level":"info","exchange":"coindcx","symbol":"B-BTC_USDT","message":"Direction: BULLISH"}
{"level":"info","exchange":"binance","symbol":"BTCUSDT","message":"Direction: BEARISH"}
```

## Troubleshooting

### Exchange Not Starting

1. Check `enabled: true` in config
2. Verify environment variables are set correctly
3. Check logs for credential errors

### API Errors

1. Verify `base_url` is correct for the exchange
2. Check API key permissions
3. Ensure symbols match the exchange's format

### Data Isolation Issues

1. Verify Redis key prefix is set in config
2. Check that exchange name is consistent across config and code
