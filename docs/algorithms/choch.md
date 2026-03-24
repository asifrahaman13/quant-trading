# CHOCH Algorithm (Market Structure Detection)

**Note**: This CHOCH algorithm is used by both the **Watchlist Service** (HTF) and **Execution Service** (LTF). It implements market structure analysis using **two algorithms** that run in priority order.

---

## Overview

CHOCH (Change of Character) detection uses **two algorithms**:

1. **Algorithm 2: Liquidity Sweep** (Priority - checked first)
2. **Algorithm 1: Structure Break** (Fallback)

If Algorithm 2 detects a valid CHOCH, Algorithm 1 is skipped.

---

## Algorithm 1: Structure Break (Primary for Execution)

This algorithm detects CHOCH when price breaks the internal level between the last two BOS candles.

### Simplified BOS Chain Building

The algorithm builds a BOS (Break of Structure) chain starting from an extreme point:

```text
Step 1: Find the EXTREME point (highest HIGH for bearish chain, lowest LOW for bullish chain)
        → This becomes B1 (first BOS)

Step 2: Find candles that CLOSE beyond B1's level
        → For bearish chain: candle CLOSES below B1's HIGH
        → For bullish chain: candle CLOSES above B1's LOW

Step 3: Extend the BOS while candles continue making new extremes (wicks count)

Step 4: Validate the extended BOS point is a valid SWING (using swing_lookback)
        → If not a valid swing, skip and continue searching

Step 5: Repeat to build chain: B1 → B2 → B3 → ...

Step 6: Calculate INTERNAL LEVELS between consecutive BOS pairs
        → For bearish chain: highest HIGH between BOS candles
        → For bullish chain: lowest LOW between BOS candles

Step 7: CHOCH detected when candle CLOSES beyond the internal level
```

### Key Principle: BOS Level to Break

```text
IMPORTANT: The level to break for the NEXT BOS is the EXTREME of the CURRENT BOS.

For Bearish BOS Chain (building lower lows for Bullish CHOCH):
- B1 = Highest point (the HIGH)
- Level to break for B2 = B1's HIGH (not B1's low!)
- When candle CLOSES below B1's HIGH → potential B2
- Extend B2 while candles make lower lows
- Validate B2 is a valid swing low
- Level to break for B3 = B2's extended LOW
- Continue...

For Bullish BOS Chain (building higher highs for Bearish CHOCH):
- B1 = Lowest point (the LOW)
- Level to break for B2 = B1's LOW (not B1's high!)
- When candle CLOSES above B1's LOW → potential B2
- Extend B2 while candles make higher highs
- Validate B2 is a valid swing high
- Level to break for B3 = B2's extended HIGH
- Continue...
```

### Swing Validation for BOS

Each BOS point must be a valid swing point:

```text
A valid swing requires `swing_lookback` candles on EACH side where:
- Swing Low: The low is LOWER than all neighbors within lookback
- Swing High: The high is HIGHER than all neighbors within lookback

Configuration:
- Watchlist Service: choch_swing_lookback (default: 5)
- Execution Service: choch_swing_lookback (default: 3)
```

### For Bullish Market (HTF Direction) - Looking for Bullish CHOCH

```text
Step 1: Find HIGHEST point in analysis window → B1
Step 2: Find candles that CLOSE below B1's HIGH
Step 3: Extend while making lower lows, validate as swing low
Step 4: Build BOS chain: B1 → B2 → B3 → ...
Step 5: Find internal HIGH BETWEEN the last two BOS candles (EXCLUDING the BOS candles)
Step 6: Check if any candle AFTER last BOS CLOSES above internal high
        - YES → CHOCH confirmed (if within choch_max_age_candles from present)
        - NO → No CHOCH
```

### For Bearish Market (HTF Direction) - Looking for Bearish CHOCH

