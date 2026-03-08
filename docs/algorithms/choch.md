# CHOCH Algorithm (SMC External Level Detection)

**Note**: This CHOCH algorithm is used by the Watchlist Service on the LTF timeframe. It implements the correct SMC (Smart Money Concepts) approach using **external levels** between same-type swing points.

---

## SMC CHOCH Concept

In Smart Money Concepts, a Change of Character (CHOCH) is detected by finding the **external level** - the real swing point that caused the move to the extreme.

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

### Why External Levels?

Internal swing points (between same-type swings) are just noise. The **external level** is the swing point that actually caused the next move - it's the level that institutions are protecting.

```text
WRONG (Old approach):
- Find highest swing HIGH → Find swing LOW before it → Break that swing low
- Problem: This finds ANY swing low, not the REAL one that matters

CORRECT (SMC approach):
- Find highest swing HIGH → Find PREVIOUS swing HIGH → Find lowest point BETWEEN them
- This is the EXTERNAL LOW - the swing low that caused the move up to the extreme
```

---

## Dynamic Candle Calculation

The number of candles fetched for CHOCH analysis is **dynamically calculated** based on the origin of the liquidation zone from the HTF (Higher Timeframe) data.

### Why Dynamic Calculation?

- **Too few candles**: Might miss the CHOCH pattern if the zone originated from an older candle
- **Too many candles**: Wastes API calls and processing time for recent zones

### Zone Origin Types

| Origin | Description | OriginCandleIdx Value |
|--------|-------------|----------------------|
| OB | Order Block | Index of the impulsive move start candle (`ImpulsiveStartIdx`) |
| FVG | Fair Value Gap | Index of the candle after the FVG (`FVGCandleIdx + 1`) |
| OTE | Optimal Trade Entry (Fibonacci) | Index of the swing high/low used for calculation |

### Calculation Formula

```text
1. Find oldest zone origin index from liquidation data
2. Calculate HTF candles since origin: totalHTFCandles - originCandleIdx
3. Convert to minutes: htfCandlesSinceOrigin × htfMinutes
4. Convert to CHOCH timeframe: totalMinutes / chochMinutes + 20 (buffer)
5. Apply limits: min=50, max=500
```

### Example

Given:
- HTF Timeframe: 4h (240 minutes)
- CHOCH Timeframe: 5m (5 minutes)
- Total HTF Candles: 186
- Zone OriginCandleIdx: 150 (OB at index 150)

Calculation:
1. HTF candles since origin: 186 - 150 = 36 candles
2. Total minutes: 36 × 240 = 8,640 minutes
3. Required CHOCH candles: 8,640 / 5 + 20 = 1,748 candles
4. After max cap (500): **500 candles**

### Default Behavior

If no valid `OriginCandleIdx` is found (e.g., for EQH/EQL zones or legacy data), the system defaults to **110 candles**.

---

## Algorithm Flow

### For BEARISH Market (HTF Direction) - Looking for Bearish CHOCH

```text
Step 1: Find HIGHEST swing HIGH (extreme swing point)
        - Search within choch_analysis_candles window
        - Use swing validation with choch_swing_lookback

Step 2: Find PREVIOUS swing HIGH (same type) before the extreme
        - Look backwards from extreme swing HIGH
        - Find the first validated swing HIGH that occurred BEFORE

Step 3: Find EXTERNAL LOW between the two swing highs
        - Scan all candles from previous swing HIGH to extreme swing HIGH
        - Find the LOWEST candle LOW in this range
        - This is the real swing low that caused the move up

Step 4: Find FIRST break after the extreme swing point
        - Scan candles AFTER the extreme swing HIGH
        - Look for first candle that CLOSES BELOW the external low
        - IMPORTANT: Must be candle CLOSE, not just wick
        - Stop at first break - ignore subsequent breaks

Step 5: Validate timing of the first break
        - Check if first break occurred within choch_max_age_candles
        - If within age limit → CHOCH confirmed
        - If too old → Swing point invalid, reject signal

Step 6: Set SL reference
        - SL placed behind the extreme swing HIGH
```

### For BULLISH Market (HTF Direction) - Looking for Bullish CHOCH

```text
Step 1: Find LOWEST swing LOW (extreme swing point)
        - Search within choch_analysis_candles window

Step 2: Find PREVIOUS swing LOW (same type) before the extreme
        - Look backwards from extreme swing LOW
        - Find the first validated swing LOW that occurred BEFORE

Step 3: Find EXTERNAL HIGH between the two swing lows
        - Scan all candles from previous swing LOW to extreme swing LOW
        - Find the HIGHEST candle HIGH in this range
        - This is the real swing high that caused the move down

Step 4: Find FIRST break after the extreme swing point
        - Scan candles AFTER the extreme swing LOW
        - Look for first candle that CLOSES ABOVE the external high
        - IMPORTANT: Must be candle CLOSE, not just wick

Step 5: Validate timing of the first break
        - Check if first break occurred within choch_max_age_candles

Step 6: Set SL behind the extreme swing LOW
```

---

## Visual Examples

### Bearish CHOCH Detection

