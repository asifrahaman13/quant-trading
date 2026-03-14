# CHOCH Algorithm (SMC Detection)

**Note**: This CHOCH algorithm is used by the Watchlist Service on the LTF timeframe. It implements Smart Money Concepts (SMC) using **two algorithms** that run in priority order.

---

## Overview

CHOCH (Change of Character) detection uses **two algorithms**:

1. **Algorithm 2: Liquidity Sweep** (Priority - checked first)
2. **Algorithm 1: Structure Break** (Fallback)

If Algorithm 2 detects a valid CHOCH, Algorithm 1 is skipped.

---

## Algorithm 2: Liquidity Sweep (Priority)

This algorithm detects when price sweeps liquidity above/below a BOS (Break of Structure) level and rejects with a significant wick.

### Bearish Liquidity Sweep

```text
Step 1: Find the LOWEST point in the analysis window
Step 2: Find the first swing HIGH after that lowest point
Step 3: Keep finding ALL BOS (candle CLOSES above swing high)
Step 4: Take the LAST valid BOS (within max_age_candles)
Step 5: Find sweep candle AFTER the BOS that:
        - Has HIGH ABOVE the BOS candle's HIGH (wick swept above)
        - CLOSES BELOW the BOS candle's HIGH (rejected back down)
        - HIGH penetrates the HTF liquidation zone (>= zone_low)
        - Has significant upper wick (>= min_wick_pct, default 40%)
        - Is the HIGHEST point from BOS to current candle
```

### Bullish Liquidity Sweep

```text
Step 1: Find the HIGHEST point in the analysis window
Step 2: Find the first swing LOW after that highest point
Step 3: Keep finding ALL BOS (candle CLOSES below swing low)
Step 4: Take the LAST valid BOS (within max_age_candles)
Step 5: Find sweep candle AFTER the BOS that:
        - Has LOW BELOW the BOS candle's LOW (wick swept below)
        - CLOSES ABOVE the BOS candle's LOW (rejected back up)
        - LOW penetrates the HTF liquidation zone (<= zone_high)
        - Has significant lower wick (>= min_wick_pct, default 40%)
        - Is the LOWEST point from BOS to current candle
```

### Visual Example (Bearish)

```text
                                    Sweep Candle
                                    (highest point)
                                         |
                                    ─────┼───── HTF Zone
                                    │    │    │
                    BOS Candle      │    ▲    │
                    (closes above)  │   /│\   │
                       ▲            │  / │ \  │
                      /│\           │ /  │  \ │
                     / │ \          │/   │   \│
        Swing High  /  │  \         ▼    │    ▼
           ▲       /   │   \             │
          /│\     /    │    \            │
         / │ \   /     │     \           │
        /  │  \ /      │      \          │
       /   │   ▼       │       \         │
      /    │           │        \        │
     /     │           │         \       │
    ▼      │           │          ▼      │
  Lowest   │           │                 │
  Point    │           │                 │
           │           │                 │
    ───────┴───────────┴─────────────────┴───────
           Find BOS    Keep finding      Sweep must:
           (close >    ALL BOS, take     - HIGH > BOS HIGH
           swing high) the LAST one      - CLOSE < BOS HIGH
                                         - Touch zone
                                         - Wick >= 40%
                                         - Be highest point
```

### POI Zone

For Liquidity Sweep, the **POI zone is the sweep candle itself** (its full range from low to high).

---

## Algorithm 1: Structure Break (Fallback)

This algorithm detects CHOCH when price breaks the external level between same-type swing points.

### Key Principle

```text
To find the REAL swing low (external low) that matters:
1. Find the extreme swing HIGH
2. Find the PREVIOUS swing HIGH (same type - high to high)
3. The EXTERNAL LOW is the lowest point BETWEEN these two swing highs
4. This external low is what must be broken for CHOCH confirmation

Similarly for bullish CHOCH:
1. Find the extreme swing LOW
2. Find the PREVIOUS swing LOW (same type - low to low)
3. The EXTERNAL HIGH is the highest point BETWEEN these two swing lows
4. This external high is what must be broken for CHOCH confirmation
```

