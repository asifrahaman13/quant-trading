# Break of Structure (BOS)

Break of Structure occurs when price breaks through a significant level, indicating continuation of the current trend.

## Overview

- **Bullish BOS**: Price **CLOSES** ABOVE a swing high or previous BOS level
- **Bearish BOS**: Price **CLOSES** BELOW a swing low or previous BOS level

**Critical: BOS requires a candle CLOSE beyond the level, not just a wick touch.**

## Candle Close Requirement

BOS validation is strict - only candle **closes** count, not wicks:

```text
❌ INVALID BOS: Wick breaks level but candle closes inside
   ┌─────┐
   │     │ Wick (above level - doesn't count!)
   ├─────┤
   │█████│ Close (below level)
   │█████│
   └─────┘
   ─────── Level to break

✅ VALID BOS: Candle body closes beyond level
   ┌─────┐
   │█████│ Close (above level - BOS confirmed!)
   │█████│
   ├─────┤
   │     │
   └─────┘
   ─────── Level to break
```

## BOS Chain Building Algorithm

The CHOCH algorithm builds a chain of BOS levels starting from an extreme point:

### Step 1: Find Starting Point (B1)

```text
For Bearish BOS Chain (building lower lows):
- Find the HIGHEST point in the analysis window
- This becomes B1 (first BOS)
- B1's level = the HIGH price

For Bullish BOS Chain (building higher highs):
- Find the LOWEST point in the analysis window
- This becomes B1 (first BOS)
- B1's level = the LOW price
```

### Step 2: Find Subsequent BOS (B2, B3, ...)

```text
IMPORTANT: The level to break is the EXTREME of the CURRENT BOS.

For Bearish BOS Chain:
1. Level to break = B1's HIGH (not B1's low!)
2. Find candle that CLOSES below this level
3. Extend while candles make lower lows (wicks count for extension)
4. Validate the extended point is a valid swing low
5. This becomes B2
6. Level to break for B3 = B2's extended LOW
7. Repeat...

For Bullish BOS Chain:
1. Level to break = B1's LOW (not B1's high!)
2. Find candle that CLOSES above this level
3. Extend while candles make higher highs (wicks count for extension)
4. Validate the extended point is a valid swing high
5. This becomes B2
6. Level to break for B3 = B2's extended HIGH
7. Repeat...
```

### Step 3: Swing Validation

Each BOS point must be a valid swing:

```text
A valid swing requires `swing_lookback` candles on EACH side where:
- Swing Low: The low is LOWER than all neighbors within lookback
- Swing High: The high is HIGHER than all neighbors within lookback

If the extended BOS point is NOT a valid swing:
- Skip this BOS
- Continue searching from after this point
```

## Visual Example: Bearish BOS Chain

```text
    B1 (Highest Point - the HIGH)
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
       │    ______/
       │   /
       │  /
       │ /
       │/_____ Candle CLOSES below B2's LOW
       │       \
       │        \
       │         ▼ B3 (extended low, validated as swing)
```

## Visual Example: Bullish BOS Chain

```text
       ▲ B3 (extended high, validated as swing)
       │\
       │ \
       │  \
       │   \_____ Candle CLOSES above B2's HIGH
       │   /
       │  /
       │ /
       │/
       ▲ B2 (extended high, validated as swing)
      /│
     / │
    /  │
   /   │
  /    │_____ Candle CLOSES above B1's LOW
 /     │
/      │
▼      │
B1 (Lowest Point - the LOW)
```

## BOS Level Structure

```go
type BOSLevel struct {
    Index     int     // Index of the BOS candle
    Price     float64 // The level that was broken
    BOSPrice  float64 // Close price of the break candle
    Timestamp int64   // Unix timestamp
}
```

## Internal Levels

Between each consecutive BOS pair, an **internal level** is calculated:

```text
For Bearish BOS Chain (lower lows):
- Internal Level = Highest HIGH between the two BOS candles (excluding BOS candles)

For Bullish BOS Chain (higher highs):
- Internal Level = Lowest LOW between the two BOS candles (excluding BOS candles)
```

The internal level is used for CHOCH detection - when price closes beyond the internal level, CHOCH is confirmed.

## Configuration

| Parameter | Description | Default |
|-----------|-------------|---------|
| `choch_swing_lookback` | Candles on each side for swing validation | 5 (watchlist), 3 (execution) |

## Difference from CHOCH

| Aspect | BOS | CHOCH |
|--------|-----|-------|
| Meaning | Trend continuation | Trend reversal |
| Break Direction | Same as trend | Opposite to trend |
| Signal | Continue trading direction | Change trading direction |
| Level Broken | Previous BOS extreme | Internal level between BOS |

## Related Documentation

- [CHOCH Algorithm](./choch.md)
- [Swing Points](./swing-points.md)
- [Market Structure](./market-structure.md)
