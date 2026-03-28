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

This algorithm detects CHOCH when price breaks a **valid** internal level between BOS candles.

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

Step 7: Validate internal levels (retracement + structure checks)

Step 8: CHOCH detected when candle CLOSES beyond a VALID internal level
```

### Internal Level Validation

**Not all internal levels are valid for CHOCH detection.** An internal level must pass two validation checks:

#### 1. Retracement Validation (50% Rule)

For an internal level to be valid, price must retrace at least 50% into the range between the previous BOS and previous internal level.

```text
For Bearish CHOCH (tracking higher highs, internal = lowest LOW):
┌─────────────────────────────────────────────────────────────────┐
│  B2 (High) ─────────────────────────────────────────────────────│
│       │                                                         │
│       │  ← Range from B2.High to I1.Low                         │
│       │                                                         │
│  50%  │  ← 50% retracement level                                │
│       │                                                         │
│  I1 (Low) ──────────────────────────────────────────────────────│
└─────────────────────────────────────────────────────────────────┘

For I2 to be VALID:
- I2.Low must be <= 50% level (retraced at least 50% down into the range)
- If I2.Low > 50% level → I2 is INVALID (marked gray, cannot trigger CHOCH)

For Bullish CHOCH (tracking lower lows, internal = highest HIGH):
┌─────────────────────────────────────────────────────────────────┐
│  I1 (High) ─────────────────────────────────────────────────────│
│       │                                                         │
│  50%  │  ← 50% retracement level                                │
│       │                                                         │
│       │  ← Range from B2.Low to I1.High                         │
│       │                                                         │
│  B2 (Low) ──────────────────────────────────────────────────────│
└─────────────────────────────────────────────────────────────────┘

For I2 to be VALID:
- I2.High must be >= 50% level (retraced at least 50% up into the range)
- If I2.High < 50% level → I2 is INVALID (marked gray, cannot trigger CHOCH)
```

**Configuration**: `choch_internal_retracement_pct: 0.5` (50% default)

#### 2. Structure Invalidation (Later Breaks Earlier)

If a later internal level breaks beyond an earlier one, the earlier internal and its associated BOS become invalid.

```text
For Bearish CHOCH (internal = lowest LOW):
- If I7.Low < I6.Low → I6 becomes INVALID, B6 becomes INVALID
- I7 and B7 remain valid (they are the new structure)

For Bullish CHOCH (internal = highest HIGH):
- If I7.High > I6.High → I6 becomes INVALID, B6 becomes INVALID
- I7 and B7 remain valid (they are the new structure)
```

**Visual Example (Structure Invalidation):**

```text
Bearish CHOCH - Bullish BOS Chain (tracking higher highs):

    B1 (lowest) → I1 → B2 → I2 → B3 → I3 → B4 → I4 → B5 → I5 → B6 → I6 → B7 → I7 → B8
                                                              ↑         ↑
                                                              │         │
                                                        If I7 < I6:    │
                                                        I6 = INVALID   │
                                                        B6 = INVALID   │
                                                                       │
                                                              I7 = VALID (new structure)
                                                              B7 = VALID

On the chart:
- B6 and I6 are shown in GRAY (invalid)
- B7 and I7 are shown in COLOR (valid)
- CHOCH can only trigger on I7 (the last valid internal level)
```

### CHOCH Detection (Valid Internals Only)

```text
IMPORTANT: CHOCH can ONLY be triggered by breaking a VALID internal level.

Step 1: Find all internal levels between BOS pairs
Step 2: Validate each internal level:
        - Check retracement (must retrace 50% into previous range)
        - Check structure (not broken by later internal)
Step 3: Find the LAST VALID internal level
Step 4: CHOCH = candle CLOSES beyond this valid internal level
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
Step 5: Calculate internal HIGHs between consecutive BOS pairs
Step 6: Validate internal levels (retracement + structure checks)
Step 7: Find the LAST VALID internal level
Step 8: Check if any candle AFTER last valid BOS CLOSES above valid internal high
        - YES → CHOCH confirmed (if within choch_max_age_candles from present)
        - NO → No CHOCH
