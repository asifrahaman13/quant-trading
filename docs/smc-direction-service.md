# Direction Service (4H Timeframe)

**Purpose**: Determine the higher timeframe bias using swing structure analysis with cascading detection and CHOCH (Change of Character) detection for trend reversals.

---

## Overview

The Direction Service uses a **Swing Subsequence Algorithm** with **Cascading Detection** to determine whether the market is **Bullish**, **Bearish**, or **Ranged**. Additionally, it detects **HTF CHOCH** patterns to identify trend reversals.

---

## 1. Swing Point Detection

### What is a Swing Point?

A **swing point** is a local price extreme that represents a significant turning point in price action.

- **Swing High**: A candle whose high is **greater than** the highs of all candles within the lookback period on both sides
- **Swing Low**: A candle whose low is **less than** the lows of all candles within the lookback period on both sides

### Algorithm

```
For each candle at index i (where lookback ≤ i < n - lookback):
    
    Swing High Check:
        isSwingHigh = true
        For j from (i - lookback) to (i + lookback):
            if j ≠ i AND candle[i].High ≤ candle[j].High:
                isSwingHigh = false
                break
    
    Swing Low Check:
        isSwingLow = true
        For j from (i - lookback) to (i + lookback):
            if j ≠ i AND candle[i].Low ≥ candle[j].Low:
                isSwingLow = false
                break
```

### Manipulation Filtering (Optional)

When enabled, the algorithm uses **effective highs/lows** instead of raw highs/lows to filter out manipulation wicks:

```
If wick_ratio > manipulation_wick_threshold AND wick_size > ATR × manipulation_atr_multiplier:
    Use candle body extreme instead of wick extreme
```

**Configuration:**
- `manipulation_filter_enabled`: Enable/disable filtering
- `manipulation_wick_threshold`: Wick ratio threshold (default: 0.65 = 65%)
- `manipulation_atr_multiplier`: ATR multiplier for wick size (default: 3.0)

### Visual Example

```
Lookback = 3

         [H]                    ← Swing High (highest among 7 candles)
        / | \
       /  |  \
      /   |   \
     /    |    \
    /     |     \
   ●      ●      ●      ●      ●      ●      ●
  -3     -2     -1      0     +1     +2     +3
                        ↑
                   Current candle
```

---

## 2. Market Structure Analysis (LIS/LDS)

### Concept

The algorithm uses **Longest Increasing Subsequence (LIS)** and **Longest Decreasing Subsequence (LDS)** to identify trend patterns in swing points.

### Definitions

| Pattern | Swing Highs | Swing Lows | Meaning |
|---------|-------------|------------|---------|
| **Bullish** | LIS (Higher Highs) | LIS (Higher Lows) | Uptrend |
| **Bearish** | LDS (Lower Highs) | LDS (Lower Lows) | Downtrend |
| **Ranged** | Neither pattern dominant | Neither pattern dominant | Consolidation |

### Algorithm Steps

**Step 1: Extract Swing Prices**
```
highPrices = [sh.Price for sh in swingHighs]
lowPrices = [sl.Price for sl in swingLows]
```

**Step 2: Calculate LIS and LDS**
```
LIS_Highs = FindLongestIncreasingSubsequence(highPrices)
LDS_Highs = FindLongestDecreasingSubsequence(highPrices)
LIS_Lows = FindLongestIncreasingSubsequence(lowPrices)
LDS_Lows = FindLongestDecreasingSubsequence(lowPrices)
```

**Step 3: Calculate Thresholds**
```
highsThreshold = max(2, len(swingHighs) × subsequence_threshold_pct / 100)
lowsThreshold = max(2, len(swingLows) × subsequence_threshold_pct / 100)
```

**Step 4: Determine Direction**
```
isBullish = len(LIS_Highs) ≥ highsThreshold AND len(LIS_Lows) ≥ lowsThreshold
isBearish = len(LDS_Highs) ≥ highsThreshold AND len(LDS_Lows) ≥ lowsThreshold

If isBullish AND NOT isBearish:
    direction = "bullish"
    
Else If isBearish AND NOT isBullish:
    direction = "bearish"
    
Else If isBullish AND isBearish:
    // Conflict - use tiebreaker
    direction = ApplyTiebreaker()
    
Else:
    direction = "ranged"
```

### Tiebreaker Logic

When both bullish and bearish patterns are detected (conflict), the algorithm uses **first-to-last delta** as a tiebreaker:

```
deltaHighs = (lastHigh - firstHigh) / firstHigh × 100
deltaLows = (lastLow - firstLow) / firstLow × 100

If |deltaHighs| < tiebreaker_delta_threshold_pct OR |deltaLows| < tiebreaker_delta_threshold_pct:
    direction = "ranged"  // Inconclusive
    
Else If deltaHighs > 0 AND deltaLows > 0:
    direction = "bullish"
    
Else If deltaHighs < 0 AND deltaLows < 0:
    direction = "bearish"
    
Else:
    direction = "ranged"  // Conflicting deltas
```

### Visual Example: LIS Detection