### For Bearish Market (HTF Direction) - Looking for Bearish CHOCH

```text
Step 1: Find LOWEST point in analysis window
Step 2: Find first swing HIGH after lowest point
Step 3: Find candle that CLOSES above swing high (BOS)
Step 4: Keep extending while subsequent candles have higher highs
Step 5: Find internal LOW between swing high and extension end
Step 6: Check if any candle AFTER extension CLOSES below internal low
        - YES → CHOCH confirmed (if within max_age_candles)
        - NO → Move to next swing high, repeat
```

### For Bullish Market (HTF Direction) - Looking for Bullish CHOCH

```text
Step 1: Find HIGHEST point in analysis window
Step 2: Find first swing LOW after highest point
Step 3: Find candle that CLOSES below swing low (BOS)
Step 4: Keep extending while subsequent candles have lower lows
Step 5: Find internal HIGH between swing low and extension end
Step 6: Check if any candle AFTER extension CLOSES above internal high
        - YES → CHOCH confirmed (if within max_age_candles)
        - NO → Move to next swing low, repeat
```

### Zone Touch Validation

For Algorithm 1, the **extreme extension point** (highest for bearish, lowest for bullish) must touch the HTF liquidation zone.

---

## Break Confirmation: Candle Close Required

```text
IMPORTANT: Break must be confirmed by candle CLOSE, not just wick.

A wick touching/penetrating the level is NOT a valid break.
Only when the candle CLOSES beyond the level is CHOCH confirmed.
```

### Why Candle Close?

- **Wicks are noise**: Wicks often represent stop hunts or liquidity grabs
- **Close is commitment**: A close beyond the level shows real institutional commitment
- **Reduces false signals**: Eliminates fake breakouts that immediately reverse

---

## Configuration Parameters

| Parameter | Description | Default |
|-----------|-------------|---------|
| `choch_timeframe` | Timeframe for CHOCH detection | "5m" |
| `choch_swing_lookback` | Lookback period for swing point validation | 10 |
| `choch_max_age_candles` | Maximum age of CHOCH break to be valid | 200 |
| `choch_require_liquidation_zone_touch` | Require extreme point to touch HTF zone | true |
| `choch_exhaustion_enabled` | Enable Algorithm 2 (Liquidity Sweep) | true |
| `choch_liquidity_sweep_min_wick_pct` | Minimum wick % for liquidity sweep | 0.40 (40%) |

**Note**: `choch_analysis_candles` is calculated dynamically based on zone origin.

---

## Dynamic Candle Calculation

The number of candles fetched for CHOCH analysis is **dynamically calculated** based on the origin of the liquidation zone from the HTF data.

### Calculation Formula

```text
Formula: htf_candles_ago × htf_hours × 60 / choch_minutes + buffer

Where:
- htf_candles_ago = OriginCandleIdx (how many HTF candles ago the zone formed)
- htf_hours = HTF timeframe in hours (e.g., 4 for 4h)
- choch_minutes = CHOCH timeframe in minutes (e.g., 5 for 5m)
- buffer = 10 candles (safety margin)

Limits: min=50, max=2000
```

---

## CHOCH Result Data Structure

```go
result.HasCHOCH = true
result.NewStructure = "bearish" / "bullish"
result.ProtectedSwing = extremeSwingPoint.Price  // SL reference
result.SwingIndex = extremeSwingPoint.Index
result.SwingType = "swing_high" / "swing_low" / "lower_high" / "higher_low"
result.BreakPrice = breakCandle.Close
result.BreakCandleIdx = breakIdx
result.POIZoneHigh = poiHigh
result.POIZoneLow = poiLow
```

---

## Related Documentation

- [Swing Points](./swing-points.md)
- [Market Structure](./market-structure.md)
- [FVG Algorithm](./fvg.md)
- [Order Block Algorithm](./orderblock.md)
- [Entry, SL, TP](../trading/entry-sl-tp.md)
