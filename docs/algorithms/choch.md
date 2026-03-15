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
Step 4: Take the LAST valid BOS (within liquidity_sweep_max_age_candles from present)
Step 5: Find sweep candle AFTER the BOS that:
        - Has HIGH ABOVE the BOS candle's HIGH (wick swept above)
        - CLOSES BELOW the BOS candle's HIGH (rejected back down)
        - HIGH penetrates the HTF liquidation zone (>= zone_low)
        - Has significant upper wick (>= min_wick_pct, default 20%)
        - Is the HIGHEST point from BOS to current candle
```

### Bullish Liquidity Sweep

```text
Step 1: Find the HIGHEST point in the analysis window
Step 2: Find the first swing LOW after that highest point
Step 3: Keep finding ALL BOS (candle CLOSES below swing low)
Step 4: Take the LAST valid BOS (within liquidity_sweep_max_age_candles from present)
Step 5: Find sweep candle AFTER the BOS that:
        - Has LOW BELOW the BOS candle's LOW (wick swept below)
        - CLOSES ABOVE the BOS candle's LOW (rejected back up)
        - LOW penetrates the HTF liquidation zone (<= zone_high)
        - Has significant lower wick (>= min_wick_pct, default 20%)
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
                                         - Wick >= 20%
                                         - Be highest point
```

### POI Zone

For Liquidity Sweep, the **POI zone is the sweep candle itself** (its full range from low to high).

---

## Algorithm 1: Structure Break (Fallback)

This algorithm detects CHOCH when price breaks the internal level between the last two BOS candles.

### Key Principle: Internal Level Detection

```text
IMPORTANT: The internal level is found BETWEEN the last two BOS candles,
EXCLUDING the BOS candles themselves.

For Bearish CHOCH:
1. Find the last two BOS (Break of Structure) levels
2. Find the INTERNAL LOW - lowest low BETWEEN the two BOS candles (excluding them)
3. If any candle CLOSES below this internal low → CHOCH confirmed

For Bullish CHOCH:
1. Find the last two BOS (Break of Structure) levels
2. Find the INTERNAL HIGH - highest high BETWEEN the two BOS candles (excluding them)
3. If any candle CLOSES above this internal high → CHOCH confirmed
```

### For Bearish Market (HTF Direction) - Looking for Bearish CHOCH

```text
Step 1: Find LOWEST point in analysis window
Step 2: Find swing HIGHs after lowest point (monotonically increasing)
Step 3: Find ALL BOS (candle CLOSES above swing high, extends to highest high)
Step 4: Take the LAST TWO BOS
Step 5: Find internal LOW BETWEEN the two BOS candles (EXCLUDING the BOS candles)
Step 6: Check if any candle AFTER last BOS CLOSES below internal low
        - YES → CHOCH confirmed (if within choch_max_age_candles from present)
        - NO → No CHOCH
```

### For Bullish Market (HTF Direction) - Looking for Bullish CHOCH

```text
Step 1: Find HIGHEST point in analysis window
Step 2: Find swing LOWs after highest point (monotonically decreasing)
Step 3: Find ALL BOS (candle CLOSES below swing low, extends to lowest low)
Step 4: Take the LAST TWO BOS
Step 5: Find internal HIGH BETWEEN the two BOS candles (EXCLUDING the BOS candles)
Step 6: Check if any candle AFTER last BOS CLOSES above internal high
        - YES → CHOCH confirmed (if within choch_max_age_candles from present)
        - NO → No CHOCH
```

### Visual Example (Bearish Structure Break)

```text
                Prior BOS          Last BOS
                   ▲                  ▲
                  /│\                /│\
                 / │ \              / │ \
                /  │  \            /  │  \
               /   │   \          /   │   \
              /    │    \        /    │    \
             /     │     \______/     │     \
            /      │      ↑          │      \
           /       │   Internal      │       \
          /        │   LOW here      │        \
         /         │   (EXCLUDING    │         \
        /          │   BOS candles)  │          \
       /           │                 │           \
      ▼            │                 │            ▼
   Lowest          │                 │         CHOCH Break
   Point           │                 │         (CLOSE < internal low)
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