```
Swing Highs: [100, 95, 105, 98, 110, 103, 115]
                ↑       ↑        ↑        ↑
               100 →  105  →   110  →   115  = LIS of length 4

Swing Lows:  [90, 85, 92, 88, 95, 91, 98]
                 ↑      ↑       ↑       ↑
                85  →  88  →   91  →   98  = LIS of length 4

Result: BULLISH (Higher Highs + Higher Lows)
```

---

## 3. Cascade Detection

### Concept

The cascade system tries multiple configurations (from longer to shorter timeframes) until it finds a conclusive direction. This provides robustness against noisy data.

### Configuration Format

```yaml
direction_detection_cascade:
  - [186, 5]   # Cascade 1: 186 candles (~31 days on 4H), lookback 5
  - [120, 5]   # Cascade 2: 120 candles (~20 days on 4H), lookback 5
  - [70, 5]    # Cascade 3: 70 candles (~12 days on 4H), lookback 5
```

Each entry: `[validation_candles, swing_point_lookback]`

### Algorithm

```
For each cascade_config in direction_detection_cascade:
    candles_required = cascade_config[0]
    lookback = cascade_config[1]
    
    If available_candles < candles_required:
        continue  // Skip this cascade
    
    cascadeCandles = candles.Tail(candles_required)
    swingHighs, swingLows = FindSwingPoints(cascadeCandles, lookback)
    
    If len(swingHighs) < 2 OR len(swingLows) < 2:
        continue  // Insufficient swings
    
    result = AnalyzeMarketStructure(cascadeCandles)
    
    If result.TiebreakerInconclusive:
        continue  // Try next cascade
    
    If result.Direction == "bullish" OR result.Direction == "bearish":
        // Check for HTF CHOCH
        If htf_choch_enabled:
            chochResult = DetectHTFCHOCH(cascadeCandles, result.Direction)
            If chochResult.HasCHOCH:
                result.Direction = chochResult.NewDirection  // Override direction
        return result  // Found conclusive direction
    
return "ranged"  // No cascade found conclusive direction
```

### Why Cascade?

| Cascade Level | Candles (4H) | Approximate Days | Use Case |
|---------------|--------------|------------------|----------|
| 1 (186 candles) | 186 | ~31 days | Long-term trend confirmation |
| 2 (120 candles) | 120 | ~20 days | Medium-term trend |
| 3 (70 candles) | 70 | ~12 days | Short-term trend |

The system starts with longer timeframes for stronger confirmation, falling back to shorter timeframes if longer ones are inconclusive.

---

## 4. HTF CHOCH Detection (Change of Character)

### What is CHOCH?

**Change of Character (CHOCH)** is a Smart Money Concept (SMC) pattern that signals a potential trend reversal when price breaks a key swing point that was formed **before** the extreme point.

### Detection Logic

#### Bearish → Bullish CHOCH

```
1. Find the LOWEST swing low in the data (extreme point of bearish move)
2. Find swing highs that formed BEFORE this lowest low (structure highs)
3. Select the most recent swing high before the extreme (closest to the low)
4. Check if current candle CLOSED ABOVE this swing high
5. If yes → CHOCH detected, direction changes to BULLISH
6. Liquidation zone origin = Lowest swing low price
```

```
                                      Current Close
                                           ●
        [Break Point]                     /|
              ↑                          / |
        SH (structure)                  /  |
             ●                         /   |
            /|\                       /    |
           / | \                     /     |
          /  |  \                   /      |
         /   |   \                 /       |
        ●    |    ●               ●        |
       SL1   |   SL2             SL3       |
             |                    ↑        |
             |              [Extreme]      |
             |             Lowest Low      |
             |                             |
             └─────────────────────────────┘
                  Bearish Move      CHOCH! → Bullish
                  
Liquidation Origin = SL3 (Lowest swing low)
Broken Level = SH (swing high BEFORE the extreme)
```

#### Bullish → Bearish CHOCH

```
1. Find the HIGHEST swing high in the data (extreme point of bullish move)
2. Find swing lows that formed BEFORE this highest high (structure lows)
3. Select the most recent swing low before the extreme (closest to the high)
4. Check if current candle CLOSED BELOW this swing low
5. If yes → CHOCH detected, direction changes to BEARISH
6. Liquidation zone origin = Highest swing high price
```

### CHOCH Configuration

```yaml
structure_change_detection:
  htf_choch_enabled: true
  htf_choch_swing_lookback: 5    # Candles on each side for swing confirmation
  htf_choch_min_swings: 3        # Minimum swings required
```

### CHOCH Output

When CHOCH is detected, the following data is published:

| Field | Description |
|-------|-------------|
| `has_choch` | Boolean indicating CHOCH detected |
| `previous_direction` | Direction before CHOCH (from LIS/LDS) |
| `new_direction` | Direction after CHOCH (overrides LIS/LDS) |
| `extreme_swing_point` | The extreme point (lowest low or highest high) |
| `broken_swing_point` | The swing point that was broken |
| `break_candle_idx` | Index of the candle that caused the break |
| `break_price` | Price at which the break occurred |
| `liquidation_origin` | Price to mark liquidation zone from |

