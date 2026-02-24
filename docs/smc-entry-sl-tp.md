# Entry, Stop Loss, and Take Profit

## Overview

The system uses **limit orders** for precise entry at optimal price levels, with **structural stop losses** placed at valid swing points and **take profits** at HTF liquidity targets. This ensures:

1. **Optimal Entry**: Enter at discount (longs) or premium (shorts) within institutional zones
2. **Structural Protection**: SL is behind a meaningful swing point
3. **Tight Risk**: Uses the nearest valid swing, not distant extreme swings
4. **No Fallbacks**: If no valid entry/SL exists, the pattern is rejected

---

## Entry Price Calculation

### Entry Price Rules by Entry Type

| Entry Type | Direction | Entry Formula | Order Type |
|------------|-----------|---------------|------------|
| **FVG** | Long | GapBottom + (GapTop - GapBottom) × EntryLevelPct | Limit Buy |
| **FVG** | Short | GapBottom + (GapTop - GapBottom) × EntryLevelPct | Limit Sell |
| **Order Block** | Long | OB.Low + (OB.High - OB.Low) × EntryLevelPct | Limit Buy |
| **Order Block** | Short | OB.Low + (OB.High - OB.Low) × EntryLevelPct | Limit Sell |
| **CHOCH Direct** | Long | Current market price (immediate entry) | Market Buy |
| **CHOCH Direct** | Short | Current market price (immediate entry) | Market Sell |
| **Aggressive FVG** | Long | GapBottom + (GapTop - GapBottom) × EntryLevelPct | Limit Buy |
| **Aggressive FVG** | Short | GapBottom + (GapTop - GapBottom) × EntryLevelPct | Limit Sell |

**Key Principle**: Entry price must be within the optimal zone:
- **Long trades**: Entry must be ≤ Zone High (buying at discount)
- **Short trades**: Entry must be ≥ Zone Low (selling at premium)

### FVG Entry Price Algorithm

```go
// Calculate entry price at configured percentage into the FVG gap
// Default: 60% mitigation (configurable via fvg_entry_level_pct)
func calculateFVGEntryPrice(fvg FVGZone, entryLevelPct float64) float64 {
    gapSize := fvg.GapTop - fvg.GapBottom
    return fvg.GapBottom + (gapSize * entryLevelPct)
}

// Example: 60% into FVG
// GapBottom: 100.00, GapTop: 100.10
// Entry = 100.00 + (0.10 × 0.60) = 100.06
```

### Order Block Entry Price Algorithm

```go
// Calculate entry price at configured percentage into the Order Block body
// Default: 50% mitigation (configurable via orderblock_entry_level_pct)
func calculateOBEntryPrice(ob OrderBlock, entryLevelPct float64) float64 {
    obRange := ob.High - ob.Low
    return ob.Low + (obRange * entryLevelPct)
}

// Example: 50% into Order Block
// OB.Low: 99.90, OB.High: 100.00
// Entry = 99.90 + (0.10 × 0.50) = 99.95
```

### CHOCH Direct Entry Algorithm

```go
// CHOCH Direct Entry uses market order at current price
// Entry is immediate when CHOCH break is detected
func calculateCHOCHDirectEntry(currentPrice float64) float64 {
    return currentPrice  // No limit order - enter at market
}

// Note: CHOCH Direct Entry is only used when:
// 1. choch_as_direct_entry: true in config
// 2. No FVG or Order Block patterns are available
// 3. CHOCH break is recent (within max_age_candles)
```

### Entry Price Validation

Before placing any limit order, the entry price must pass validation:

```go
// Validate entry price is within optimal zone
func validateEntryPrice(direction string, entryPrice, zoneLow, zoneHigh float64) bool {
    switch direction {
    case "long":
        // Long: Entry must be at or below zone high (buying at discount)
        if entryPrice > zoneHigh {
            return false  // REJECT - Entry above zone, not in discount area
        }
    case "short":
        // Short: Entry must be at or above zone low (selling at premium)
        if entryPrice < zoneLow {
            return false  // REJECT - Entry below zone, not in premium area
        }
    }
    return true
}
```

| Direction | Validation Rule | Rationale |
|-----------|-----------------|-----------|
| **Long (Bullish)** | Entry price ≤ Zone High | Buy at discount - within or below the zone |
| **Short (Bearish)** | Entry price ≥ Zone Low | Sell at premium - within or above the zone |