## Age Validation Settings

All ages are measured in candles (typically 5m timeframe).

| Parameter | Description | Default |
|-----------|-------------|---------|
| `choch_max_age_candles` | CHOCH Structure Break: Max candles from current candle to breaking candle | 5 |
| `liquidity_sweep_min_age_candles` | Liquidity Sweep: Min candles from current candle to sweep candle | 3 |
| `liquidity_sweep_max_age_candles` | Liquidity Sweep: Max candles from current candle to sweep candle | 10 |
| `fvg_max_age_after_choch_candles` | FVG: Max candles AFTER the CHOCH breaking candle (before is fine) | 5 |
| `fvg_max_age_candles` | FVG: Max candles from CURRENT candle (absolute limit) | 5 |
| `order_block_max_age_after_choch_candles` | Order Block: Max candles AFTER the CHOCH breaking candle (before is fine) | 5 |
| `order_block_max_age_candles` | Order Block: Max candles from CURRENT candle (absolute limit) | 5 |

### Age Validation Logic

- **CHOCH Structure Break**: Breaking candle must be within `choch_max_age_candles` from current candle
- **Liquidity Sweep**: Sweep candle must be between `liquidity_sweep_min_age_candles` and `liquidity_sweep_max_age_candles` from current candle (range-bound)
- **FVG**: Must pass BOTH checks:
  1. If after CHOCH break: within `fvg_max_age_after_choch_candles` candles after break
  2. Absolute: within `fvg_max_age_candles` candles from current candle
- **Order Block**: Must pass BOTH checks:
  1. If after CHOCH break: within `order_block_max_age_after_choch_candles` candles after break
  2. Absolute: within `order_block_max_age_candles` candles from current candle

### Liquidity Sweep Range-Bound Validation

```text
IMPORTANT: Liquidity sweep must be range-bound (between min and max age).

Why minimum age (default 3 candles)?
- The sweep candle should be the EXTREME point (highest/lowest after BOS)
- If the sweep is too recent (< 3 candles), we cannot confirm it "holds"
- A sweep that doesn't hold (price continues beyond) is a FALSE signal
- This is a SAFETY MECHANISM to avoid entering on sweeps that fail

Why maximum age (default 10 candles)?
- Ensures the sweep is recent and relevant to current price action
- Old sweeps may no longer be valid market structure
- Keeps the pattern detection focused on actionable setups

Example (Bearish):
- Sweep at candle -2 (2 candles ago): REJECTED - too recent, might not hold
- Sweep at candle -5 (5 candles ago): VALID - within range, confirmed to hold
- Sweep at candle -15 (15 candles ago): REJECTED - too old, may be stale
```

---

## Configuration Parameters

| Parameter | Description | Default |
|-----------|-------------|---------|
| `choch_timeframe` | Timeframe for CHOCH detection | "5m" |
| `choch_swing_lookback` | Lookback period for swing point validation | 10 |
| `choch_max_age_candles` | Maximum age of CHOCH break (from current candle) | 5 |
| `liquidity_sweep_min_age_candles` | Minimum age of liquidity sweep (from current candle) | 3 |
| `liquidity_sweep_max_age_candles` | Maximum age of liquidity sweep (from current candle) | 10 |
| `fvg_max_age_after_choch_candles` | FVG: Max candles after CHOCH break | 5 |
| `fvg_max_age_candles` | FVG: Max candles from current candle | 5 |
| `order_block_max_age_after_choch_candles` | Order Block: Max candles after CHOCH break | 5 |
| `order_block_max_age_candles` | Order Block: Max candles from current candle | 5 |
| `choch_require_liquidation_zone_touch` | Require extreme point to touch HTF zone | true |
| `choch_exhaustion_enabled` | Enable Algorithm 2 (Liquidity Sweep) | true |
| `choch_liquidity_sweep_min_wick_pct` | Minimum wick % for liquidity sweep | 0.20 (20%) |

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