---

## 5. Configuration Reference

### Complete Configuration (shared.yaml)

```yaml
redis:
  # Cascade detection configuration
  direction_detection_cascade:
    - [186, 5]   # Level 1: 186 candles, lookback 5
    - [120, 5]   # Level 2: 120 candles, lookback 5
    - [70, 5]    # Level 3: 70 candles, lookback 5

  # Swing point requirements
  min_swings_required: 3              # Minimum swings for analysis
  subsequence_threshold_pct: 50.0     # % of swings needed for LIS/LDS
  tiebreaker_delta_threshold_pct: 3.0 # Delta threshold for tiebreaker

  # Manipulation filtering
  manipulation_filter_enabled: true
  manipulation_wick_threshold: 0.65   # 65% wick ratio
  manipulation_atr_multiplier: 3.0    # 3x ATR for wick size

  # Structure change detection
  structure_change_detection:
    enabled: true
    htf_choch_enabled: true
    htf_choch_swing_lookback: 5       # Lookback for CHOCH swing detection
    htf_choch_min_swings: 3           # Minimum swings for CHOCH
```

### Parameter Descriptions

| Parameter | Default | Description |
|-----------|---------|-------------|
| `direction_detection_cascade` | `[[186,5], [120,5], [70,5]]` | Cascade levels [candles, lookback] |
| `min_swings_required` | `3` | Minimum swing points needed |
| `subsequence_threshold_pct` | `50.0` | % of swings for LIS/LDS threshold |
| `tiebreaker_delta_threshold_pct` | `3.0` | Delta % for tiebreaker |
| `manipulation_filter_enabled` | `true` | Enable manipulation wick filtering |
| `manipulation_wick_threshold` | `0.65` | Wick ratio threshold (65%) |
| `manipulation_atr_multiplier` | `3.0` | ATR multiplier for wick size |
| `htf_choch_enabled` | `true` | Enable HTF CHOCH detection |
| `htf_choch_swing_lookback` | `5` | Lookback for CHOCH swing points |
| `htf_choch_min_swings` | `3` | Minimum swings for CHOCH |

---

## Data Flow

```
┌─────────────────────────────────────────────────────────────────┐
│                     Direction Service                            │
├─────────────────────────────────────────────────────────────────┤
│                                                                  │
│  1. Fetch 4H Candles from Exchange API                          │
│                    ↓                                             │
│  2. Cascade Detection Loop                                       │
│     ├── Cascade 1: [186 candles, lookback 5]                    │
│     ├── Cascade 2: [120 candles, lookback 5]                    │
│     └── Cascade 3: [70 candles, lookback 5]                     │
│                    ↓                                             │
│  3. For each cascade:                                            │
│     a. Find Swing Points (raw, no filtering)                    │
│     b. Calculate LIS/LDS for highs and lows                     │
│     c. Determine direction (bullish/bearish/ranged)             │
│     d. Apply tiebreaker if conflict                             │
│                    ↓                                             │
│  4. If direction found:                                          │
│     a. Detect HTF CHOCH (if enabled)                            │
│     b. If CHOCH detected → Override direction                   │
│                    ↓                                             │
│  5. Publish to Redis:                                            │
│     - Direction (bullish/bearish/ranged)                        │
│     - Raw swing highs                                            │
│     - Raw swing lows                                             │
│     - HTF CHOCH result (if detected)                            │
│                                                                  │
└─────────────────────────────────────────────────────────────────┘
                              ↓
┌─────────────────────────────────────────────────────────────────┐
│                   Liquidation Service                            │
├─────────────────────────────────────────────────────────────────┤
│                                                                  │
│  Reads direction data from Redis                                 │
│  If CHOCH detected → Uses swing points after extreme for zones  │
│  Otherwise → Uses normal zone generation                         │
│                                                                  │
└─────────────────────────────────────────────────────────────────┘
```

---

## Appendix: LIS/LDS Algorithm

### Longest Increasing Subsequence (LIS)

```go
func FindLongestIncreasingSubsequence(values []float64) []int {
    n := len(values)
    dp := make([]int, n)      // dp[i] = length of LIS ending at i
    parent := make([]int, n)  // parent[i] = previous index in LIS
    
    for i := 0; i < n; i++ {
        dp[i] = 1
        parent[i] = -1
    }
    
    for i := 1; i < n; i++ {
        for j := 0; j < i; j++ {
            if values[j] < values[i] && dp[j]+1 > dp[i] {
                dp[i] = dp[j] + 1
                parent[i] = j
            }
        }
    }
    
    // Find max and reconstruct
    maxIdx := argmax(dp)
    return reconstruct(parent, maxIdx)
}
```

### Longest Decreasing Subsequence (LDS)

Same algorithm but with `values[j] > values[i]` condition.

---

## Related Documentation

- [SMC Overview](./smc-overview.md)
- [Liquidation Service](./smc-liquidation-service.md)
- [Execution Service](./smc-execution-service.md)
