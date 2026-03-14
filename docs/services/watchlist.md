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
    choch_timeframe: "5m"           # Timeframe for CHOCH detection
    # choch_analysis_candles is calculated dynamically based on zone origin
    # Formula: htf_candles_ago × htf_hours × 60 / choch_minutes
    choch_swing_lookback: 10
    choch_max_age_candles: 200      # Max age of CHOCH break (0 = use all fetched candles)
    
    # CHOCH Algorithm 1: Structure Break (fallback)
    # Detects break of external level between same-type swings
    
    # CHOCH Algorithm 2: Liquidity Sweep (priority - checked first)
    choch_exhaustion_enabled: true
    choch_liquidity_sweep_min_wick_pct: 0.40  # Minimum wick % (40%)
    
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

The service uses the correct SMC (Smart Money Concepts) CHOCH detection algorithm based on **external levels**.

### Dynamic Candle Calculation

The number of candles fetched for CHOCH analysis is **dynamically calculated** based on the origin of the liquidation zone:

| Zone Origin | Description |
|-------------|-------------|
| Order Block (OB) | How many HTF candles ago the impulsive move started |
| Fair Value Gap (FVG) | How many HTF candles ago the FVG formed |
| OTE (Fibonacci) | How many HTF candles ago the swing point was |
| EQH/EQL | How many HTF candles ago the equal highs/lows formed |
| SWING | How many HTF candles ago the swing zone formed |

**Formula**: `htf_candles_ago × htf_hours × 60 / choch_minutes + 10`

**Example**: If an Order Block formed 10 HTF candles ago (4h timeframe) and CHOCH uses 5m:
- Required candles = 10 × 4 × 60 / 5 + 10 = 490 candles

**Limits**: min=50, max=2000. Default is 100 candles if no origin index is available.

### Algorithm: SMC External Level Detection

The key insight is that we need to find the **external level** - the real swing point between two same-type swings:

```text
Bearish CHOCH (in bearish HTF):
1. Find highest swing HIGH (extreme)
2. Find PREVIOUS swing HIGH (same type) before the extreme
3. Find EXTERNAL LOW - lowest point BETWEEN the two swing highs
4. If candle CLOSES below external low → CHOCH confirmed

Bullish CHOCH (in bullish HTF):
1. Find lowest swing LOW (extreme)
2. Find PREVIOUS swing LOW (same type) before the extreme
3. Find EXTERNAL HIGH - highest point BETWEEN the two swing lows
4. If candle CLOSES above external high → CHOCH confirmed
```

### Why External Levels?

The external level is the swing point that actually caused the move to the extreme - it's the level institutions are protecting. Internal swing points are just noise.

```text
Example (Bearish CHOCH):

    Prev SH              Extreme SH
      /\                    /\
     /  \                  /  \
    /    \    ____________/    \
   /      \__/                  \_____ Break CLOSE below
              ↑
        EXTERNAL LOW
        (lowest between the two SHs)
```

### Break Confirmation

**Important**: Break must be with candle CLOSE, not just wick. A wick touching the level is not a valid break.

### Algorithm 2: Liquidity Sweep (Priority)

The primary CHOCH detection algorithm based on liquidity sweeps:

```text
Bearish Liquidity Sweep:
1. Find LOWEST point in analysis window
2. Find swing HIGHs after that point
3. Keep finding ALL BOS (candle CLOSES above swing high)
4. Take the LAST valid BOS
5. Find sweep candle that:
   - HIGH > BOS HIGH (wick swept above)
   - CLOSE < BOS HIGH (rejected back down)
   - HIGH penetrates HTF zone
   - Upper wick >= 40%
   - Is the HIGHEST point from BOS to current

Bullish Liquidity Sweep: Mirror logic
```

**Note**: Algorithm 2 is checked FIRST. If it finds a valid CHOCH, Algorithm 1 is skipped.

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
