# Complete Smart Money Concepts Trading Algorithm
## CHOCH + FVG Integration + HTF Liquidity Targets

**Complete SMC trading system with microservices architecture, implementing institutional-grade CHOCH detection, Fair Value Gap analysis, and HTF liquidity-based take profit targeting.**

---

## Table of Contents

1. [SMC System Architecture](#smc-system-architecture)
2. [Service A: Market Direction (4H)](#service-a-market-direction-4h-timeframe)
   - [Swing Point Detection](#1-swing-point-detection)
   - [Market Structure Analysis (LIS/LDS)](#2-market-structure-analysis-lislds)
   - [Cascade Detection](#3-cascade-detection)
   - [HTF CHOCH Detection](#4-htf-choch-detection-change-of-character)
   - [Direction Service Configuration](#5-direction-service-configuration-reference)
3. [Service B: Liquidity Zones (4H)](#service-b-liquidity-zone-detection-4h-timeframe)
   - [Zone Types](#zone-types)
   - [Liquidity Targets for TP](#liquidity-targets-for-tp-calculation)
4. [Service C: CHOCH + FVG Execution (5M)](#service-c-smc-pattern-execution-5m-timeframe)
   - [CHOCH Entry Level Configuration](#choch-entry-level-configuration)
   - [Zone Entry Validation](#zone-entry-validation-premiumdiscount)
   - [FVG Detection Pipeline](#fvg-detection-pipeline)
5. [Execution CHOCH Algorithm](#choch-algorithm-execution-service---complete-rewrite-v31)
   - [Extreme Swing Point Detection](#extreme-swing-point-detection-algorithm)
6. [FVG Algorithm](#fair-value-gap-fvg-algorithm-integration-v32)
7. [Stop Loss and Take Profit Placement](#stop-loss-and-take-profit-placement)
   - [Stop Loss Rules by Entry Type](#stop-loss-rules-by-entry-type)
   - [Take Profit Placement](#take-profit-placement)
8. [Risk Management](#risk-management)
   - [HTF Liquidity-Based TP](#htf-liquidity-based-tp-calculation)
   - [Minimum Risk:Reward Enforcement](#minimum-riskreward-enforcement)
9. [Configuration Reference](#configuration-reference)
10. [Technical Implementation](#technical-implementation-files)

---

## SMC System Architecture

**Pure SMC Strategy**: Higher Timeframe Context (4H) + Lower Timeframe Execution (5M)

```
4H Analysis (Service A + B):        5M Execution (Service C):
├── Market Direction Detection  →   ├── CHOCH Confirmation (Required)
├── HTF CHOCH Detection         →   ├── FVG Detection (60% Entry) 
├── Liquidity Zone Identification → ├── Order Block Detection (50% Entry) [Optional]
├── Liquidity Targets (TP)      →   └── Precise Limit Order Execution
└── Zone Validation             →   
```

### Core SMC Principles
- **4H Context**: Market direction, HTF CHOCH detection, and institutional liquidity zones
- **5M Precision**: Structure change confirmation and precise entries  
- **SMC Entries**: 60% FVG mitigation, 50% Order Block mitigation
- **Institutional SL**: Behind extreme swing points (CHOCH reference)
- **HTF Liquidity TP**: Take profit at previous HTF swing highs/lows (liquidity targets)
- **Minimum R:R Enforcement**: Trades skipped if R:R < 3.0 (configurable)

---

## Service A: Market Direction (4H Timeframe)

**Purpose**: Determine the higher timeframe bias using swing structure analysis with cascading detection and CHOCH (Change of Character) detection for trend reversals.

### Overview

The Direction Service uses a **Swing Subsequence Algorithm** with **Cascading Detection** to determine whether the market is **Bullish**, **Bearish**, or **Ranged**. Additionally, it detects **HTF CHOCH** patterns to identify trend reversals.

---

### 1. Swing Point Detection

#### What is a Swing Point?

A **swing point** is a local price extreme that represents a significant turning point in price action.

- **Swing High**: A candle whose high is **greater than** the highs of all candles within the lookback period on both sides
- **Swing Low**: A candle whose low is **less than** the lows of all candles within the lookback period on both sides

#### Algorithm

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

#### Manipulation Filtering (Optional)

When enabled, the algorithm uses **effective highs/lows** instead of raw highs/lows to filter out manipulation wicks:

```
If wick_ratio > manipulation_wick_threshold AND wick_size > ATR × manipulation_atr_multiplier:
    Use candle body extreme instead of wick extreme
```

**Configuration:**
- `manipulation_filter_enabled`: Enable/disable filtering
- `manipulation_wick_threshold`: Wick ratio threshold (default: 0.65 = 65%)
- `manipulation_atr_multiplier`: ATR multiplier for wick size (default: 3.0)

#### Visual Example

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

### 2. Market Structure Analysis (LIS/LDS)

#### Concept

The algorithm uses **Longest Increasing Subsequence (LIS)** and **Longest Decreasing Subsequence (LDS)** to identify trend patterns in swing points.

#### Definitions

| Pattern | Swing Highs | Swing Lows | Meaning |
|---------|-------------|------------|---------|
| **Bullish** | LIS (Higher Highs) | LIS (Higher Lows) | Uptrend |
| **Bearish** | LDS (Lower Highs) | LDS (Lower Lows) | Downtrend |
| **Ranged** | Neither pattern dominant | Neither pattern dominant | Consolidation |

#### Algorithm Steps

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

#### Tiebreaker Logic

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

#### Visual Example: LIS Detection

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

### 3. Cascade Detection

#### Concept

The cascade system tries multiple configurations (from longer to shorter timeframes) until it finds a conclusive direction. This provides robustness against noisy data.

#### Configuration Format

```yaml
direction_detection_cascade:
  - [186, 5]   # Cascade 1: 186 candles (~31 days on 4H), lookback 5
  - [120, 5]   # Cascade 2: 120 candles (~20 days on 4H), lookback 5
  - [70, 5]    # Cascade 3: 70 candles (~12 days on 4H), lookback 5
```

Each entry: `[validation_candles, swing_point_lookback]`

#### Algorithm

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

#### Why Cascade?

| Cascade Level | Candles (4H) | Approximate Days | Use Case |
|---------------|--------------|------------------|----------|
| 1 (186 candles) | 186 | ~31 days | Long-term trend confirmation |
| 2 (120 candles) | 120 | ~20 days | Medium-term trend |
| 3 (70 candles) | 70 | ~12 days | Short-term trend |

The system starts with longer timeframes for stronger confirmation, falling back to shorter timeframes if longer ones are inconclusive.

---

### 4. HTF CHOCH Detection (Change of Character)

#### What is CHOCH?

**Change of Character (CHOCH)** is a Smart Money Concept (SMC) pattern that signals a potential trend reversal when price breaks a key swing point that was formed **before** the extreme point.

#### Detection Logic

##### Bearish → Bullish CHOCH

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

##### Bullish → Bearish CHOCH

```
1. Find the HIGHEST swing high in the data (extreme point of bullish move)
2. Find swing lows that formed BEFORE this highest high (structure lows)
3. Select the most recent swing low before the extreme (closest to the high)
4. Check if current candle CLOSED BELOW this swing low
5. If yes → CHOCH detected, direction changes to BEARISH
6. Liquidation zone origin = Highest swing high price
```

#### CHOCH Configuration

```yaml
structure_change_detection:
  htf_choch_enabled: true
  htf_choch_swing_lookback: 5    # Candles on each side for swing confirmation
  htf_choch_min_swings: 3        # Minimum swings required
```

#### CHOCH Output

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

### 5. Direction Service Configuration Reference

#### Complete Configuration (shared.yaml)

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

#### Parameter Descriptions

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

### Direction Service Data Flow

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

### Appendix: LIS/LDS Algorithm

#### Longest Increasing Subsequence (LIS)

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

#### Longest Decreasing Subsequence (LDS)

Same algorithm but with `values[j] > values[i]` condition.

---

## Service B: Liquidity Zone Detection (4H Timeframe)

**Purpose**: Identify institutional liquidity zones where price is likely to react, and generate liquidity targets for TP calculation.

### Zone Types

The liquidation service supports multiple zone generation methods (each toggleable):

| Zone Type | Description | Config Toggle |
|-----------|-------------|---------------|
| **Order Block** | Last opposing candle before impulse move | `order_block_zones_enabled: true` |
| **FVG** | Price imbalances (Fair Value Gaps) | `fvg_zones_enabled: true` |
| **OTE** | Fibonacci retracement zones (0.618-0.786) | `ote_zones_enabled: false` |
| **Swing** | Swing-based zones for ranged markets | `swing_zones_enabled: false` |
| **EQH/EQL** | Equal Highs/Lows liquidity pools | `eqhl_zones_enabled: false` |

### Order Block Zone Configuration

```yaml
# configs/service_liquidation.yaml
order_block_zones_enabled: true
order_block_min_candles: 3           # Minimum candles for valid OB
order_block_max_age_candles: 50      # Maximum age of OB in candles
order_block_min_strength: 0.3        # Minimum strength score
order_block_min_impulsive: 2         # Minimum impulsive candles in the move
order_block_max_lookback: 30         # Maximum candles to look back for OB
order_block_displacement_mult: 2.0   # Displacement must be >= this * OB body size
order_block_max_opposite_in_move: 1  # Max opposite candles allowed within impulsive move
```

### Order Block Detection Algorithm

The Order Block detection algorithm identifies the **last opposite candle before a violent (impulsive) move**. This is a core SMC concept where institutional orders are placed.

#### Algorithm Logic:

```
1. Scan backwards from current candle looking for impulsive sequences
2. An impulsive sequence consists of:
   - At least `order_block_min_impulsive` candles of the same direction (bullish/bearish)
   - Up to `order_block_max_opposite_in_move` opposite candles are tolerated within the sequence
3. The Order Block is the opposite-colored candle immediately before the impulsive sequence
4. Validate displacement: The move from OB body to extreme point must be >= OB body * displacement_mult
```

#### Displacement Calculation:

The displacement measures the **directional movement** from the Order Block candle:

- **Bearish OB (bullish candle before bearish move)**:
  - Displacement = OB candle Low → Lowest point of impulsive move
  - Required: displacement >= OB body size × displacement_mult

- **Bullish OB (bearish candle before bullish move)**:
  - Displacement = OB candle High → Highest point of impulsive move
  - Required: displacement >= OB body size × displacement_mult

**Note**: The displacement is measured from the OB candle's **body** (not the full range including wicks), ensuring we capture actual directional movement rather than wick-inflated ranges.

#### Opposite Candle Tolerance:

The `order_block_max_opposite_in_move` parameter allows for imperfect impulsive moves. In real markets, an impulsive move may contain 1-2 opposite candles without invalidating the overall momentum:

```
Example with max_opposite_in_move = 1:

Valid impulsive sequence (bearish):
  🟢 (OB) → 🔴 → 🔴 → 🟢 → 🔴 → 🔴
            ↑    ↑    ↑    ↑    ↑
         impulsive  opposite  impulsive (still valid - only 1 opposite)

Invalid sequence:
  🟢 (OB) → 🔴 → 🟢 → 🟢 → 🔴
            ↑    ↑    ↑
         impulsive  2 opposite candles (exceeds limit - sequence ends)
```

### FVG Zone Configuration

```yaml
fvg_zones_enabled: true
fvg_min_gap_atr_pct: 0.30         # Minimum gap size as % of ATR (30%)
```

### Liquidity Targets for TP Calculation

**Purpose**: Generate HTF swing points as take profit targets for the execution service.

The liquidation service identifies:
- **Sell-Side Liquidity**: Swing highs above current price (TP targets for long trades)
- **Buy-Side Liquidity**: Swing lows below current price (TP targets for short trades)

```
Liquidity Target Generation:
1. Extract swing highs/lows from direction data
2. Filter by position relative to current price
3. Sort by recency (most recent first)
4. Publish to Redis for execution service consumption
```

**Output Format**:
```json
{
  "symbol": "BTCUSDT",
  "direction": "bearish",
  "zones": [
    {
      "type": "resistance",
      "zone_type": "order_block",
      "high": 45000.0,
      "low": 44500.0,
      "strength": 0.75
    }
  ],
  "liquidity_targets": {
    "sell_side_liquidity": [
      {"price": 46000.0, "distance_pct": 2.5, "type": "swing_high", "index": 45}
    ],
    "buy_side_liquidity": [
      {"price": 43000.0, "distance_pct": 3.2, "type": "swing_low", "index": 38}
    ]
  }
}
```

---

## Service C: SMC Pattern Execution (5M Timeframe)

**Purpose**: Execute precise SMC entries within 4H liquidity zones using 5M structure analysis.

### Pattern Detection Hierarchy

**1. CHOCH (Change of Character) - REQUIRED**
- **Purpose**: Confirms structure change and provides swing point reference  
- **Mode**: Can be used as direct entry (`choch_as_direct_entry: true`) or confirmation only
- **Flow**: CHOCH confirms → Look for FVG/Order Block → Precise entry (or direct entry if enabled)
- **Entry Level**: Configurable via `choch_entry_level_pct` (default: 0.50)

**2. Fair Value Gap (FVG) - PRIMARY ENTRY** 
- **Formation**: 3-candle gap structure with institutional timing
- **Entry**: 60% mitigation of gap range (configurable via `fvg_entry_level_pct`)
- **Priority**: First valid FVG after extreme swing point within timing window
- **Zone Overlap**: Configurable via `fvg_require_liquidation_zone_touch` (default: false)

**3. Order Block - SECONDARY ENTRY** (Currently Disabled)
- **Formation**: Opposite candle before impulsive move with displacement validation
- **Entry**: 50% mitigation of Order Block body (configurable via `order_block_entry_level_pct`)
- **Impulsive Move**: Requires `order_block_min_impulsive` candles (default: 2), allows up to `order_block_max_opposite_in_move` opposite candles within the sequence (default: 1)
- **Displacement**: Movement from OB body to extreme point must be >= OB body × `order_block_displacement_mult`
- **Status**: Disabled by default (`order_block_enabled: false`)

---

### FVG Detection Pipeline

The FVG detection system uses a modular pipeline architecture with dedicated interfaces for each responsibility:

#### Pipeline Components

```
┌─────────────────────────────────────────────────────────────────┐
│                    FVG Detection Pipeline                        │
├─────────────────────────────────────────────────────────────────┤
│                                                                  │
│  1. FVG Filters (applied in sequence)                           │
│     ├── TimingFilter: FVG must be within timing window          │
│     ├── DirectionFilter: FVG direction must match trade side    │
│     └── ZoneOverlapFilter: FVG must overlap liquidation zone    │
│                    ↓                                             │
│  2. FVG Selector                                                 │
│     ├── FirstFVGSelector: Select oldest valid FVG               │
│     └── LastFVGSelector: Select newest valid FVG                │
│                    ↓                                             │
│  3. Entry Calculator                                             │
│     └── DefaultEntryCalculator: 60% into FVG (configurable)     │
│                    ↓                                             │
│  4. Entry Validator                                              │
│     └── OptimalZoneEntryValidator: Premium/discount validation  │
│                    ↓                                             │
│  5. Stop Loss Calculator                                         │
│     └── CHOCHBasedStopLossCalculator: SL behind protected swing │
│                                                                  │
└─────────────────────────────────────────────────────────────────┘
```

#### Interface Definitions

```go
// FVGFilter filters FVG zones based on specific criteria
type FVGFilter interface {
    Filter(zones []models.FVGZone) []models.FVGZone
}

// FVGSelector selects the best FVG from filtered candidates
type FVGSelector interface {
    Select(zones []models.FVGZone) *models.FVGZone
}

// FVGEntryCalculator calculates entry price for an FVG
type FVGEntryCalculator interface {
    Calculate(fvg models.FVGZone, entryLevelPct float64) float64
}

// FVGEntryValidator validates if entry price is within optimal zone
type FVGEntryValidator interface {
    IsValid(entryPrice float64, direction string, zoneLow, zoneHigh float64) bool
}

// FVGStopLossCalculator calculates stop loss for an FVG trade
type FVGStopLossCalculator interface {
    Calculate(fvg models.FVGZone, direction string, protectedSwing, slBuffer float64) float64
}
```

#### Timing Window Filter

FVGs are only valid within the momentum window between the extreme swing point and the last closed candle:

```
extremeSwingIdx <= fvgCandleIdx <= lastClosedCandleIdx (len(candles) - 2)
```

**Note**: The last candle (`len(candles) - 1`) is ignored as it's the developing candle.

#### Entry Price Validation

The entry price must be within the optimal zone based on direction:

| Direction | Requirement | Rationale |
|-----------|-------------|-----------|
| **Long (Bullish)** | Entry price ≤ Zone High | Buy at discount |
| **Short (Bearish)** | Entry price ≥ Zone Low | Sell at premium |

If the calculated FVG entry price (60% into the gap) falls outside the optimal zone, the FVG is rejected.

---

### Zone Entry Validation (Premium/Discount)

Before executing any trade, the system validates that the entry price is within the **correct zone** based on market direction. This ensures we buy at discount (for longs) and sell at premium (for shorts).

#### Validation Rules

| Direction | Requirement | Rationale |
|-----------|-------------|-----------|
| **Long (Bullish)** | Entry price ≤ Zone High | Buy at discount - within or below the zone |
| **Short (Bearish)** | Entry price ≥ Zone Low | Sell at premium - within or above the zone |

#### Visual Representation

```
BULLISH MARKET (Long Entry):
                                    
    Zone High ─────────────────── Entry must be AT or BELOW this level
         │                        ✅ Valid entry zone (discount)
         │    [LIQUIDATION ZONE]  
         │                        
    Zone Low ──────────────────── 
         │                        ✅ Also valid (penetrated into zone)
         ▼                        

BEARISH MARKET (Short Entry):
         ▲                        
         │                        ✅ Also valid (penetrated into zone)
    Zone High ─────────────────── 
         │                        
         │    [LIQUIDATION ZONE]  ✅ Valid entry zone (premium)
         │                        
    Zone Low ──────────────────── Entry must be AT or ABOVE this level
```

#### Implementation

```go
func validateEntryVsZone(direction, entryPrice, zoneLow, zoneHigh) bool {
    // Long: Entry must be <= zoneHigh (within or penetrated into zone - buying at discount)
    if direction == "long" && entryPrice > zoneHigh {
        return false  // Entry is above zone - not in discount area
    }
    // Short: Entry must be >= zoneLow (within or penetrated into zone - selling at premium)
    if direction == "short" && entryPrice < zoneLow {
        return false  // Entry is below zone - not in premium area
    }
    return true
}
```

#### Why This Matters

- **Institutional Logic**: Smart money accumulates at discount (for longs) and distributes at premium (for shorts)
- **Risk Management**: Entering within the zone provides better stop loss placement
- **Higher Probability**: Trades aligned with institutional order flow have higher success rates

---

## CHOCH Algorithm (Execution Service)

### Extreme Swing Point Detection Algorithm

The execution service uses a specific algorithm to find the **extreme swing point** (highest high or lowest low) within the analysis window. This is the foundation of CHOCH detection.

#### Algorithm: `findLowestSwingPoint` (for Bullish CHOCH)

```go
func findLowestSwingPoint(candles, startIdx, endIdx, lookback):
    lowestSwing = null
    
    // Iterate through candles, leaving room for lookback on both sides
    for i = startIdx + lookback to endIdx - lookback:
        current = candles[i]
        isSwingLow = true
        
        // Check if current candle LOW is lower than ALL surrounding candles
        for j = i - lookback to i + lookback:
            if j == i: continue
            if current.Low > candles[j].Low:
                isSwingLow = false
                break
        
        // If it's a valid swing low, check if it's the lowest we've found
        if isSwingLow:
            if lowestSwing == null OR current.Low < lowestSwing.Price:
                lowestSwing = {Index: i, Price: current.Low}
    
    return lowestSwing
```

#### Algorithm: `findHighestSwingPoint` (for Bearish CHOCH)

```go
func findHighestSwingPoint(candles, startIdx, endIdx, lookback):
    highestSwing = null
    
    // Iterate through candles, leaving room for lookback on both sides
    for i = startIdx + lookback to endIdx - lookback:
        current = candles[i]
        isSwingHigh = true
        
        // Check if current candle HIGH is higher than ALL surrounding candles
        for j = i - lookback to i + lookback:
            if j == i: continue
            if current.High < candles[j].High:
                isSwingHigh = false
                break
        
        // If it's a valid swing high, check if it's the highest we've found
        if isSwingHigh:
            if highestSwing == null OR current.High > highestSwing.Price:
                highestSwing = {Index: i, Price: current.High}
    
    return highestSwing
```

#### Key Points:

1. **Lookback Validation**: A candle is only a swing point if its high/low is greater/less than ALL candles within the lookback period on BOTH sides
2. **Extreme Selection**: Among all valid swing points, we select the one with the most extreme price (lowest low or highest high)
3. **Range**: The search is performed within `choch_analysis_candles` (e.g., 350 candles)
4. **Lookback Period**: Controlled by `choch_swing_lookback` (e.g., 15 candles)

#### Visual Example:

```
Lookback = 3, Finding LOWEST swing point

Candle Lows: [100, 98, 95, 92, 94, 96, 90, 88, 91, 93, 85, 87, 89]
                        ↑                  ↑              ↑
                       92                 88             85
                    (swing)            (swing)        (swing)
                                                    ↑ LOWEST = 85

Result: Extreme swing point at index 10, price 85
```

---

## Execution Service CHOCH Algorithm Logic

**Note**: This CHOCH algorithm is used by Service C (Execution) on the 5M timeframe. The Direction Service (Service A) uses a separate HTF CHOCH detection algorithm documented above.

### Core Algorithm Flow

#### **For BEARISH Market (HTF Direction):**

```go
Step 1: Find HIGHEST swing point among choch_analysis_candles (e.g., 350 candles)
        - Use swing point validation with choch_swing_lookback (e.g., 15 candles)
        - This is the EXTREME swing point (highest point in recent history)

Step 2: Find FIRST swing LOW prior to that highest swing point
        - Look backwards from highest swing point index
        - Find the first validated swing low that occurred BEFORE the highest swing
        - This is the TARGET swing point to be broken

Step 3: Find FIRST break after the extreme swing point
        - Scan candles AFTER the highest swing point chronologically
        - Look for first candle that closes BELOW the target swing low price
        - Stop at first break - ignore any subsequent breaks

Step 4: Validate timing of the first break
        - Check if first break occurred within choch_max_age_candles from current candle
        - If within age limit → Continue to confirmation validation
        - If too old → Swing point invalid, reject signal

Step 5: CHOCH Break Confirmation (NEW in v3.3)
        - If choch_confirmation_enabled = true, validate subsequent candles
        - Check next choch_confirmation_lookback candles (e.g., 5 candles) after break
        - Count how many candles respect the broken level (don't close above broken level)
        - Require minimum choch_confirmation_required_count (e.g., 3/5) to respect level
        - If confirmation passes → CHOCH confirmed, else → reject signal

Step 6: Set correct SL reference  
        - SL placed behind HIGHEST swing point (extreme swing)
        - NOT behind the target swing being broken
```

#### **For BULLISH Market (HTF Direction):**

```go  
Step 1: Find LOWEST swing point among choch_analysis_candles
        - This becomes the EXTREME swing point (lowest in recent history)

Step 2: Find FIRST swing HIGH prior to that lowest swing point
        - This becomes the TARGET swing point to be broken

Step 3: Find FIRST break after the extreme swing point  
        - Look for first candle that closes ABOVE the target swing high price

Step 4: Validate timing of the first break
        - Check if first break occurred within choch_max_age_candles from current candle
        - If within age limit → Continue to confirmation validation
        - If too old → Swing point invalid, reject signal

Step 5: CHOCH Break Confirmation (NEW in v3.3)
        - If choch_confirmation_enabled = true, validate subsequent candles
        - Check next choch_confirmation_lookback candles (e.g., 5 candles) after break
        - Count how many candles respect the broken level (don't close below broken level)  
        - Require minimum choch_confirmation_required_count (e.g., 3/5) to respect level
        - If confirmation passes → CHOCH confirmed, else → reject signal

Step 6: Set SL behind LOWEST swing point (extreme swing)
```

---

## First Break Only Principle (Execution CHOCH)

### The Revolutionary "First Break Only" Rule

```
CRITICAL PRINCIPLE: Only the FIRST break of a swing point matters.
Once a swing is broken, it becomes invalid forever - no second chances.
```

#### **Implementation Logic:**

```go
// Scan candles after extreme swing point
for i := extremeSwingPoint.Index + 1; i < len(candles); i++ {
    candle := candles[i]
    
    if breakCondition(candle, targetSwingPoint) {
        // Found FIRST break - this is the ONLY one that matters
        firstBreakIdx = i
        break // STOP scanning - no more breaks matter
    }
}

// Age validation on FIRST break only
if firstBreakIdx != -1 {
    candlesAgo := currentCandleIdx - firstBreakIdx
    if candlesAgo <= cfg.CHOCHMaxAgeCandles {
        // VALID: First break is recent enough
        return CHOCH_CONFIRMED  
    } else {
        // INVALID: First break too old, swing point is dead
        return CHOCH_REJECTED
    }
}

// No subsequent breaks are ever checked for this swing point
```

#### **Real Example:**

```
Symbol: 1000000MOGUSDT (from actual logs)

Extreme Swing (HIGHEST): 0.1717 @ Index 295 (21:45:00)
Target Swing (swing LOW): 0.1642 @ Index 255 (18:25:00)

First Break: Index 296 (21:50:00) - Price: 0.1636
Age: 202 candles ago (way too old, max_age=7)
Result: REJECTED ❌

Later breaks at indices 350, 400, 450, etc. → COMPLETELY IGNORED
(The swing point died when the first break aged out)
```

---

## Implementation Details (Execution CHOCH)

### New Helper Functions

#### **Extreme Swing Finders:**
```go
func findLowestSwingPoint(candles CandleSlice, startIdx, endIdx int, lookback int) (SwingPoint, bool)
// Finds the overall LOWEST swing point within a range
// Uses swing validation with lookback period

func findHighestSwingPoint(candles CandleSlice, startIdx, endIdx int, lookback int) (SwingPoint, bool)  
// Finds the overall HIGHEST swing point within a range
// Uses swing validation with lookback period
```

#### **Prior Swing Finders:**
```go
func findFirstSwingHighPriorTo(candles CandleSlice, beforeIdx int, lookback int) (SwingPoint, bool)
// Finds FIRST swing high looking backwards from beforeIdx
// Not highest - just the first one encountered going backwards

func findFirstSwingLowPriorTo(candles CandleSlice, beforeIdx int, lookback int) (SwingPoint, bool)
// Finds FIRST swing low looking backwards from beforeIdx  
// Not lowest - just the first one encountered going backwards
```

---

## CHOCH Result Data Structure

```go
// CHOCHResult stores:
result.ProtectedSwing = extremeSwingPoint.Price  // SL behind EXTREME swing  
result.SwingIndex = extremeSwingPoint.Index      // Location of extreme swing
result.SwingType = "swing_high"/"swing_low"      // Based on extreme swing type
result.BreakCandleIdxs = []int{firstBreakIdx}    // Only first break stored
result.BreakPrice = firstBreakCandle.Close       // First break price
```

---

## Entry, Stop Loss, and Take Profit

### Overview

The system uses **limit orders** for precise entry at optimal price levels, with **structural stop losses** placed at valid swing points and **take profits** at HTF liquidity targets. This ensures:

1. **Optimal Entry**: Enter at discount (longs) or premium (shorts) within institutional zones
2. **Structural Protection**: SL is behind a meaningful swing point
3. **Tight Risk**: Uses the nearest valid swing, not distant extreme swings
4. **No Fallbacks**: If no valid entry/SL exists, the pattern is rejected

---

### Entry Price Calculation

#### Entry Price Rules by Entry Type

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

#### FVG Entry Price Algorithm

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

#### Order Block Entry Price Algorithm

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

#### CHOCH Direct Entry Algorithm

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

#### Entry Price Validation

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

### Stop Loss Placement

All entry types follow the same principle: **SL at the latest valid swing point before the pattern**.

#### Stop Loss Rules by Entry Type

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

### Visual Examples

#### FVG Entry - Long Trade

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

#### Order Block Entry - Short Trade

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

#### CHOCH Direct Entry - Long Trade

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

### Pattern Rejection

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

### Take Profit Placement

Take profit is set at **HTF liquidity targets** (swing highs/lows from 4H timeframe):

| Direction | TP Target | Description |
|-----------|-----------|-------------|
| **Long** | Nearest swing HIGH above entry | Sell-side liquidity |
| **Short** | Nearest swing LOW below entry | Buy-side liquidity |

#### TP Calculation Flow

```
1. Liquidation Service generates liquidity targets from 4H swing points
2. For LONG trades: TP = nearest swing HIGH above entry (sell-side liquidity)
3. For SHORT trades: TP = nearest swing LOW below entry (buy-side liquidity)
4. Validate R:R meets minimum threshold (default: 3.0)
5. If no valid target found and allow_no_liquidity_target=true:
   → Use default R:R multiple (default_tp_risk_reward_multiple: 3.0)
6. Otherwise skip trade
```

#### TP Configuration

```yaml
# configs/service_execution.yaml
risk_management:
  min_risk_reward_ratio: 3.0              # Minimum R:R required
  max_tp_distance_pct: 20.0               # Maximum TP distance
  allow_no_liquidity_target: true         # Allow trades without HTF target
  default_tp_risk_reward_multiple: 3.0    # Default R:R when no target found
```

### Risk:Reward Validation

Trades are only executed if R:R meets the minimum threshold:

```go
riskReward = tpDistance / slDistance

if riskReward < minRiskRewardRatio {
    return skip  // Trade rejected: R:R too low
}
```

### Configuration Summary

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

## Algorithm Validation

### Real Trading Examples

#### **Example 1: THETAUSDT (Rejected)**
```
Market Direction: Bearish HTF
Extreme Swing (HIGHEST): 0.2158 @ Index 235 (16:30:00)
Target Swing (swing LOW): 0.2129 @ Index 228 (15:55:00)
First Break: 0.2063 @ Index 250 (12:50:00)
Age Check: 247 candles ago (> max_age: 7)
Result: REJECTED ❌ (too old)
```

#### **Example 2: 1000000MOGUSDT (Rejected)**  
```
Market Direction: Bearish HTF
Extreme Swing (HIGHEST): 0.1717 @ Index 295 (21:45:00)
Target Swing (swing LOW): 0.1642 @ Index 255 (18:25:00)  
First Break: 0.1636 @ Index 296 (21:50:00)
Age Check: 202 candles ago (> max_age: 7)
Result: REJECTED ❌ (too old)
```

#### **Example 3: Valid CHOCH (Hypothetical)**
```
Market Direction: Bullish HTF  
Extreme Swing (LOWEST): 44500.0 @ Index 180 (14:30:00)
Target Swing (swing HIGH): 44800.0 @ Index 175 (14:05:00)
First Break: 44850.0 @ Index 195 (15:15:00)  
Age Check: 5 candles ago (< max_age: 7)
Result: CONFIRMED ✅

Trade Setup:
- Entry: 44850.0 (break price)
- SL: 44450.0 (behind LOWEST swing + buffer)  
- Direction: Long (bullish CHOCH)
```

---

## Configuration Reference

### Complete CHOCH Configuration

```yaml
# configs/service_execution.yaml
strategy:
  smart_money_execution:
    # CHOCH Detection
    choch_enabled: true                          # Enable CHOCH algorithm
    choch_candles: 500                           # Candles to fetch from API (~50 hours of 5M data)
    choch_analysis_candles: 480                  # Candles to analyze
    choch_max_age_candles: 150                   # Max age of first break (150x5m = 12.5hrs)
    choch_swing_lookback: 5                      # Swing validation lookback (both sides)
    choch_timeframe: "5m"                        # CHOCH analysis timeframe
    
    # CHOCH Behavior
    choch_as_direct_entry: true                  # Use CHOCH for direct entry (fallback when no FVG/OB)
    choch_only_direct_entry: false               # If true, SKIP FVG/OB entirely - only use CHOCH direct entry
    choch_entry_level_pct: 0.50                  # Entry level (50% between swing and break)
    choch_require_liquidation_zone_touch: true   # Require break in liquidity zone
    
    # CHOCH Break Confirmation
    choch_confirmation_enabled: true             # Enable swing-based confirmation after break
    
    # Order Block Entry (Alternative to FVG)
    order_block_enabled: false                   # Enable Order Block pattern detection
    order_block_require_liquidation_zone_touch: false  # OB must be in liquidation zone
    order_block_entry_level_pct: 0.50            # 50% mitigation (entry within OB body)
    order_block_min_impulsive: 2                 # Minimum impulsive candles in the move
    order_block_max_lookback: 30                 # Maximum candles to look back for OB
    order_block_displacement_mult: 1.5           # Displacement must be >= this * OB body
    order_block_max_opposite_in_move: 1          # Max opposite candles allowed within impulsive move
    
    # Risk Management
    sl_type: "behind_candle"                     # Use pattern-specific SL
    sl_buffer_percent: 0.002                     # 0.2% SL buffer

# configs/shared.yaml  
risk_management:
  min_risk_reward_ratio: 3.0                     # Minimum R:R required (TP must be >= 3x SL distance)
  max_sl_distance_pct: 7.0                       # Maximum SL distance (skip trades beyond this)
  min_sl_distance_pct: 0.2                       # Minimum SL distance (skip noise trades)
  max_tp_distance_pct: 20.0                      # Maximum TP distance (skip if no target within this)
```

### Key Configuration Rules

```yaml
# CRITICAL: These values must be aligned
choch_candles: 500              # What we fetch
choch_analysis_candles: 480     # What we analyze  
# If mismatched: choch_candles=500, analysis=450 → wastes 50 candles per symbol

# Age validation prevents stale trades
choch_max_age_candles: 150      # Max 150 candles ago for valid break (12.5 hours on 5M)
# Too high (300+): Allows stale entries, poor timing
# Too low (10-20): Rejects too many valid opportunities  

# Swing validation ensures quality
choch_swing_lookback: 5         # 5-candle swing validation (both sides)

# Order Block impulsive move tolerance
order_block_max_opposite_in_move: 1  # Allow 1 opposite candle within impulsive sequence
# Set to 0 for strictly consecutive impulsive candles
# Set to 2+ for more lenient detection in choppy markets
```

---

## Risk Management

### HTF Liquidity-Based TP Calculation

**Purpose**: Set take profit at previous HTF swing points (liquidity targets) rather than fixed multipliers.

The system uses institutional SMC principles for TP targeting:

```
TP Calculation Flow:
1. Liquidation Service generates liquidity targets from 4H swing points
2. For LONG trades: TP = nearest swing HIGH above entry (sell-side liquidity)
3. For SHORT trades: TP = nearest swing LOW below entry (buy-side liquidity)
4. Validate R:R meets minimum threshold (default: 3.0)
5. Skip trade if no valid liquidity target found
```

#### Visual Example: Long Trade TP

```
                    [Swing High] ← TP Target (Sell-Side Liquidity)
                         │
                         │  TP Distance
                         │
    Entry Price ─────────┼─────────────────
                         │
                         │  SL Distance
                         │
    [Extreme Swing Low] ←┘  SL (behind protected swing)

R:R = TP Distance / SL Distance
Trade taken only if R:R >= min_risk_reward_ratio (3.0)
```

#### Visual Example: Short Trade TP

```
    [Extreme Swing High] ←┐  SL (behind protected swing)
                         │
                         │  SL Distance
                         │
    Entry Price ─────────┼─────────────────
                         │
                         │  TP Distance
                         │
                    [Swing Low] ← TP Target (Buy-Side Liquidity)
```

### Minimum Risk:Reward Enforcement

**Critical Rule**: Trades are SKIPPED if the R:R ratio doesn't meet the minimum threshold.

```yaml
# configs/shared.yaml
risk_management:
  min_risk_reward_ratio: 3.0    # TP must be >= 3x SL distance
  max_sl_distance_pct: 7.0      # Skip trades with SL > 7% from entry
  min_sl_distance_pct: 0.2      # Skip noise trades with SL < 0.2%
  max_tp_distance_pct: 20.0     # Skip if no target within 20%
```

#### Trade Skip Reasons

| Reason | Description |
|--------|-------------|
| `no_liquidity_target` | No valid swing high/low found for TP |
| `rr_below_minimum` | R:R ratio < min_risk_reward_ratio |
| `sl_exceeds_cap` | SL distance > max_sl_distance_pct |
| `sl_too_tight` | SL distance < min_sl_distance_pct |
| `tp_too_far` | TP distance > max_tp_distance_pct |

### Implementation Details

```go
// calculateSLTP in execution/service.go
func (s *Service) calculateSLTP(
    direction string,
    entryPrice float64,
    protectedSwing float64,
    liquidityTargets *repository.LiquidityTargets,
) (slPrice, tpPrice, riskReward float64, tpSource string, err error) {
    
    // 1. Calculate SL behind protected swing
    slPrice = calculateSL(direction, protectedSwing, slBuffer)
    slDistance := math.Abs(entryPrice - slPrice)
    
    // 2. Find TP from liquidity targets
    var tpTarget *repository.LiquidityTarget
    if direction == "long" {
        // Find nearest swing HIGH above entry
        for _, target := range liquidityTargets.SellSideLiquidity {
            if target.Price > entryPrice {
                tpTarget = &target
                break
            }
        }
    } else {
        // Find nearest swing LOW below entry
        for _, target := range liquidityTargets.BuySideLiquidity {
            if target.Price < entryPrice {
                tpTarget = &target
                break
            }
        }
    }
    
    // 3. Validate R:R
    if tpTarget == nil {
        return 0, 0, 0, "", errors.New("no_liquidity_target")
    }
    
    tpDistance := math.Abs(tpTarget.Price - entryPrice)
    riskReward = tpDistance / slDistance
    
    if riskReward < minRiskRewardRatio {
        return 0, 0, 0, "", fmt.Errorf("rr_below_minimum:%.1f<%.1f", riskReward, minRiskRewardRatio)
    }
    
    return slPrice, tpTarget.Price, riskReward, "liquidity_target", nil
}
```

### Trade Prioritization

When multiple valid trades are available, the system prioritizes by:

```yaml
# configs/service_execution.yaml
priority_type: "fill_rate"  # Options: "expectancy" or "fill_rate"
```

| Priority Type | Description |
|---------------|-------------|
| `fill_rate` | Entry price closest to current price (higher fill probability) |
| `expectancy` | Highest TP distance % (higher potential profit) |

---

## CHOCH Confirmation Validation
### Lower High / Higher Low Confirmation (v3.4)

**Confirms that buyers/sellers are losing power after the CHOCH break by requiring a failed attempt to exceed the extreme swing point.**

### Confirmation Logic

After a CHOCH break is detected, the algorithm looks for a swing point that confirms the reversal:

#### Algorithm Flow:

```
1. CHOCH Break Detected (Initial validation passes)
   ├── Age validation: candlesAgo <= choch_max_age_candles
   └── Break detection: price closes beyond target swing

2. Swing Confirmation Validation (if choch_confirmation_enabled)
   ├── For Bearish CHOCH:
   │   ├── Look for a SWING HIGH after the break
   │   ├── This swing high must be LOWER than the extreme swing high
   │   └── Confirms: Buyers failed to push higher (Lower High = bearish confirmation)
   │
   └── For Bullish CHOCH:
       ├── Look for a SWING LOW after the break
       ├── This swing low must be HIGHER than the extreme swing low
       └── Confirms: Sellers failed to push lower (Higher Low = bullish confirmation)

3. Final Decision
   ├── Swing confirmation found → CHOCH CONFIRMED
   └── No confirming swing OR swing exceeded extreme → CHOCH REJECTED
```

### Visual Example: Bearish CHOCH with Lower High Confirmation

```
        [HIGHEST Swing High] ← Extreme point (e.g., 100.00)
              /\
             /  \
            /    \
    [Swing Low]   \          ← Target swing broken
         ↓         \
    - - - - - - - - \- - - - ← Broken level
                     \
                      ● ← Break candle (closes below swing low)
                     /
                    /
        [NEW Swing High] ← Must be LOWER than 100.00 (e.g., 98.50)
                          ✅ Lower High = Buyers losing power = CONFIRMED
```

### Configuration Parameters

```yaml
# service_execution.yaml - CHOCH Confirmation Settings
strategy:
  smart_money_execution:
    # CHOCH Break Confirmation Settings
    # When enabled, requires a "lower high" (bearish) or "higher low" (bullish) to form after the break
    # This confirms that buyers/sellers are losing power and the reversal is real
    choch_confirmation_enabled: true         # Enable swing-based confirmation after break
    choch_swing_lookback: 5                  # Candles on each side for swing detection
```

### Practical Examples

#### Example 1: Bearish CHOCH with Lower High Confirmation
```
Extreme Swing High: 1.2600
Target Swing Low: 1.2500
Break Candle: Close at 1.2495 (✅ breaks below target swing low)

After break, looking for a swing high that is LOWER than 1.2600:
- New Swing High forms at 1.2580 (lower than 1.2600)
- ✅ Lower High confirmed = Buyers losing power

Result: CHOCH CONFIRMED ✅
```

#### Example 2: Bearish CHOCH with Failed Confirmation
```
Extreme Swing High: 1.2600
Target Swing Low: 1.2500
Break Candle: Close at 1.2495 (✅ breaks below target swing low)

After break, looking for a swing high that is LOWER than 1.2600:
- New Swing High forms at 1.2620 (HIGHER than 1.2600)
- ❌ Higher High = Buyers still strong

Result: CHOCH REJECTED ❌
```

#### Example 3: Bullish CHOCH with Higher Low Confirmation
```
Extreme Swing Low: 1.2400
Target Swing High: 1.2500
Break Candle: Close at 1.2505 (✅ breaks above target swing high)

After break, looking for a swing low that is HIGHER than 1.2400:
- New Swing Low forms at 1.2420 (higher than 1.2400)
- ✅ Higher Low confirmed = Sellers losing power

Result: CHOCH CONFIRMED ✅
```

### Benefits

1. **Momentum Confirmation**: Confirms that the opposing side is losing power
2. **Structure Validation**: Validates the trend reversal with a lower high/higher low
3. **False Break Reduction**: Eliminates CHOCH signals where price immediately reverses
4. **SMC Compliance**: Aligns with institutional trading principles (trend confirmation)

### Impact on Trading

- **Higher Quality Signals**: Only enters when reversal is confirmed by structure
- **Better Win Rate**: Filters out false breaks that would result in losses
- **Patience Required**: May miss some opportunities while waiting for confirmation
- **Stronger Setups**: Confirmed CHOCHs have higher probability of success

---

# Fair Value Gap (FVG) Algorithm
## Complete SMC FVG Implementation (v3.3)

**This section documents the complete Fair Value Gap algorithm that works in conjunction with the CHOCH detection above.**

---

## FVG Algorithm Overview

The Fair Value Gap (FVG) algorithm identifies imbalances in price action that represent institutional order flow inefficiencies, providing high-probability entry opportunities after CHOCH confirmation.

### Core SMC Principles Implemented:

1. **Institutional Flow Tracking**: FVGs mark areas where smart money moved aggressively
2. **Timing Precision**: Only FVGs within specific momentum windows are considered (extreme swing to last closed candle)
3. **Entry Optimization**: Configurable FVG selection (newest vs oldest) for strategy optimization
4. **Gap Validity**: Only unfilled gaps remain valid for trading
5. **Optimal Zone Entry**: Entry price must be within premium/discount zone

### FVG Selection Strategy (Configurable)

The algorithm supports two FVG selection strategies:

- **`"last"` (Default)**: Selects the **newest** (most recent) FVG
  - **Advantage**: Better entry proximity to current price action
  - **Use Case**: When you want entries closer to market momentum
  
- **`"first"`**: Selects the **oldest** (first detected) FVG  
  - **Advantage**: More established institutional zones
  - **Use Case**: When you prefer well-tested liquidity areas

**Configuration**: Set `fvg_selection_strategy: "first"` or `"last"` in `service_execution.yaml`

---

## FVG Detection Logic

### Bullish FVG (Support Zone)
```
Pattern: C1 → C2 → C3
Condition: C3.Low > C1.High (upward gap exists)
Requirements:
- C2 must be bullish candle (C2.Close > C2.Open)
- Gap size must exceed ATR threshold
- Gap must not be completely filled
```

### Bearish FVG (Resistance Zone)
```
Pattern: C1 → C2 → C3  
Condition: C1.Low > C3.High (downward gap exists)
Requirements:
- C2 must be bearish candle (C2.Close < C2.Open)
- Gap size must exceed ATR threshold
- Gap must not be completely filled
```

### Gap Size Validation
```go
minGapThreshold = ATR * cfg.MinGapATRPct
// Default: ATR * 0.30 (30% of ATR)
```

---

## Gap Testing (Validity Check)

A gap is only invalidated when price **completely crosses** through it, not just touches the edge.

### Gap Test Logic

```go
// Bullish FVG Test - Only invalid if HIGH crosses ABOVE entire gap
func isGapTestedBullish(candles, fvgCandleIdx, gapTop, gapBottom):
    for j := fvgCandleIdx + 1; j < len(candles); j++:
        if candles[j].High >= gapTop:  // Must cross ABOVE gap
            return true  // INVALID - gap completely crossed
    return false  // VALID - gap intact or only partially filled

// Bearish FVG Test - Only invalid if LOW crosses BELOW entire gap  
func isGapTestedBearish(candles, fvgCandleIdx, gapTop, gapBottom):
    for j := fvgCandleIdx + 1; j < len(candles); j++:
        if candles[j].Low <= gapBottom:  // Must cross BELOW gap
            return true  // INVALID - gap completely crossed
    return false  // VALID - gap intact or only partially filled
```

### Gap Validity States:
- **VALID**: Untouched or partially filled gaps
- **INVALID**: Completely crossed gaps

---

## Timing Window Filter

### SMC Timing Rule - FVGs Only Valid Within Momentum Window:

```go
// FVG must form: extremeSwingIdx <= fvgCandleIdx <= lastClosedCandleIdx
// Note: lastClosedCandleIdx = len(candles) - 2 (ignore developing candle)
if fvg.FVGCandleIdx >= extremeSwingIdx && fvg.FVGCandleIdx <= lastClosedCandleIdx {
    validFVGs = append(validFVGs, fvg) // ✅ ACCEPT
} else {
    // ❌ REJECT - Outside momentum window
}
```

**Important**: The timing window now extends from the extreme swing point to the **last closed candle** (not the CHOCH break candle). This allows FVGs that form after the CHOCH break to be considered, as long as they're not the developing candle.

### Timing Window Examples:

#### Bearish Market Setup:
```
Highest Swing (idx=100) → FVG1 (idx=120) → CHOCH Break (idx=160) → FVG2 (idx=180) → Current (idx=200)
                           ✅ VALID                                  ✅ VALID        ❌ INVALID (developing)
```

#### Bullish Market Setup:
```
Lowest Swing (idx=100) → FVG1 (idx=120) → CHOCH Break (idx=160) → FVG2 (idx=180) → Current (idx=200)
                          ✅ VALID                                  ✅ VALID        ❌ INVALID (developing)
```

### Rejection Reasons:
- **Before Extreme Swing**: "Not part of current institutional move"
- **Developing Candle**: "Candle not yet closed"

---

## FVG Selection Strategy

The algorithm selects the **oldest FVG** within the valid timing window that overlaps with the liquidation zone.

### Why Oldest FVG:

1. **Closest to Institutional Move**: First imbalance created by smart money
2. **Highest Momentum**: Maximum institutional flow velocity  
3. **Best Risk-Reward**: Closest to the source of the move
4. **Least Likely to be Filled**: Fresh institutional inefficiency

### Selection Process:
1. **Filter**: Only FVGs within valid timing window (extreme swing ↔ CHOCH break)
2. **Sort**: Chronological order (oldest first)
3. **Select**: First valid FVG that overlaps liquidation zone
4. **Validate**: Direction alignment and zone requirements

---

## Complete SMC Integration Flow

### CHOCH + FVG Trading Flow:

```
1. Market Analysis (Service A) → Direction: Bearish/Bullish
2. Liquidation Zone Detection (Service B) → Zones: Support/Resistance  
3. CHOCH Detection (Service C):
   ├─ Find Extreme Swing Point (highest/lowest)
   ├─ Find Target Swing Point (prior opposite swing)
   ├─ Detect First Break (structure reversal)
   └─ Validate Timing (max age check)
4. FVG Analysis (if CHOCH confirmed):
   ├─ Find all FVGs in candle history
   ├─ Apply FVG Filters (timing, direction, zone overlap)
   ├─ Select Best FVG (first or last based on strategy)
   ├─ Calculate Entry Price (60% mitigation)
   ├─ Validate Entry vs Zone (premium/discount)
   └─ Calculate Stop Loss (behind protected swing)
5. Order Execution:
   ├─ Place Limit Order at Entry Price
   ├─ Set Stop Loss behind Extreme Swing Point
   └─ Monitor for Fill and Management
```

### Integration Points:

1. **CHOCH Confirmation**: Provides protected swing for SL calculation
2. **Liquidation Zones**: FVGs must overlap with institutional zones
3. **Entry Calculation**: 60% into selected valid FVG (configurable)
4. **Entry Validation**: Must be within optimal zone (premium/discount)
5. **Risk Management**: SL at protected swing point from CHOCH

---

## Configuration Parameters

### FVG Settings in service_execution.yaml:
```yaml
strategy:
  smart_money_execution:
    # FVG Configuration
    fvg_enabled: true
    fvg_require_liquidation_zone_touch: false    # FVG does NOT need to be in liquidation zone
    fvg_entry_level_pct: 0.60                    # 60% mitigation into FVG
    fvg_selection_strategy: "first"              # "first" for oldest FVG, "last" for newest FVG
    fvg_min_gap_atr_pct: 0.70                    # Minimum gap size as % of ATR (70%)
    
    # CHOCH Integration (FVG requires CHOCH confirmation)
    choch_enabled: true
    choch_as_direct_entry: true                  # Use CHOCH as fallback when no FVG found
    choch_max_age_candles: 150                   # Maximum CHOCH age (150x5m = 12.5hrs)
    choch_analysis_candles: 480                  # Candles for 5M analysis
```

### ATR Configuration in Code:
```go
// fvg_analysis.go
DefaultFVGConfig() FVGConfig {
    return FVGConfig{
        MinGapATRPct: 0.30, // 30% of ATR - overridden by fvg_min_gap_atr_pct in config
        ATRPeriod:    20,   // 20-period ATR calculation
    }
}
```

---

## Real Example: ZROUSDT Analysis

### Market Setup:
- **Direction**: Bearish (from Service A)
- **Liquidation Zone**: [1.9206, 1.9469] (from Service B)
- **Extreme Swing**: 1.9976 @ idx=446 (highest swing)
- **CHOCH Break**: 1.9372 @ idx=448 (first break below target)

### FVG Analysis Process:
1. **Timing Window**: Candles 446-448 (very narrow - 2 candles)
2. **FVG Search**: Look for bearish FVGs at idx 446, 447, or 448
3. **Gap Validation**: Check ATR threshold and unfilled status
4. **Zone Overlap**: Must overlap with liquidation zone [1.9206, 1.9469]
5. **Entry Calculation**: If valid FVG found → 10% mitigation entry

---

## Technical Implementation Files

### Key Files:
- `internal/core/fvg_analysis.go` - Core FVG detection and gap testing
- `internal/core/fvg_detection.go` - FVG detection pipeline with modular components
- `internal/core/pattern_detection.go` - CHOCH + FVG integration orchestrator
- `internal/core/swing_analysis.go` - Swing point detection algorithms
- `internal/interfaces/services.go` - FVG interfaces (Filter, Selector, Calculator, Validator)
- `internal/models/fvg.go` - FVG data structures (FVGZone, FVGConfig, FVGEntryResult)
- `internal/models/liquidation.go` - Liquidation zone and liquidity target models
- `internal/repository/redis.go` - Redis data structures including LiquidityTargets
- `internal/services/direction/service.go` - Direction detection with HTF CHOCH
- `internal/services/liquidation/service.go` - Liquidation zone and liquidity target generation
- `internal/services/liquidation/zone_generators.go` - Modular zone generators (OTE, OB, FVG)
- `internal/services/execution/service.go` - Trade execution with HTF liquidity-based TP
- `configs/service_execution.yaml` - Execution service configuration
- `configs/service_liquidation.yaml` - Liquidation service configuration
- `configs/shared.yaml` - Shared configuration (risk management, direction cascade, symbols)

### FVG Detection Pipeline Components:
- `TimingFilter` - Filters FVGs by timing window (extreme swing to last closed candle)
- `DirectionFilter` - Filters FVGs by direction alignment
- `ZoneOverlapFilter` - Filters FVGs by liquidation zone overlap (when enabled)
- `FirstFVGSelector` / `LastFVGSelector` - Selects oldest or newest FVG
- `DefaultEntryCalculator` - Calculates entry price (60% into FVG)
- `OptimalZoneEntryValidator` - Validates entry is within premium/discount zone
- `CHOCHBasedStopLossCalculator` - Calculates SL behind protected swing

### Liquidity Target Components:
- `generateLiquidityTargets()` - Generates swing-based TP targets from direction data
- `LiquidityTargets` struct - Contains sell-side and buy-side liquidity arrays
- `LiquidityTarget` struct - Individual target with price, distance %, type, and index
- `calculateSLTP()` - Uses liquidity targets for TP with R:R validation

### Performance Notes:
- FVG analysis: O(n²) complexity for gap testing
- CHOCH detection: O(n) for swing point validation
- Liquidity target generation: O(n) for swing filtering and sorting
- Combined: Optimized with early exits and filtered processing
- Pipeline architecture allows easy extension and testing

---

## Related Documentation

- **[Architecture Overview](./architecture.md)** - System architecture and components
- **[Multi-Exchange Support](./multi-exchange.md)** - Adding new exchanges