---

## Stop Loss Placement

All entry types follow the same principle: **SL at the latest valid swing point before the pattern**.

### Stop Loss Rules by Entry Type

| Entry Type | Direction | SL Location | Validation |
|------------|-----------|-------------|------------|
| **FVG** | Long | Latest swing LOW before FVG candle | Must be < entry price |
| **FVG** | Short | Latest swing HIGH before FVG candle | Must be > entry price |
| **Order Block** | Long | Latest swing LOW before OB candle | Must be < entry price |
| **Order Block** | Short | Latest swing HIGH before OB candle | Must be > entry price |
| **CHOCH Direct** | Long | Latest swing LOW before break candle | Must be < break price |
| **CHOCH Direct** | Short | Latest swing HIGH before break candle | Must be > break price |

**Key Principle**: The swing point must be on the correct side of the entry price:
- **Long trades**: SL swing must be **BELOW** entry (protecting downside)
- **Short trades**: SL swing must be **ABOVE** entry (protecting upside)

### Stop Loss Algorithm

```go
// For Long (Bullish) trades:
// Find latest swing LOW that is BELOW entry price
func findLatestValidSwingLowForSL(candles, beforeIdx, lookback, entryPrice) (SwingPoint, bool) {
    for i := beforeIdx; i >= lookback; i-- {
        if IsSwingLow(candles, i, lookback) {
            swingPrice := candles[i].Low
            // Validate: swing low must be BELOW entry price
            if swingPrice < entryPrice {
                return SwingPoint{Index: i, Price: swingPrice}, true
            }
        }
    }
    return SwingPoint{}, false  // No valid swing found - reject pattern
}

// For Short (Bearish) trades:
// Find latest swing HIGH that is ABOVE entry price
func findLatestValidSwingHighForSL(candles, beforeIdx, lookback, entryPrice) (SwingPoint, bool) {
    for i := beforeIdx; i >= lookback; i-- {
        if IsSwingHigh(candles, i, lookback) {
            swingPrice := candles[i].High
            // Validate: swing high must be ABOVE entry price
            if swingPrice > entryPrice {
                return SwingPoint{Index: i, Price: swingPrice}, true
            }
        }
    }
    return SwingPoint{}, false  // No valid swing found - reject pattern
}
```

### Stop Loss Buffer

A configurable buffer is applied to the swing price to prevent stop hunting:

```yaml
# configs/service_execution.yaml
sl_buffer_percent: 0.002  # 0.2% buffer
```

**Final SL Calculation:**
- **Long**: `SL = SwingLow × (1 - sl_buffer_percent)`
- **Short**: `SL = SwingHigh × (1 + sl_buffer_percent)`

---

## Visual Examples

### FVG Entry - Long Trade

```
                                    Entry Price (60% into FVG)
                                         │
    ┌─────────────────────────────────────┼─────────────────────┐
    │                                     │                     │
    │         [FVG Zone]                  ●                     │
    │                                     │                     │
    └─────────────────────────────────────┼─────────────────────┘
                                          │
                                          │
              [Swing Low] ← SL placed here (must be BELOW entry)
                   │
                   ▼
              SL = SwingLow × (1 - buffer)
```

### Order Block Entry - Short Trade

```
              SL = SwingHigh × (1 + buffer)
                   ▲
                   │
              [Swing High] ← SL placed here (must be ABOVE entry)
                                          │
                                          │
    ┌─────────────────────────────────────┼─────────────────────┐
    │                                     │                     │
    │         [Order Block]               ●                     │
    │                                     │                     │
    └─────────────────────────────────────┼─────────────────────┘
                                          │
                                    Entry Price (50% into OB)
```

### CHOCH Direct Entry - Long Trade

```
                                    Break Price (entry at market)
                                         │
    ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─┼─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─
                                         │  Broken Level
                                         │
                                         │
              [Swing Low] ← SL placed here (must be BELOW break price)
                   │
                   ▼
              SL = SwingLow × (1 - buffer)
```

---

## Pattern Rejection

If no valid swing point is found, the pattern is **rejected** (no fallbacks):

