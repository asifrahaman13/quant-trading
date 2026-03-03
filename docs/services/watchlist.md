# Watchlist Service

The Watchlist Service monitors symbols for trading opportunities by detecting SMC patterns (FVGs, Order Blocks) and publishing them to Redis for the Execution Service.

## Overview

The Watchlist Service acts as the pattern detection layer in the trading pipeline:

1. **Subscribes** to direction and liquidation data from Redis
2. **Analyzes** price action for SMC patterns on multiple timeframes
3. **Publishes** valid trading setups to Redis for execution

## Configuration

```yaml
service:
  name: watchlist
  log_level: info

market:
  symbols:
    - BTCUSDT
    - ETHUSDT

watchlist:
  htf_timeframe: "4h"      # Higher timeframe for bias
  ltf_timeframe: "15m"     # Lower timeframe for entries
  lookback_candles: 100    # Candles to analyze
  
  patterns:
    fvg:
      enabled: true
      min_size_percent: 0.1
    orderblock:
      enabled: true
      min_touches: 2
```

## Pattern Detection

### Fair Value Gaps (FVG)

Detects imbalances in price action:
- Bullish FVG: Gap between candle 1 high and candle 3 low
- Bearish FVG: Gap between candle 1 low and candle 3 high

### Order Blocks

Identifies institutional order flow zones:
- Bullish OB: Last bearish candle before bullish move
- Bearish OB: Last bullish candle before bearish move

## Redis Data Structure

Published watchlist entries:

```json
{
  "symbol": "BTCUSDT",
  "direction": "long",
  "pattern_type": "fvg",
  "entry_zone": {
    "high": 65000,
    "low": 64800
  },
  "invalidation": 64500,
  "target": 66000,
  "timeframe": "15m",
  "created_at": 1709424000000
}
```

## Running the Service

```bash
make watchlist
# or
go run ./cmd/service_watchlist --config ./configs/service_watchlist.yaml
```

## Integration

The Watchlist Service integrates with:
- **Direction Service**: Receives market bias
- **Liquidation Service**: Receives liquidation zones for targets
- **Execution Service**: Publishes setups for trade execution