```

### For Bearish Market (HTF Direction) - Looking for Bearish CHOCH

```text
Step 1: Find LOWEST point in analysis window → B1
Step 2: Find candles that CLOSE above B1's LOW
Step 3: Extend while making higher highs, validate as swing high
Step 4: Build BOS chain: B1 → B2 → B3 → ...
Step 5: Calculate internal LOWs between consecutive BOS pairs
Step 6: Validate internal levels (retracement + structure checks)
Step 7: Find the LAST VALID internal level
Step 8: Check if any candle AFTER last valid BOS CLOSES below valid internal low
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
       │   /            Must retrace 50% into B1-to-start range to be VALID
       │  /
       │ /
       │/
       ▼ B3 (extended low, validated as swing)
      /
     /
    /_____ Candle CLOSES above VALID Internal HIGH
           = CHOCH! → Bullish reversal
```

### Visual Example (Invalid Internal Levels)

```text
Bearish CHOCH - Bullish BOS Chain:

                                    B4
                                   /│
                              B3  / │
                             /│  /  │
                        B2  / │ /   │
                       /│  /  │/    │
                  B1  / │ /   I3    │
                 /│  /  │/   (GRAY) │  ← I3 invalid: I4 broke below it
                / │ /   I2         │
               /  │/   (GRAY)      │  ← I2 invalid: didn't retrace 50%
              /   I1              I4
             /   (VALID)         (VALID) ← Last valid internal
            /                      │
           /                       │
          /________________________│_____ Candle CLOSES below I4
                                         = CHOCH! → Bearish reversal

Legend:
- VALID internal levels: Colored (cyan for LTF BOS, pink for Execution)
- INVALID internal levels: Gray
- CHOCH only triggers on the LAST VALID internal level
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
| `choch_internal_retracement_pct` | 0.5 | 0.5 |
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
| `choch_internal_retracement_pct` | Minimum retracement % for valid internal level | 0.5 (50%) |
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
result.BOSLevels = []BOSLevel{...}        // All BOS in the chain (with IsValid flag)
result.InternalLevels = []InternalLevel{...}  // Internal levels with validity info
```

### BOSLevel Structure

```go
type BOSLevel struct {
    Index         int     // Candle index where BOS occurred
    Price         float64 // Price level of the BOS
    BOSPrice      float64 // Close price of the BOS candle
    Timestamp     int64   // Unix timestamp
    IsValid       bool    // Whether this BOS is still valid
    InvalidatedBy int     // Candle index that invalidated this BOS (-1 if valid)
}
```

### InternalLevel Structure

```go
type InternalLevel struct {
    Price          float64 // The internal low/high between two BOS
    Index          int     // Candle index where the internal level was found
    Timestamp      int64   // Unix timestamp
    FromBOS        int     // Index of the prior BOS (0-based)
    ToBOS          int     // Index of the next BOS (0-based)
    IsValid        bool    // Whether this internal level is valid for CHOCH
    RetracementPct float64 // Actual retracement percentage achieved (0.0 to 1.0)
    InvalidReason  string  // "no_retracement" or "structure_broken" or ""
    InvalidatedBy  int     // Candle index that invalidated this level (-1 if valid)
}
```

---

## Frontend Visualization

Invalid BOS and internal levels are displayed differently on the chart:

| Element | Valid Color | Invalid Color | Label |
|---------|-------------|---------------|-------|
| LTF BOS | Pink (#f472b6) | Gray (#6b7280) | `B1`, `B2*` (asterisk for invalid) |
| LTF Internal | Cyan (#22d3ee) | Gray (#6b7280) | `I1`, `I2*` or `I2(35%)` (shows retracement %) |
| Exec BOS | Amber (#f59e0b) | Gray (#6b7280) | `B1`, `B2*` |
| Exec Internal | Pink (#ec4899) | Gray (#6b7280) | `I1`, `I2*` |

---

## Related Documentation

- [Swing Points](./swing-points.md)
- [Market Structure](./market-structure.md)
- [BOS Algorithm](./bos.md)
- [FVG Algorithm](./fvg.md)
- [Order Block Algorithm](./orderblock.md)
- [Entry, SL, TP](../trading/entry-sl-tp.md)