```text
                    Prev SH              Extreme SH (Highest)
                      /\                      /\
                     /  \                    /  \
                    /    \                  /    \
                   /      \                /      \
                  /        \    __________/        \
                 /          \__/                    \
                /              ↑                     \
               /         EXTERNAL LOW                 \_____ Break CLOSE below
              /          (lowest between                     = CHOCH CONFIRMED
             /            the two SHs)
            /

Algorithm:
1. Find Extreme SH (highest swing high in window)
2. Find Prev SH (previous swing high before extreme)
3. Find External Low (lowest point between Prev SH and Extreme SH)
4. CHOCH = candle CLOSES below External Low
```

### Bullish CHOCH Detection

```text
              \
               \_____ Break CLOSE above = CHOCH CONFIRMED
                     \                    /
                      \                  /
                       \                /
                        \    __________/
                         \__/          ↑
                              EXTERNAL HIGH
                              (highest between
                               the two SLs)
                        /                \
                       /                  \
                      /                    \
                     /                      \
                    \/                      \/
                 Prev SL              Extreme SL (Lowest)

Algorithm:
1. Find Extreme SL (lowest swing low in window)
2. Find Prev SL (previous swing low before extreme)
3. Find External High (highest point between Prev SL and Extreme SL)
4. CHOCH = candle CLOSES above External High
```

---

## Break Confirmation: Candle Close Required

### Critical Rule

```text
IMPORTANT: Break must be confirmed by candle CLOSE, not just wick.

A wick touching/penetrating the external level is NOT a valid break.
Only when the candle CLOSES beyond the external level is CHOCH confirmed.
```

### Why Candle Close?

- **Wicks are noise**: Wicks often represent stop hunts or liquidity grabs
- **Close is commitment**: A close beyond the level shows real institutional commitment
- **Reduces false signals**: Eliminates fake breakouts that immediately reverse

### Implementation

```go
// For bearish CHOCH - break below external low
breakCondition = candle.Close < externalLevel  // NOT candle.Low

// For bullish CHOCH - break above external high
breakCondition = candle.Close > externalLevel  // NOT candle.High
```

---

## First Break Only Principle

### The Rule

```text
Only the FIRST break of an external level matters.
Once broken, the level becomes invalid forever - no second chances.
```

### Implementation

```go
// Scan candles after extreme swing point
for i := extremeSwingPoint.Index + 1; i < len(candles); i++ {
    candle := candles[i]
    
    if candle.Close < externalLevel {  // For bearish
        firstBreakIdx = i
        break // STOP - only first break matters
    }
}

// Age validation on FIRST break only
if firstBreakIdx != -1 {
    candlesAgo := currentCandleIdx - firstBreakIdx
    if candlesAgo <= cfg.CHOCHMaxAgeCandles {
        return CHOCH_CONFIRMED
    } else {
        return CHOCH_REJECTED  // First break too old
    }
}
```

---

## POI Zone Calculation

After CHOCH is confirmed, the Point of Interest (POI) zone is calculated using Fibonacci retracement:

```text
POI Zone = 0.618 to 1.0 Fibonacci retracement of the move from extreme swing to break candle

For Bearish CHOCH (looking for short entries):
- Full range = highest high to lowest low (from extreme to break)
- POI Zone Low = range_low + 0.618 * range
- POI Zone High = range_high (1.0 level)

For Bullish CHOCH (looking for long entries):
- Full range = highest high to lowest low (from extreme to break)
- POI Zone High = range_high - 0.618 * range
- POI Zone Low = range_low (1.0 level)
```

---

## Configuration Parameters

| Parameter | Description | Example |
|-----------|-------------|---------|
| `choch_analysis_candles` | Number of candles to analyze for CHOCH | 90 |
| `choch_swing_lookback` | Lookback period for swing point validation | 9 |
| `choch_max_age_candles` | Maximum age of first break to be valid | 90 |

---

## CHOCH Result Data Structure

```go
result.HasCHOCH = true
result.NewStructure = "bearish" / "bullish"
result.ProtectedSwing = extremeSwingPoint.Price  // SL reference
result.SwingIndex = extremeSwingPoint.Index
result.SwingType = "swing_high" / "swing_low"
result.BreakPrice = firstBreakCandle.Close
result.BreakCandleIdx = firstBreakIdx
result.POIZoneHigh = poiHigh
result.POIZoneLow = poiLow
result.CandleCount = len(chochCandles)  // Number of candles used for detection
```

---

## Candle Requirement Tolerance

The CHOCH detection allows a **90% tolerance** on the required candle count to avoid skipping analysis due to minor variations in fetched candle counts:

```go
minRequired := int(float64(cfg.CHOCHAnalysisCandles) * 0.9)
if minRequired < 50 {
    minRequired = 50 // Absolute minimum
}
```

---

## Related Documentation

- [Swing Points](./swing-points.md)
- [Market Structure](./market-structure.md)
- [FVG Algorithm](./fvg.md)
- [Order Block Algorithm](./orderblock.md)
- [Entry, SL, TP](../trading/entry-sl-tp.md)
