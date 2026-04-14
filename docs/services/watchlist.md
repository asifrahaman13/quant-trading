# Watchlist Service

The Watchlist Service monitors symbols for trading opportunities by detecting patterns (CHOCH, FVGs, Order Blocks, Volume Rejection, Volume Profile) and publishing them to Redis for the Execution Service.

## Overview

The Watchlist Service acts as the pattern detection layer in the trading pipeline:

1. **Subscribes** to direction and liquidation data from Redis
2. **Analyzes** price action for patterns on multiple timeframes
3. **Publishes** valid trading setups to Redis for execution

## Pattern Types

The service detects multiple pattern types, each with configurable priority:

| Pattern | Priority | Entry Type | Description |
|---------|----------|------------|-------------|
| Volume Rejection | 1 | `direct_entry` | High volume rejection at key levels |
| FVG | 2 | `direct_entry` | Fair Value Gaps (imbalances) |
| Structure Break | 3 | `entry_on_choch` | Standard CHOCH via structure break |
| Liquidity Sweep | 4 | `direct_entry` | Price sweeps liquidity then reverses |
| Volume Profile | 5 | `entry_on_choch` | CHOCH based on HVN breakout |

Supported entry types:
- `direct_entry`: enter immediately (market order), no POI gating, no LTF CHOCH confirmation
- `price_reached`: wait until current price enters the watchlist POI zone, then enter immediately (market order), no LTF CHOCH confirmation
- `entry_on_choch`: wait for LTF CHOCH confirmation (entry after LTF CHOCH + BOS-overlaps-POI gating)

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
  strategy_execution:
    # CHOCH Detection
    choch_enabled: true
    choch_timeframe: "5m"
    choch_swing_lookback: 10
    
    # CHOCH Algorithm 1: Structure Break
    # Detects break of external level between same-type swings
    
    # CHOCH Algorithm 2: Liquidity Sweep (priority - checked first)
    choch_exhaustion_enabled: true
    choch_liquidity_sweep_min_wick_pct: 0.40
    
    # Pattern configurations
    patterns:
      # Volume Rejection - highest priority
      volume_rejection:
        name: volume_rejection
        priority: 1
        entry_type: direct_entry
        max_age_candles: 20
        rejection_volume_mult: 2.0
        rejection_min_wick_pct: 0.30
        confirmation_volume_mult: 1.5
        confirmation_min_body_pct: 0.65
        confirmation_lookback: 20
        volume_avg_period: 20
      
      # Fair Value Gap
      fvg:
        name: fvg
        priority: 2
        entry_type: direct_entry
        max_age_candles: 10
        max_age_after_last_bos_candles: 100
        impulse_volume_mult: 1.3
        volume_avg_period: 20
        max_wick_pct: 0.35
        entry_level_pct: 0.60
        min_gap_atr_pct: 0.10
      
      # Structure Break CHOCH
      structure_break:
        name: structure_break
        priority: 3
        entry_type: entry_on_choch
        max_age_candles: 400
        max_age_after_bos: 100  # NEW: Max candles after BOS for CHOCH break
      
      # Liquidity Sweep
      liquidity_sweep:
        name: liquidity_sweep
        priority: 4
        entry_type: direct_entry
        max_age_candles: 20
        max_age_after_bos: 50
      
      # Volume Profile CHOCH
      volume_profile:
        name: volume_profile
        priority: 5
        entry_type: entry_on_choch
        max_age_candles: 400
        max_age_after_bos: 100
        enabled: true
        num_levels: 500
        hvn_min_volume_pct: 0.015
        min_node_levels: 2
        min_hvns: 1
        hvn_breakout_pct: 0.001