```go
// FVG Entry
slPrice := slCalculator.Calculate(fvg, direction, entryPrice, buffer)
if slPrice == 0 {
    continue  // Reject FVG - no valid swing for SL
}

// Order Block Entry
swing, found := findLatestValidSwingLowForSL(candles, ob.StartIdx-1, lookback, entryPrice)
if !found {
    continue  // Reject Order Block - no valid swing for SL
}

// CHOCH Direct Entry
if chochResult.LatestSwingPrice == 0 {
    return nil  // Reject CHOCH - no valid swing for SL
}
```

---

## Take Profit Placement

Take profit is set at **HTF liquidity targets** (swing highs/lows from 4H timeframe):

| Direction | TP Target | Description |
|-----------|-----------|-------------|
| **Long** | Nearest swing HIGH above entry | Sell-side liquidity |
| **Short** | Nearest swing LOW below entry | Buy-side liquidity |

### TP Calculation Flow

```
1. Liquidation Service generates liquidity targets from 4H swing points
2. For LONG trades: TP = nearest swing HIGH above entry (sell-side liquidity)
3. For SHORT trades: TP = nearest swing LOW below entry (buy-side liquidity)
4. Validate R:R meets minimum threshold (default: 3.0)
5. If no valid target found and allow_no_liquidity_target=true:
   → Use default R:R multiple (default_tp_risk_reward_multiple: 3.0)
6. Otherwise skip trade
```

### TP Configuration

```yaml
# configs/service_execution.yaml
risk_management:
  min_risk_reward_ratio: 3.0              # Minimum R:R required
  max_tp_distance_pct: 20.0               # Maximum TP distance
  allow_no_liquidity_target: true         # Allow trades without HTF target
  default_tp_risk_reward_multiple: 3.0    # Default R:R when no target found
```

---

## Risk:Reward Validation

Trades are only executed if R:R meets the minimum threshold:

```go
riskReward = tpDistance / slDistance

if riskReward < minRiskRewardRatio {
    return skip  // Trade rejected: R:R too low
}
```

---

## Configuration Summary

```yaml
# configs/service_execution.yaml
strategy:
  smart_money_execution:
    # Entry Settings
    fvg_entry_level_pct: 0.60           # 60% into FVG gap
    orderblock_entry_level_pct: 0.50    # 50% into Order Block body
    fvg_selection_strategy: "first"     # "first" or "last" FVG
    
    # Aggressive Entry Settings
    aggressive_entry_enabled: true
    aggressive_entry_level_pct: 0.50    # 50% into aggressive FVG
    aggressive_selection_strategy: "first"
    
    # CHOCH Direct Entry Settings
    choch_as_direct_entry: false        # Enable market order on CHOCH break
    choch_only_direct_entry: false      # Skip FVG/OB, only use CHOCH direct
    
    # Stop Loss Settings
    sl_type: "behind_candle"            # Use pattern-specific SL
    sl_buffer_percent: 0.002            # 0.2% buffer beyond swing
    
    # Swing Detection for SL
    choch_swing_lookback: 5             # Candles on each side for swing detection

risk_management:
    # SL Distance Limits
    max_sl_distance_pct: 7.0            # Skip trades with SL > 7%
    min_sl_distance_pct: 0.2            # Skip noise trades with SL < 0.2%
    
    # TP Settings
    min_risk_reward_ratio: 3.0          # Minimum R:R required
    max_tp_distance_pct: 20.0           # Maximum TP distance
    allow_no_liquidity_target: true     # Allow default R:R based TP
    default_tp_risk_reward_multiple: 3.0  # Default R:R when no HTF target
```

---

## Order Lifecycle

```
1. Pattern Detection
   └── CHOCH confirmed → FVG/OB detected → Entry calculated

2. Validation
   ├── Entry price within optimal zone (premium/discount)
   ├── Valid swing point found for SL
   ├── Liquidity target found for TP
   └── R:R meets minimum threshold

3. Order Placement
   ├── Limit order at entry price
   ├── SL order behind swing point
   └── TP order at liquidity target

4. Order Management
   ├── Monitor for fill
   ├── Trailing SL (if enabled)
   └── Partial TP (if configured)
```

---

## Related Documentation

- [SMC Overview](./smc-overview.md)
- [Risk Management](./smc-risk-management.md)
- [Configuration](./smc-configuration.md)
- [CHOCH Algorithm](./smc-choch-algorithm.md)
