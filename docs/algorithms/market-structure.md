# Market Structure Analysis

Market structure analysis determines the overall trend direction by analyzing swing point patterns using the Longest Increasing/Decreasing Subsequence algorithm.

## Overview

The algorithm identifies whether the market is making:
- **Higher Highs + Higher Lows** → Bullish
- **Lower Highs + Lower Lows** → Bearish
- **Mixed patterns** → Ranged

## Algorithm

### Step 1: Detect Swing Points
Find all swing highs and swing lows in the candle data.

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

```yaml
market_structure:
  lookback: 3                           # Swing detection lookback
  subsequence_threshold_pct: 50.0       # % of swings needed for pattern
  min_swings_required: 3                # Minimum swings to analyze
  tiebreaker_delta_threshold_pct: 3.0   # Delta threshold for tiebreaker
  filter_manipulation: true
```

## Result Structure

```go
type MarketStructureResult struct {
    Direction       string      // "bullish", "bearish", "ranged"
    SwingHighs      []SwingPoint
    SwingLows       []SwingPoint
    LISHighsLength  int
    LDSHighsLength  int
    LISLowsLength   int
    LDSLowsLength   int
    DeltaHighs      float64
    DeltaLows       float64
    UsedTiebreaker  bool
    Reason          string
}
```

## Usage

```go
candles := fetchCandles("BTCUSDT", "4h", 100)

cfg := core.DefaultMarketStructureConfig()
result := core.AnalyzeMarketStructure(candles, cfg)

fmt.Printf("Direction: %s\n", result.Direction)
fmt.Printf("Reason: %s\n", result.Reason)
fmt.Printf("LIS Highs: %d, LIS Lows: %d\n", result.LISHighsLength, result.LISLowsLength)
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