```

## Age Validation Settings

### `max_age_candles`
Maximum age of the pattern from the current candle. If the pattern occurred more than this many candles ago, it's considered stale.

### `max_age_after_bos` (NEW in v1.5.0)
Maximum candles AFTER the latest BOS the CHOCH break can occur. This ensures the CHOCH break happens within a reasonable time after the last BOS, preventing stale patterns with degraded risk/reward ratios.

**Example:** If `max_age_after_bos: 100` and the last BOS was at candle index 1800, the CHOCH break must occur before candle index 1900.

### `max_age_after_last_bos_candles`
For FVG and Order Block patterns, limits how many candles AFTER the latest BOS the pattern can form.

## CHOCH Detection

The service uses the correct CHOCH detection algorithm based on **external levels**.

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

### Algorithm: External Level Detection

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

## Volume Profile CHOCH Detection

Detects CHOCH based on High Volume Node (HVN) breakout:

1. **Build Volume Profile** from BOS structure (start to last BOS)
2. **Identify HVN clusters** - areas with concentrated volume
3. **Detect CHOCH** when price breaks above/below the most recent HVN

### Configuration

```yaml
volume_profile:
  num_levels: 500           # Price levels for VP calculation
  hvn_min_volume_pct: 0.015 # Min volume % for HVN (1.5%)
  min_node_levels: 2        # Min consecutive levels for a node
  min_hvns: 1               # Min HVNs required
  hvn_breakout_pct: 0.001   # Breakout confirmation (0.1%)
```

## Volume Rejection Detection

Detects high-volume rejection patterns at key levels:

1. **Rejection Candle**: High volume (2x+ average) with significant wick (30%+)
2. **Confirmation Candle**: Follow-through candle with strong body (65%+)

### Configuration

```yaml
volume_rejection:
  rejection_volume_mult: 2.0      # 2x average volume
  rejection_min_wick_pct: 0.30    # 30% wick
  confirmation_volume_mult: 1.5   # 1.5x average volume
  confirmation_min_body_pct: 0.65 # 65% body
  confirmation_lookback: 20       # Max candles to find confirmation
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

**ATR-Based Zone Selection**: Order Block zones use dynamic boundaries based on ATR:
- If candle range > ATR × multiplier: Use body (Open/Close)
- Otherwise: Use full range (High/Low)

## Redis Data Structure

Published watchlist entries include all detected patterns:

```json
{
  "symbol": "PENGUUSDT",
  "direction": "short",
  "market_structure": "bearish",
  "zone": {
    "low": 0.007342,
    "high": 0.007441,
    "type": "resistance",
    "zone_idx": 1
  },
  "choch": {
    "has_choch": true,
    "break_price": 0.0394,
    "swing_price": 0.04254,
    "poi_zone": { ... },
    "bos_levels": [ ... ],
    "internal_levels": [ ... ],
    "pattern_name": "structure_break",
    "entry_type": "entry_on_choch",
    "max_age_candles": 400
  },
  "volume_profile": {
    "has_choch": true,
    "poc": 0.006694,
    "vah": 0.006808,
    "val": 0.006317,
    "hvns": [ ... ],
    "broken_hvn": { ... }
  },
  "volume_rejection": {
    "direction": "bearish",
    "rejection_candle_idx": 1850,
    "confirmation_candle_idx": 1855,
    "entry_price": 0.006820,
    "stop_loss": 0.007012
  },
  "fvgs": [ ... ],
  "order_blocks": [ ... ],
  "timestamp": "2026-04-12T09:35:36+05:30",
  "expires_at": "2026-04-13T01:35:36+05:30"
}
```

## Candle Age Display

The watchlist summary table displays the **age** of each pattern (candles from end), not the raw candle index. This makes it easy to identify fresh patterns at a glance.

| Pattern Type | Age Calculation |
|--------------|-----------------|
| CHOCH (Structure Break, Liquidity Sweep) | `CandleCount - 1 - BreakCandleIdx` |
| Volume Profile | `TotalCandles - 1 - BreakCandleIdx` |
| Volume Rejection | `TotalCandles - 1 - ConfirmationCandleIdx` |
| FVG, Order Block | Uses CHOCH age if available |

## Running the Service

```bash
make watchlist
# or
go run ./cmd/service_watchlist --config ./configs/swing/service_watchlist.yaml
```

## Integration

The Watchlist Service integrates with:
- **Direction Service**: Receives market bias
- **Liquidation Service**: Receives liquidation zones for targets
- **Execution Service**: Publishes setups for trade execution

## Related Documentation

- [CHOCH Algorithm](../algorithms/choch.md)
- [Volume Profile Algorithm](../algorithms/volume-profile.md)
- [Volume Rejection Algorithm](../algorithms/volume-rejection.md)
- [FVG Algorithm](../algorithms/fvg.md)
- [Redis Data Samples](./redis-data-samples.md)
