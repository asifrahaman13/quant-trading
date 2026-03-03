# Watchlist Service

The Watchlist Service monitors symbols for trading opportunities by detecting SMC patterns (CHOCH, FVGs, Order Blocks) and publishing them to Redis for the Execution Service.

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

strategy:
  smart_money_execution:
    # CHOCH Detection
    choch_enabled: true
    choch_analysis_candles: 350
    choch_swing_lookback: 15
    choch_max_age_candles: 7
    
    # CHOCH Algorithm 1: Structure Break (default)
    # Detects break of swing point before extreme
    
    # CHOCH Algorithm 2: Trend Exhaustion (alternative)
    choch_exhaustion_enabled: true
    
    # FVG Detection
    fvg_enabled: true
    fvg_entry_level_pct: 0.60
    fvg_min_gap_atr_pct: 0.70
    
    # Order Block Detection
    order_block_enabled: true
    order_block_entry_level_pct: 0.50
    order_block_atr_period: 14
    order_block_atr_multiplier: 1.5
```

## CHOCH Detection

The service supports two CHOCH detection algorithms that work as alternatives:

### Algorithm 1: Structure Break (Default)

Detects CHOCH when price breaks a swing point that formed before the extreme:

```text
Bearish CHOCH:
1. Find highest swing high (extreme)
2. Find swing low before the extreme
3. If price closes below that swing low → CHOCH detected

Bullish CHOCH:
1. Find lowest swing low (extreme)
2. Find swing high before the extreme
3. If price closes above that swing high → CHOCH detected
```

### Algorithm 2: Trend Exhaustion (Alternative)

Detects CHOCH based on trend exhaustion patterns using LIS/LDS analysis:

```text
1. Analyze recent swing points for trend patterns
2. Detect when trend momentum is exhausting
3. Confirm with structure break
```

**Note**: If either algorithm detects CHOCH, the pattern is considered valid.

## Pattern Detection

### Fair Value Gaps (FVG)

Detects imbalances in price action:
- Bullish FVG: Gap between candle 1 high and candle 3 low
- Bearish FVG: Gap between candle 1 low and candle 3 high

### Order Blocks

Identifies institutional order flow zones:
- Bullish OB: Last bearish candle before bullish move
- Bearish OB: Last bullish candle before bearish move

**ATR-Based Zone Selection**: Order Block zones use dynamic boundaries based on ATR:
- If candle range > ATR × multiplier: Use body (Open/Close)
- Otherwise: Use full range (High/Low)

## Redis Data Structure

Published watchlist entries:

```json
{
  "symbol": "BTCUSDT",
  "direction": "long",
  "pattern_type": "choch",
  "entry_zone": {
    "high": 65000,
    "low": 64800
  },
  "invalidation": 64500,
  "target": 66000,
  "timeframe": "5m",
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
