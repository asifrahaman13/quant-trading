# Market Structure Analysis

Market structure analysis determines the overall trend direction by analyzing swing point patterns. This is used by the Direction Service to classify markets as bullish, bearish, or ranged.

## Overview

The algorithm identifies whether the market is making:
- **Higher Highs + Higher Lows** → Bullish
- **Lower Highs + Lower Lows** → Bearish
- **Mixed patterns** → Ranged

## Algorithm

### Step 1: Detect Swing Points
Find all swing highs and swing lows in the candle data using the configured lookback period.

### Step 2: Subsequence Analysis
Apply LIS (Longest Increasing Subsequence) and LDS (Longest Decreasing Subsequence) to both swing highs and swing lows.

```text
Swing Highs: [100, 105, 103, 108, 106, 110]
LIS: [100, 105, 108, 110] → Length 4 (Higher Highs pattern)
LDS: [105, 103] → Length 2

Swing Lows: [95, 98, 97, 100, 99, 102]
LIS: [95, 98, 100, 102] → Length 4 (Higher Lows pattern)
LDS: [98, 97] → Length 2
```

### Step 3: Threshold Check
If LIS length ≥ threshold% of total swings → Pattern detected

```text
Threshold = 50%
Total Swing Highs = 6
Required LIS Length = 6 × 0.5 = 3

LIS Length (4) ≥ Required (3) → Higher Highs confirmed
```

### Step 4: Direction Determination

| LIS Highs | LIS Lows | LDS Highs | LDS Lows | Direction |
|-----------|----------|-----------|----------|-----------|
| ✓ | ✓ | ✗ | ✗ | Bullish |
| ✗ | ✗ | ✓ | ✓ | Bearish |
| ✓ | ✓ | ✓ | ✓ | Conflict → Tiebreaker |
| ✗ | ✗ | ✗ | ✗ | Ranged |

### Step 5: Tiebreaker (Conflict Resolution)
When both bullish and bearish patterns are detected:

1. Calculate delta from first to last swing:
   ```text
   deltaHighs = (lastHigh - firstHigh) / firstHigh × 100
   deltaLows = (lastLow - firstLow) / firstLow × 100
   ```

2. If both deltas > threshold AND same sign:
   - Both positive → Bullish
   - Both negative → Bearish
   - Mixed → Ranged

## Configuration

The Direction Service uses these settings for market structure analysis:

```yaml
redis:
  min_swings_required: 2                  # Minimum swings to analyze
  subsequence_threshold_pct: 50.0         # % of swings needed for pattern
  tiebreaker_delta_threshold_pct: 1.5     # Delta threshold for tiebreaker
  
  # Swing detection settings
  atr_swing_validation: true
  atr_swing_multiplier: 1.0
  atr_swing_period: 14
  
  # Direction detection cascade
  direction_detection_cascade:
    - [186, 5]   # [candles, swing_lookback]
```

## Visual Example

**Bullish Structure:**
```text
     HH3
    /
   HH2
  /
 HH1        HL3
           /
          HL2
         /
        HL1
```

**Bearish Structure:**
```text
LH1
 \
  LH2
   \
    LH3     LL1
             \
              LL2
               \
                LL3
```

## Related Documentation

- [Swing Points](./swing-points.md)
- [Direction Service](../services/direction.md)
- [CHOCH Algorithm](./choch.md)