```text
Step 1: Find LOWEST point in analysis window → B1
Step 2: Find candles that CLOSE above B1's LOW
Step 3: Extend while making higher highs, validate as swing high
Step 4: Build BOS chain: B1 → B2 → B3 → ...
Step 5: Find internal LOW BETWEEN the last two BOS candles (EXCLUDING the BOS candles)
Step 6: Check if any candle AFTER last BOS CLOSES below internal low
        - YES → CHOCH confirmed (if within choch_max_age_candles from present)
        - NO → No CHOCH
```

### Visual Example (Bullish CHOCH - Bearish BOS Chain)

```text
    B1 (Highest Point)
       ▲
      /│\
     / │ \
    /  │  \
   /   │   \
  /    │    \
 /     │     \_____ Candle CLOSES below B1's HIGH
       │           \
       │            \
       │             ▼ B2 (extended low, validated as swing)
       │            /
       │           /
       │    ______/  ← Internal HIGH (between B1 and B2)
       │   /
       │  /
       │ /
       │/
       ▼ B3 (extended low, validated as swing)
      /
     /
    /_____ Candle CLOSES above Internal HIGH
           = CHOCH! → Bullish reversal
```

---

## Algorithm 2: Liquidity Sweep (Priority)

This algorithm detects when price sweeps liquidity above/below a BOS level and rejects with a significant wick.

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

### POI Zone

For Liquidity Sweep, the **POI zone is the sweep candle itself** (its full range from low to high).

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

## Execution Service CHOCH

The Execution Service uses the same Algorithm 1 (Structure Break) but with different parameters:

### Starting Point

Instead of finding the extreme point in the analysis window, the Execution Service starts from the **HTF CHOCH break candle timestamp**:

```text
1. Get the CHOCH break timestamp from Watchlist data (POIZone.EndTimestamp)
2. Find the LTF candle at/after that timestamp
3. From that candle, find the extreme point (highest/lowest)
4. Build BOS chain from there
5. Detect CHOCH on LTF
```

### Configuration Differences

| Parameter | Watchlist (HTF) | Execution (LTF) |
|-----------|-----------------|-----------------|
| `choch_swing_lookback` | 5-7 | 3 |
| `choch_max_age_candles` | 5 | 50 |
| `ltf_candles` | N/A | 100 |

---

## Age Validation Settings

All ages are measured in candles.

| Parameter | Description | Default |
|-----------|-------------|---------|
| `choch_max_age_candles` | CHOCH Structure Break: Max candles from current candle to breaking candle | 5 (watchlist), 50 (execution) |
| `liquidity_sweep_min_age_candles` | Liquidity Sweep: Min candles from current candle to sweep candle | 3 |
| `liquidity_sweep_max_age_candles` | Liquidity Sweep: Max candles from current candle to sweep candle | 10 |

---

## Configuration Parameters

| Parameter | Description | Default |
|-----------|-------------|---------|
| `choch_timeframe` | Timeframe for CHOCH detection | "5m" |
| `choch_swing_lookback` | Lookback period for swing point validation | 5 (watchlist), 3 (execution) |
| `choch_max_age_candles` | Maximum age of CHOCH break (from current candle) | 5 (watchlist), 50 (execution) |
| `liquidity_sweep_min_age_candles` | Minimum age of liquidity sweep (from current candle) | 3 |
| `liquidity_sweep_max_age_candles` | Maximum age of liquidity sweep (from current candle) | 10 |
| `choch_require_liquidation_zone_touch` | Require extreme point to touch HTF zone | true |
| `choch_exhaustion_enabled` | Enable Algorithm 2 (Liquidity Sweep) | true |
| `choch_liquidity_sweep_min_wick_pct` | Minimum wick % for liquidity sweep | 0.20 (20%) |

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
result.BOSLevels = []BOSLevel{...}        // All BOS in the chain
result.InternalLevels = []InternalLevel{...}  // Internal levels between BOS pairs
```

---

## Related Documentation

- [Swing Points](./swing-points.md)
- [Market Structure](./market-structure.md)
- [BOS Algorithm](./bos.md)
- [FVG Algorithm](./fvg.md)
- [Order Block Algorithm](./orderblock.md)
- [Entry, SL, TP](../trading/entry-sl-tp.md)
