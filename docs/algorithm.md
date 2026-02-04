# Smart Money Concept (SMC) Trading Algorithm

A microservices-based trading system implementing Smart Money Concept analysis for cryptocurrency futures trading on CoinDCX.

---

## Table of Contents

1. [Architecture Overview](#architecture-overview)
2. [Service A: Direction Determination](#service-a-direction-determination)
   - [Swing Point Detection Algorithm](#swing-point-detection-algorithm)
   - [Swing Subsequence Algorithm](#swing-subsequence-algorithm)
   - [Swing Filtering by Market Direction](#swing-filtering-by-market-direction)
3. [Service B: Liquidation Zone Identification](#service-b-liquidation-zone-identification)
   - [POI Zone Creation Algorithm](#poi-zone-creation-algorithm)
   - [Fibonacci Retracement POIs (Trending Markets)](#fibonacci-retracement-pois-trending-markets)
   - [Break of Structure (BOS) Detection (Legacy / Reference)](#break-of-structure-bos-detection-legacy--reference)
   - [Fair Value Gap (FVG) Detection](#fair-value-gap-fvg-detection)
4. [Service C: Trade Execution](#service-c-trade-execution)
   - [Reversal Pattern Detection](#reversal-pattern-detection)
   - [Execution by Market Type](#execution-by-market-type)
   - [Risk Management and Position Sizing](#risk-management-and-position-sizing)
5. [Core Modules Reference](#core-modules-reference)
6. [Configuration Reference](#configuration-reference)
7. [Data Flow and Pipeline](#data-flow-and-pipeline)

---

## 🚀 Enhanced Algorithms v2.0 (Structure Change Detection)

**NEW FEATURES**: The system now includes real-time structure break detection and adaptive zone management for improved market responsiveness.

### Real-Time Structure Break Detection (Service A)

**Purpose**: Monitor market structure changes in real-time and adapt direction detection accordingly.

**Algorithm**:
```go
1. Structure Break Monitoring
   - Track recent swing highs/lows (50 candle lookback)
   - Monitor for significant breaks (>0.3% beyond key levels)
   
2. Break Event Types
   - Bearish → Bullish: Close above recent high + 0.3%
   - Bullish → Bearish: Close below recent low - 0.3%
   
3. Transition Mode (3 candle confirmation)
   - Direction: "transitioning" 
   - Confidence: Reduced by 40%
   - Requirements: 2+ cascade levels for confirmation
   
4. Confirmation Process
   - Validate new direction with cascade detection
   - Confirm alignment with break event
   - Exit transition mode and restore confidence
```

**Configuration**:
```yaml
redis:
  structure_change_detection:
    enabled: true
    break_significance_pct: 0.3    # 0.3% minimum break
    confirmation_candles: 3        # 3 candle confirmation
    confidence_reduction: 0.4      # 40% confidence reduction
```

### Structure-Aware Zone Management (Service B)

**Purpose**: Generate relevant zones for current market structure and invalidate outdated zones.

**Zone Invalidation Rules**:
- **Structure Change**: Previous direction zones become invalid
- **Breakout Invalidation**: Zones that have been broken lose relevance

**New Zone Types After Structure Change**:

**Bearish → Bullish (Generate Support Zones)**:
```
1. Breakout Support Zone
   - Location: Area where resistance was broken
   - Type: "breakout_support"  
   - Confidence: 0.8 (high)
   
2. Recent Swing Low Zones  
   - Location: Last 2-3 respected swing lows
   - Type: "swing_low_support"
   - Confidence: 0.7 (medium)
   
3. Fibonacci Retracement Zones
   - Location: 61.8%-78.6% of new bullish moves  
   - Type: "fib_retracement_support"
   - Confidence: 0.7 (medium)
```

**Bullish → Bearish (Generate Resistance Zones)**:
```
1. Breakout Resistance Zone
   - Location: Area where support was broken
   - Type: "breakout_resistance"
   - Confidence: 0.8 (high)
   
2. Recent Swing High Zones
   - Location: Last 2-3 respected swing highs  
   - Type: "swing_high_resistance"
   - Confidence: 0.7 (medium)
   
3. Fibonacci Retracement Zones
   - Location: 61.8%-78.6% of new bearish moves
   - Type: "fib_retracement_resistance" 
   - Confidence: 0.7 (medium)
```

**Benefits**:
- ✅ Always trades with current market structure
- ✅ Invalidates outdated zones from previous market character  
- ✅ Higher probability zones (breakout areas become new support/resistance)
- ✅ Context-aware zone generation

---

## Architecture Overview

The system consists of Go services communicating via Redis (with optional MongoDB persistence for trade history used by the UI):

```
┌─────────────────────────────────────────────────────────────────────────────────┐
│                              MARKET DATA (CoinDCX API)                          │
│                                  Real-time OHLCV                                │
└─────────────────────────────────────────────────────────────────────────────────┘
                                        │
         ┌──────────────────────────────┼──────────────────────────────┐
         │                              │                              │
         ▼                              ▼                              ▼
┌─────────────────────┐     ┌─────────────────────┐     ┌─────────────────────┐
│   SERVICE A         │     │   SERVICE B         │     │   SERVICE C         │
│   Direction         │────▶│   Liquidation / POI  │────▶│   Execution         │
│                     │     │                     │     │                     │
│ • Configurable      │     │ • Configurable      │     │ • Configurable      │
│   timeframe candles │     │   timeframe candles │     │   execution         │
│ • N candle window   │     │ • POI zones         │     │   timeframe candles │
│ • Swing Subsequence │     │ • Fib POIs / FVG     │     │ • Pattern detection │
│ • Configurable      │     │ • Configurable      │     │ • Order execution   │
│   interval          │     │   interval          │     │ • Configurable      │
│                     │     │                     │     │   interval          │
└─────────────────────┘     └─────────────────────┘     └─────────────────────┘
         │                           │                           │
         └───────────────────────────┴───────────────────────────┘
                                     │
                              ┌──────┴──────┐
                              │    Redis    │
                              │   Pub/Sub   │
                              └─────────────┘
                                     │
                              ┌──────┴──────┐
                              │   MongoDB   │
                              │ Trade Store │
                              └─────────────┘
```

### Service Responsibilities

| Service | Timeframe | Interval | Input | Output |
|---------|-----------|----------|-------|--------|
| **A: Direction** | Configurable (default: 4h) | Configurable (default: 10 min) | Raw candles | Direction + Filtered swings |
| **B: Liquidation** | Configurable (default: 4h) | Configurable (default: 10 min) | Direction data | POI zones (Fib in trending, wick zones in ranged) + optional FVG zones |
| **C: Execution** | Configurable (default: 15m) | Configurable (default: 3 min) | POI zones | Trade orders |

### Service D: Order Manager (safety)

Service D periodically fetches **open** futures orders from CoinDCX and cancels any that are still open beyond a configured age. See:

- `cmd/service_d/main.go`
- `internal/services/order_manager/service.go`

---

## Service A: Direction Determination

**File**: `internal/services/direction/service.go`

**Purpose**: Analyzes market structure to determine trend direction (bullish, bearish, or ranged) and filters swing points accordingly.

### Swing Point Detection Algorithm

**File**: `internal/core/swing_analysis.go` → `FindSwingPoints()`

A swing point is a local extremum in price action. The algorithm identifies:

- **Swing High**: A candle whose high is greater than all candles within the lookback period on BOTH sides
- **Swing Low**: A candle whose low is less than all candles within the lookback period on BOTH sides

#### Algorithm Pseudocode

```go
// FindSwingPoints detects swing highs and swing lows in the candle data.
// A swing high is a candle whose high is greater than all candles within lookback on both sides.
// A swing low is a candle whose low is less than all candles within lookback on both sides.
func FindSwingPoints(candles CandleSlice, cfg SwingConfig) (swingHighs, swingLows []SwingPoint) {
	n := len(candles)

	// Need at least lookback*2 + 1 candles for swing detection
	minCandles := cfg.Lookback*2 + 1
	if n < minCandles {
		return nil, nil
	}

	// Calculate ATR for manipulation detection
	var atr []float64
	if cfg.FilterManipulation {
		atr = CalculateATR(candles, 14)
	}

	// Pre-compute effective highs and lows for all candles
	effectiveHighs := make([]float64, n)
	effectiveLows := make([]float64, n)

	for i := 0; i < n; i++ {
		candle := &candles[i]
		if cfg.FilterManipulation && atr != nil && !math.IsNaN(atr[i]) {
			effectiveHighs[i], effectiveLows[i] = GetEffectiveHighLow(
				candle,
				atr[i],
				cfg.ManipulationWickThreshold,
				cfg.ManipulationATRMultiplier,
			)
		} else {
			effectiveHighs[i] = candle.High
			effectiveLows[i] = candle.Low
		}
	}

	// Find swing points
	for i := cfg.Lookback; i < n-cfg.Lookback; i++ {
		currentHigh := effectiveHighs[i]
		currentLow := effectiveLows[i]

		// Check for swing high
		isSwingHigh := true
		for j := -cfg.Lookback; j <= cfg.Lookback; j++ {
			if j != 0 && currentHigh < effectiveHighs[i+j] {
				isSwingHigh = false
				break
			}
		}
		if isSwingHigh {
			swingHighs = append(swingHighs, SwingPoint{Index: i, Price: currentHigh})
		}

		// Check for swing low
		isSwingLow := true
		for j := -cfg.Lookback; j <= cfg.Lookback; j++ {
			if j != 0 && currentLow > effectiveLows[i+j] {
				isSwingLow = false
				break
			}
		}
		if isSwingLow {
			swingLows = append(swingLows, SwingPoint{Index: i, Price: currentLow})
		}
	}

	return swingHighs, swingLows
}
```

#### Visual Example

```
Price
  │
  │    ┌──┐ Swing High (higher than 3 candles on each side)
  │   ╱    ╲
  │  ╱      ╲          ┌──┐
  │ ╱        ╲        ╱    ╲
  │╱          ╲      ╱      ╲
  │            ╲    ╱        ╲
  │             ╲  ╱          ╲
  │              ╲╱            ╲
  │              Swing Low      ╲
  │              (lower than     ╲
  │               3 candles       ╲
  │               on each side)
  └───────────────────────────────────▶ Time
     [1][2][3][4][5][6][7][8][9][10]
                 ▲
                 Swing Low at index 4
```

---

### Swing Subsequence Algorithm

**File**: `internal/core/swing_analysis.go` → `analyze_market_structure()`

The Swing Subsequence algorithm classifies market direction by finding the **Longest Increasing Subsequence (LIS)** and **Longest Decreasing Subsequence (LDS)** in raw swing point prices.

#### Core Concept

Instead of calculating slopes or deltas, this algorithm analyzes the **structure of swing sequences**:

- **BULLISH**: If both swing highs AND swing lows form increasing sequences (Higher Highs + Higher Lows)
- **BEARISH**: If both swing highs AND swing lows form decreasing sequences (Lower Highs + Lower Lows)
- **RANGED**: No clear directional pattern in swing sequences

#### Algorithm Steps

```
┌────────────────────────────────────────────────────────────────────────────────┐
│ STEP 1: DETECT RAW SWING POINTS                                                │
├────────────────────────────────────────────────────────────────────────────────┤
│                                                                                │
│   Input: N candles of configurable timeframe data (configured via              │
│          redis.direction_detection_cascade and redis.analysis_timeframe)     │
│   Output: List of swing_highs, List of swing_lows                              │
│                                                                                │
│   swing_highs = [(idx1, price1), (idx2, price2), ...]                          │
│   swing_lows = [(idx1, price1), (idx2, price2), ...]                           │
│                                                                                │
│   Minimum swings required: min_swings_required (default: 3) for each           │
│                                                                                │
└────────────────────────────────────────────────────────────────────────────────┘
                                       │
                                       ▼
┌────────────────────────────────────────────────────────────────────────────────┐
│ STEP 2: FIND LONGEST SUBSEQUENCES                                              │
├────────────────────────────────────────────────────────────────────────────────┤
│                                                                                │
│   For swing HIGH prices [p1, p2, p3, ...]:                                     │
│   - Find LIS (Longest Increasing Subsequence) → Higher Highs pattern           │
│   - Find LDS (Longest Decreasing Subsequence) → Lower Highs pattern            │
│                                                                                │
│   For swing LOW prices [p1, p2, p3, ...]:                                      │
│   - Find LIS → Higher Lows pattern                                             │
│   - Find LDS → Lower Lows pattern                                              │
│                                                                                │
│   Uses dynamic programming O(n²) for accuracy                                  │
│                                                                                │
└────────────────────────────────────────────────────────────────────────────────┘
                                       │
                                       ▼
┌────────────────────────────────────────────────────────────────────────────────┐
│ STEP 3: CALCULATE THRESHOLDS                                                   │
├────────────────────────────────────────────────────────────────────────────────┤
│                                                                                │
│   threshold_highs = max(2, num_highs × subsequence_threshold_pct / 100)        │
│   threshold_lows = max(2, num_lows × subsequence_threshold_pct / 100)          │
│                                                                                │
│   Example with 6 swing highs and 50% threshold:                                │
│   - threshold_highs = max(2, 6 × 0.5) = 3                                      │
│   - Need at least 3 highs in increasing/decreasing sequence                    │
│                                                                                │
└────────────────────────────────────────────────────────────────────────────────┘
                                       │
                                       ▼
┌────────────────────────────────────────────────────────────────────────────────┐
│ STEP 4: CLASSIFY DIRECTION                                                     │
├────────────────────────────────────────────────────────────────────────────────┤
│                                                                                │
│   is_bullish = LIS(highs) >= threshold AND LIS(lows) >= threshold              │
│   is_bearish = LDS(highs) >= threshold AND LDS(lows) >= threshold              │
│                                                                                │
│   if is_bullish and not is_bearish:                                            │
│       direction = "bullish"    # Higher Highs + Higher Lows                    │
│   elif is_bearish and not is_bullish:                                          │
│       direction = "bearish"    # Lower Highs + Lower Lows                      │
│   elif is_bullish and is_bearish:                                              │
│       → CONFLICT: Use tiebreaker (see Step 5)                                  │
│   else:                                                                        │
│       direction = "ranged"     # Mixed or insufficient patterns                │
│                                                                                │
└────────────────────────────────────────────────────────────────────────────────┘
                                       │
                                       ▼
┌────────────────────────────────────────────────────────────────────────────────┐
│ STEP 5: TIEBREAKER (only if BOTH bullish AND bearish conditions met)           │
├────────────────────────────────────────────────────────────────────────────────┤
│                                                                                │
│   Calculate percentage delta from first to last swing point:                   │
│   delta_highs = (last_high - first_high) / first_high × 100                    │
│   delta_lows = (last_low - first_low) / first_low × 100                        │
│                                                                                │
│   1. Check threshold (default: 3%):                                            │
│      if |delta_highs| < 3% OR |delta_lows| < 3%:                               │
│          → INCONCLUSIVE: Move to next cascade config                           │
│                                                                                │
│   2. If both deltas meet threshold, determine direction:                       │
│      if delta_highs > 0 AND delta_lows > 0:                                    │
│          direction = "bullish"    # Both trending up                           │
│      elif delta_highs < 0 AND delta_lows < 0:                                  │
│          direction = "bearish"    # Both trending down                         │
│      else:                                                                     │
│          direction = "ranged"     # Mixed signals                              │
│                                                                                │
└────────────────────────────────────────────────────────────────────────────────┘
```

#### Example: Bearish Classification

```
📈 Raw Swing Highs:
  High #1: 19.29 at index 10    ┐
  High #2: 18.59 at index 20    │ LDS = [1,2,3,4,5] = 5 elements
  High #3: 18.20 at index 38    │ (decreasing: 19.29 > 18.59 > 18.20 > 17.92 > 17.92)
  High #4: 17.92 at index 51    │
  High #5: 17.92 at index 52    ┘
  High #6: 18.00 at index 64    ← Not in LDS (breaks decreasing pattern)

📉 Raw Swing Lows:
  Low #1: 17.81 at index 5      ┐
  Low #2: 17.75 at index 26     │ LDS = [1,2,3,4] = 4 elements
  Low #3: 17.71 at index 32     │ (decreasing: 17.81 > 17.75 > 17.71 > 17.09)
  Low #4: 17.09 at index 45     ┘
  Low #5: 17.56 at index 56     ← Not in LDS (higher than 17.09)
  Low #6: 17.56 at index 57

With 6 highs and 6 lows, threshold = 3 (50% of 6):
  - LDS(highs) = 5 >= 3 ✓
  - LDS(lows) = 4 >= 3 ✓
  → BEARISH (Lower Highs + Lower Lows)
```

#### Configuration Parameters

| Parameter | Config Path | Default | Description |
|-----------|-------------|---------|-------------|
| `direction_detection_cascade` | `redis.direction_detection_cascade` | `[[120, 5], [70, 3], [30, 3]]` | List of `[candles, lookback]` configs to try in sequence |
| `min_swings_required` | `redis.min_swings_required` | 3 | Min swing highs AND lows required for direction analysis |
| `subsequence_threshold_pct` | `redis.subsequence_threshold_pct` | 50.0 | Min % of swings that must form LIS/LDS for trend |
| `tiebreaker_delta_threshold_pct` | `redis.tiebreaker_delta_threshold_pct` | 3.0 | Min % delta for tiebreaker to be conclusive |
| `analysis_timeframe` | `redis.analysis_timeframe` | "4h" | Timeframe for market structure analysis |

#### Cascading Direction Detection

The system uses a **cascading approach** to determine market direction:

1. **First**: Try 120 candles with lookback 5 (widest view)
2. **Second**: If ranged, try 70 candles with lookback 3 (medium view)
3. **Third**: If still ranged, try 30 candles with lookback 3 (narrow view)

This ensures the system can detect trends at different scales. A market may appear ranged on the 120-candle view but show a clear trend on the 30-candle view.

```text
┌─────────────────────────────────────────────────────────────┐
│  CASCADE #1: 120 candles, lookback 5                        │
│  ├─ Found BULLISH/BEARISH? → Use this result, STOP          │
│  ├─ Tiebreaker INCONCLUSIVE? → Continue to next cascade     │
│  └─ Found RANGED? → Continue to next cascade                │
├─────────────────────────────────────────────────────────────┤
│  CASCADE #2: 70 candles, lookback 3                         │
│  ├─ Found BULLISH/BEARISH? → Use this result, STOP          │
│  ├─ Tiebreaker INCONCLUSIVE? → Continue to next cascade     │
│  └─ Found RANGED? → Continue to next cascade                │
├─────────────────────────────────────────────────────────────┤
│  CASCADE #3: 30 candles, lookback 3                         │
│  └─ Use this result (BULLISH/BEARISH/RANGED)                │
└─────────────────────────────────────────────────────────────┘
```

#### Manipulation Candle Filter

**Problem**: Some candles have extreme wicks caused by stop hunts, liquidation cascades, or market manipulation. Using the full high/low of these candles distorts swing point detection.

**Solution**: Identify manipulation candles and use their **body** (open/close) instead of full **range** (high/low) for swing calculations.

**Definition of Manipulation Candle**:
- Wick ratio > 65% of total range (combined upper + lower wick)
- Candle range ≥ 3× ATR (abnormally large)

```text
Normal Candle:              Manipulation Candle:
    │                            │
   ─┼─ high                     ─┼─ high (ignored)
    │                            │
   ┌┴┐                          │   ← upper wick > 65%
   │ │ body                     ┌┴┐
   └┬┘                          │ │ body ← USE THIS
    │                           └┬┘
   ─┼─ low                       │   ← lower wick > 65%
    │                           ─┼─ low (ignored)

   Use high/low               Use body (open/close)
```

**Configuration**:
```yaml
redis:
  manipulation_filter_enabled: true   # Enable/disable filter
  manipulation_wick_threshold: 0.65   # Wick % threshold (65%)
  manipulation_atr_multiplier: 3.0    # Range must be ≥ 3× ATR
```

#### Why Swing Subsequence?

1. **Structural clarity**: Directly measures HH/HL (bullish) or LH/LL (bearish) patterns
2. **Noise resistance**: LIS/LDS algorithms naturally filter out temporary reversals
3. **Configurable sensitivity**: Threshold percentage controls how strict the pattern must be
4. **No time dependency**: Doesn't rely on candle duration calculations
5. **Manipulation resistance**: Filters out extreme wicks from stop hunts

#### Tiebreaker Logic

When **both** bullish (LIS) and bearish (LDS) conditions are simultaneously met (a conflict), the algorithm uses a **first-to-last delta tiebreaker**:

**Delta Calculation** (as percentage):
```
delta_highs = (last_swing_high - first_swing_high) / first_swing_high × 100
delta_lows = (last_swing_low - first_swing_low) / first_swing_low × 100
```

**Threshold Requirement** (default: 3%):
- Both `|delta_highs|` AND `|delta_lows|` must exceed the threshold for a conclusive result
- If either delta is below 3%, the tiebreaker is **inconclusive** → move to next cascade

**Direction Determination**:
| delta_highs | delta_lows | Result |
|-------------|------------|--------|
| > 0 (up)    | > 0 (up)   | BULLISH |
| < 0 (down)  | < 0 (down) | BEARISH |
| Mixed       | Mixed      | RANGED |

**Example**:
```
First swing high: $100.00    Last swing high: $98.89
First swing low:  $95.00     Last swing low:  $85.67

delta_highs = (98.89 - 100.00) / 100.00 × 100 = -1.11%
delta_lows  = (85.67 - 95.00) / 95.00 × 100 = -9.83%

Check threshold (3%):
  |delta_highs| = 1.11% < 3% → DOES NOT meet threshold
  |delta_lows|  = 9.83% > 3% → Meets threshold

Result: TIEBREAKER INCONCLUSIVE → Try next cascade configuration
```

**Why use a threshold?**
- Small deltas (< 3%) indicate the market hasn't moved significantly in either direction
- This prevents false signals from minor price fluctuations
- Ensures the tiebreaker only fires when there's meaningful price movement

---

### Swing Filtering by Market Direction

**File**: `internal/core/swing_analysis.go` → `ApplyBullishCriteria()`, `ApplyBearishCriteria()`

After determining the market direction, swing points are filtered to identify **significant** levels:

| Direction | Filtering Applied | Valid Highs | Valid Lows |
|-----------|-------------------|-------------|------------|
| **BULLISH** | Yes | Higher Highs (each > ALL previous) | Unbroken lows (no subsequent break) |
| **BEARISH** | Yes | Unbroken highs (no subsequent break) | Lower Lows (each < ALL previous) |
| **RANGED** | No | Raw swings (all detected) | Raw swings (all detected) |

#### Bullish Market Filtering

```go
// ApplyBullishCriteria filters swings for bullish market structure.
// Bullish highs: each high must be higher than ALL previous swing highs.
// Bullish lows: must not be broken by any subsequent candle.
func ApplyBullishCriteria(candles CandleSlice, swingHighs, swingLows []SwingPoint) (bullishHighs, bullishLows []SwingPoint) {
	// Filter swing highs: each must be higher than ALL previous swing highs
	for i, sh := range swingHighs {
		isValid := true
		for j := 0; j < i; j++ {
			if swingHighs[j].Price > sh.Price {
				isValid = false
				break
			}
		}
		if isValid {
			bullishHighs = append(bullishHighs, sh)
		}
	}

	// Filter swing lows: must not be broken by subsequent candles
	for _, sl := range swingLows {
		unbroken := true
		for checkIdx := sl.Index + 1; checkIdx < len(candles); checkIdx++ {
			if candles[checkIdx].Low < sl.Price {
				unbroken = false
				break
			}
		}
		if unbroken {
			bullishLows = append(bullishLows, sl)
		}
	}

	return bullishHighs, bullishLows
}
```

**Visual Explanation - Bullish Filtering**:

```
Price                                              
  │                                           ✓ Valid HH (highest so far)
  │                                          ╱╲
  │                               ✓ Valid HH╱  ╲
  │                              ╱╲        ╱    ╲
  │                    ✓ Valid ╱  ╲      ╱      ╲
  │           ✓ Valid ╱╲     ╱    ╲    ╱        ╲
  │          ╱╲     ╱  ╲   ╱      ╲  ╱          ╲
  │         ╱  ╲   ╱    ╲ ╱ ✗     ╲╱            ╲
  │        ╱    ╲ ╱      ╲ Lower                 ╲
  │       ╱      ╲        than                    ╲
  │      ╱       ╲        previous                 ╲
  │     ╱    ✓ Unbroken support                     ╲
  │    ╱     (no subsequent candle broke below)      ╲
  │   ╱                                               ╲
  └───────────────────────────────────────────────────────▶ Time

  Legend:
  ✓ Valid - Included in filtered swings
  ✗ Invalid - Excluded (not Higher High)
```

#### Bearish Market Filtering

```go
// ApplyBearishCriteria filters swings for bearish market structure.
// Bearish highs: must not be broken by any subsequent candle.
// Bearish lows: each low must be lower than ALL previous swing lows.
func ApplyBearishCriteria(candles CandleSlice, swingHighs, swingLows []SwingPoint) (bearishHighs, bearishLows []SwingPoint) {
	// Filter swing highs: must not be broken by subsequent candles
	for _, sh := range swingHighs {
		unbroken := true
		for checkIdx := sh.Index + 1; checkIdx < len(candles); checkIdx++ {
			if candles[checkIdx].High > sh.Price {
				unbroken = false
				break
			}
		}
		if unbroken {
			bearishHighs = append(bearishHighs, sh)
		}
	}

	// Filter swing lows: each must be lower than ALL previous swing lows
	for i, sl := range swingLows {
		isValid := true
		for j := 0; j < i; j++ {
			if swingLows[j].Price < sl.Price {
				isValid = false
				break
			}
		}
		if isValid {
			bearishLows = append(bearishLows, sl)
		}
	}

	return bearishHighs, bearishLows
}
```

**Visual Explanation - Bearish Filtering**:

```
Price
  │  ╲
  │   ╲    ✓ Unbroken resistance
  │    ╲  ╱╲  (no subsequent candle broke above)
  │     ╲╱  ╲                    ✗ Broken
  │          ╲    ✓ Unbroken   ╱╲   later
  │           ╲  ╱╲           ╱  ╲
  │            ╲╱  ╲         ╱    ╲
  │                 ╲       ╱      ╲
  │                  ╲     ╱        ╲
  │                   ╲   ╱ ✗ Not    ╲ ✓ Valid LL
  │                    ╲ ╱  lowest    ╲  (lowest so far)
  │                     ╲    yet       ╲
  │                    ╱╲               ╲
  │                   ╱  ╲               ╲
  │            ✓ Valid LL                 ╲
  │            (lowest so far)
  └───────────────────────────────────────────▶ Time

  Legend:
  ✓ Valid - Included in filtered swings
  ✗ Invalid - Excluded
```

---

### Redis Output from Service A

Service A publishes direction data with key format: `PREFIX:direction:{symbol}`

```json
{
  "symbol": "BTCUSDT",
  "direction": "bullish",
  "timestamp": "2026-01-25T12:00:00Z",
  "timeframe": "4h",
  "candles_analyzed": 70,
  "filtered_highs": [
    {"index": 10, "price": 42500.0},
    {"index": 25, "price": 43200.0},
    {"index": 45, "price": 44100.0}
  ],
  "filtered_lows": [
    {"index": 15, "price": 41800.0},
    {"index": 30, "price": 42100.0}
  ],
  "last_candle": {
    "timestamp": "2026-01-25T12:00:00",
    "open": 44000.0,
    "high": 44150.0,
    "low": 43950.0,
    "close": 44100.0,
    "volume": 1250.5
  }
}
```

---

## Service B: Liquidation Zone Identification

**File**: `internal/services/liquidation/service.go`

**Purpose**: Identifies Point of Interest (POI) zones where smart money is likely to place orders.

### POI Zone Creation Algorithm

**File**: `internal/core/poi_zones.go` → `create_poi_zones_from_swings()`

POI zones are price ranges derived from swing candles where institutional orders are likely concentrated.

#### Zone Selection Logic

```
┌────────────────────────────────────────────────────────────────────────────────┐
│                           POI ZONE SELECTION                                   │
├────────────────────────────────────────────────────────────────────────────────┤
│                                                                                │
│  1. RESISTANCE ZONES (from swing highs):                                       │
│     - Sort all swing highs by PRICE (descending - highest first)               │
│     - Select TOP N (default: 2) highest swing highs                            │
│     - Create resistance zone from each candle                                  │
│                                                                                │
│  2. SUPPORT ZONES (from swing lows):                                           │
│     - Sort all swing lows by PRICE (ascending - lowest first)                  │
│     - Select BOTTOM N (default: 2) lowest swing lows                           │
│     - Create support zone from each candle                                     │
│                                                                                │
└────────────────────────────────────────────────────────────────────────────────┘
```

#### Zone Boundary Calculation by Direction

The zone boundaries differ based on market direction:

> Note: In the current Go Service B implementation, **ranged** markets use these swing-derived wick zones. **Trending** markets use the Fibonacci retracement POI bands documented below.

```
┌────────────────────────────────────────────────────────────────────────────────┐
│                    BULLISH / BEARISH MARKETS                                   │
│                    (Full Candle Range Zones)                                   │
├────────────────────────────────────────────────────────────────────────────────┤
│                                                                                │
│  Resistance Zone:                         Support Zone:                        │
│                                                                                │
│      zone_high = candle.high                  zone_high = candle.high          │
│           ┌─────────────┐                          ┌─────────────┐             │
│           │  UPPER WICK │                          │             │             │
│           ├─────────────┤                          │    BODY     │             │
│           │             │                          │             │             │
│           │    BODY     │                          ├─────────────┤             │
│           │             │                          │  LOWER WICK │             │
│           ├─────────────┤                          └─────────────┘             │
│           │  LOWER WICK │                      zone_low = candle.low           │
│           └─────────────┘                                                      │
│      zone_low = candle.low                                                     │
│                                                                                │
│  Full candle range provides wider zones for trending markets                   │
│                                                                                │
└────────────────────────────────────────────────────────────────────────────────┘

┌────────────────────────────────────────────────────────────────────────────────┐
│                         RANGED MARKETS                                         │
│                    (Wick-Only Precision Zones)                                 │
├────────────────────────────────────────────────────────────────────────────────┤
│                                                                                │
│  Resistance Zone (Upper Wick):            Support Zone (Lower Wick):           │
│                                                                                │
│      zone_high = candle.high                                                   │
│           ┌─────────────┐                          ┌─────────────┐             │
│           │  UPPER WICK │ ← Resistance             │             │             │
│           │  zone_low = │   Zone                   │    BODY     │             │
│           │  max(O, C)  │                          │             │             │
│           ├═════════════┤                          ├═════════════┤             │
│           │             │                          │  min(O, C)  │ ← Support   │
│           │    BODY     │                          │  = zone_high│   Zone      │
│           │             │                          │  LOWER WICK │             │
│           ├─────────────┤                          └─────────────┘             │
│           │  LOWER WICK │                      zone_low = candle.low           │
│           └─────────────┘                                                      │
│                                                                                │
│  Wick-only zones are tighter, representing precise rejection areas             │
│                                                                                │
│  RATIONALE:                                                                    │
│  - Upper wick = Area where SELLERS rejected higher prices                      │
│  - Lower wick = Area where BUYERS rejected lower prices                        │
│  - In ranged markets, these wick areas are more significant                    │
│                                                                                │
└────────────────────────────────────────────────────────────────────────────────┘
```

#### Algorithm Implementation

```go
// CreatePOIZonesFromSwings creates POI zones from swing candles.
//
// Zone logic by market direction:
// - Bullish/Bearish: Full candle range (low to high) for broader zones
// - Ranged: Wick ranges only for tighter, more precise zones
//   - Resistance: Upper wick [max(open, close), high] - seller rejection
//   - Support: Lower wick [low, min(open, close)] - buyer rejection
func CreatePOIZonesFromSwings(
	candles CandleSlice,
	swingHighs, swingLows []SwingPoint,
	maxResistanceZones, maxSupportZones int,
	direction string,
) []POIZone {
	var poiZones []POIZone
	useWickZones := direction == "ranged"

	// Select top N swing highs (highest prices) for resistance zones
	if len(swingHighs) > 0 {
		// Sort by price descending
		sortedHighs := make([]SwingPoint, len(swingHighs))
		copy(sortedHighs, swingHighs)
		sort.Slice(sortedHighs, func(i, j int) bool {
			return sortedHighs[i].Price > sortedHighs[j].Price
		})

		limit := maxResistanceZones
		if limit > len(sortedHighs) {
			limit = len(sortedHighs)
		}
		topHighs := sortedHighs[:limit]

		for _, sh := range topHighs {
			if sh.Index >= len(candles) {
				continue
			}
			swingCandle := &candles[sh.Index]

			var zoneLow, zoneHigh float64
			if useWickZones {
				// Ranged: Upper wick range [max(open, close), high]
				bodyTop := swingCandle.BodyHigh()
				zoneLow = bodyTop
				zoneHigh = swingCandle.High
			} else {
				// Bullish/Bearish: Full candle range
				zoneLow = swingCandle.Low
				zoneHigh = swingCandle.High
			}

			poiZones = append(poiZones, POIZone{
				SwingIdx:   sh.Index,
				SwingPrice: sh.Price,
				POICandle:  swingCandle,
				ZoneType:   "resistance",
				ZoneLow:    zoneLow,
				ZoneHigh:   zoneHigh,
				RawLow:     zoneLow,
				RawHigh:    zoneHigh,
				Direction:  direction,
			})
		}
	}

	// Select bottom N swing lows (lowest prices) for support zones
	if len(swingLows) > 0 {
		// Sort by price ascending
		sortedLows := make([]SwingPoint, len(swingLows))
		copy(sortedLows, swingLows)
		sort.Slice(sortedLows, func(i, j int) bool {
			return sortedLows[i].Price < sortedLows[j].Price
		})

		limit := maxSupportZones
		if limit > len(sortedLows) {
			limit = len(sortedLows)
		}
		bottomLows := sortedLows[:limit]

		for _, sl := range bottomLows {
			if sl.Index >= len(candles) {
				continue
			}
			swingCandle := &candles[sl.Index]

			var zoneLow, zoneHigh float64
			if useWickZones {
				// Ranged: Lower wick range [low, min(open, close)]
				bodyBottom := swingCandle.BodyLow()
				zoneLow = swingCandle.Low
				zoneHigh = bodyBottom
			} else {
				// Bullish/Bearish: Full candle range
				zoneLow = swingCandle.Low
				zoneHigh = swingCandle.High
			}

			poiZones = append(poiZones, POIZone{
				SwingIdx:   sl.Index,
				SwingPrice: sl.Price,
				POICandle:  swingCandle,
				ZoneType:   "support",
				ZoneLow:    zoneLow,
				ZoneHigh:   zoneHigh,
				RawLow:     zoneLow,
				RawHigh:    zoneHigh,
				Direction:  direction,
			})
		}
	}

	return poiZones
}
```

---

### Fibonacci Retracement POIs (Trending Markets)

**Current Go implementation (Service B)**:

- **Bullish market**:
  - For each **swing low**, find the **next swing high** (by index / time).
  - Define the move range: \(range = high - low\)
  - Mark a **support POI band** between configurable fib levels:
    - `zoneLow  = high - range * fib_retracement_high`
    - `zoneHigh = high - range * fib_retracement_low`
- **Bearish market**:
  - For each **swing high**, find the **next swing low** (by index / time).
  - Define the move range: \(range = high - low\)
  - Mark a **resistance POI band** between configurable fib levels:
    - `zoneLow  = low + range * fib_retracement_low`
    - `zoneHigh = low + range * fib_retracement_high`

**Config keys** (in `configs/service_b.yaml` under `strategy.smart_money_liquidation`):

- `fib_retracement_low` (default `0.618`)
- `fib_retracement_high` (default `0.786`)

---

### Break of Structure (BOS) Detection (Legacy / Reference)

A Break of Structure occurs when price closes beyond a swing level, indicating a shift in market momentum.

**Note**: BOS-based POIs are kept in the codebase for reference/experimentation, but Service B’s trending-market POI generation was updated to prefer **Fibonacci retracement POIs**.

#### Algorithm

```
┌────────────────────────────────────────────────────────────────────────────────┐
│                    BULLISH BREAK OF STRUCTURE                                  │
├────────────────────────────────────────────────────────────────────────────────┤
│                                                                                │
│  Condition: A candle CLOSES ABOVE a swing high level                           │
│             AND the candle is bullish (close > open)                           │
│                                                                                │
│  Result: The candle BEFORE the BOS becomes a POI (support zone)                │
│                                                                                │
│  Price                                                                         │
│    │              ┌───┐ BOS Candle                                             │
│    │              │ ↑ │ (closes above swing high)                              │
│    │   Swing High─┼───┼─────────────────────────                               │
│    │             ╱│   │                                                        │
│    │            ╱ └───┘                                                        │
│    │       ┌───┐ ← POI Candle (support zone)                                   │
│    │       │   │   Candle before BOS                                           │
│    │      ╱└───┘                                                               │
│    │     ╱                                                                     │
│    └───────────────────────────────────────▶ Time                              │
│                                                                                │
└────────────────────────────────────────────────────────────────────────────────┘

┌────────────────────────────────────────────────────────────────────────────────┐
│                    BEARISH BREAK OF STRUCTURE                                  │
├────────────────────────────────────────────────────────────────────────────────┤
│                                                                                │
│  Condition: A candle CLOSES BELOW a swing low level                            │
│             AND the candle is bearish (close < open)                           │
│                                                                                │
│  Result: The candle BEFORE the BOS becomes a POI (resistance zone)             │
│                                                                                │
│  Price                                                                         │
│    │     ╲                                                                     │
│    │      ╲┌───┐                                                               │
│    │       │   │ ← POI Candle (resistance zone)                                │
│    │       └───┘   Candle before BOS                                           │
│    │            ╲┌───┐                                                         │
│    │   Swing Low─┼───┼─────────────────────────                                │
│    │             │ ↓ │ BOS Candle                                              │
│    │             └───┘ (closes below swing low)                                │
│    │                                                                           │
│    └───────────────────────────────────────▶ Time                              │
│                                                                                │
└────────────────────────────────────────────────────────────────────────────────┘
```

---

### Fair Value Gap (FVG) Detection

**File**: `internal/core/fvg_analysis.go` → `find_fair_value_gaps()`

An FVG (Fair Value Gap) is a Smart Money Concept that identifies areas of **imbalanced price action** where aggressive institutional buying or selling creates a **gap** in price. These gaps often act as **magnets** where price tends to return to "fill" the imbalance before continuing in the original direction.

---

#### 🔑 Core Concept: The 3-Candle Structure

An FVG is identified using a **3-candle pattern**:

| Candle | Name | Role |
|--------|------|------|
| **C1** | Reference Candle | The candle **2 bars before** the current candle. Its high/low creates the gap boundary. |
| **C2** | Impulse Candle | The candle **1 bar before** current. This is where the aggressive move happens (ignored in gap calculation). |
| **C3** | Confirmation Candle | The **current candle**. Its high/low creates the other gap boundary. C3 becomes the POI. |

**Key Insight**: C2 (the impulse candle) is NOT used in the gap calculation—it's just the aggressive move that creates the gap between C1 and C3.

---

#### 📈 Bullish FVG (Creates Support Zone)

A **Bullish FVG** occurs when aggressive buying (C2) pushes price UP so fast that a gap forms BELOW C3.

**Conditions:**
1. **C2 is bullish**: `C2.close > C2.open` (green impulse candle - the strong up move)
2. **Gap exists BELOW C3**: `C3.low > C1.high` (price jumped UP, leaving a gap below)
3. **Gap size**: `gap_size = C3.low - C1.high` must be ≥ `α × ATR`

**Result**: The POI zone is created from **C3**, with `zone_type = "support"` (price may bounce here on retest)

```
┌─────────────────────────────────────────────────────────────────────────────────────┐
│                              BULLISH FVG STRUCTURE                                  │
├─────────────────────────────────────────────────────────────────────────────────────┤
│                                                                                     │
│  Price                                                                              │
│    │                                                                                │
│    │                                            ┌──────────┐                        │
│    │                                            │    C3    │ ← Confirmation candle  │
│    │                                            │  (POI)   │   (becomes POI zone)   │
│    │                                            │          │                        │
│    │                                            └──────────┘                        │
│    │                                            │          │ ← C3.low (gap_top)     │
│    │                           ╔════════════════╧══════════╧════════════╗           │
│    │                           ║           F V G   G A P               ║           │
│    │                           ║   (Unfilled buying pressure zone)     ║           │
│    │                           ║   gap_size = C3.low - C1.high         ║           │
│    │                           ╚════════════════╤══════════╤════════════╝           │
│    │                                            │          │ ← C1.high (gap_bottom) │
│    │  ┌─────────┐            ┌─────────┐        │          │                        │
│    │  │         │            │    ↑    │        │          │                        │
│    │  │   C1    │            │   C2    │ Bullish│          │                        │
│    │  │         │            │ (green) │ move UP│          │                        │
│    │  │Reference│            │Displace-│        │          │                        │
│    │  │ candle  │            │  ment   │        └──────────┘                        │
│    │  │         │            │         │                                            │
│    │  └─────────┘            └─────────┘                                            │
│    │                                                                                │
│    └─────────────────────────────────────────────────────────────────────▶ Time     │
│                                                                                     │
│  ✅ DETECTION LOGIC:                                                                │
│  • C2.close > C2.open (bullish impulse candle)                                      │
│  • C3.low > C1.high (gap exists BELOW C3)                                           │
│  • gap_size ≥ α × ATR (ATR-based threshold)                                         │
│                                                                                     │
│  📍 POI ZONE OUTPUT:                                                                │
│  • zone_type: "support"                                                             │
│  • poi_candle: C3 (the confirmation candle)                                         │
│  • When price retraces DOWN to this gap, it may find SUPPORT and bounce             │
│                                                                                     │
└─────────────────────────────────────────────────────────────────────────────────────┘
```

---

#### 📉 Bearish FVG (Creates Resistance Zone)

A **Bearish FVG** occurs when aggressive selling (C2) pushes price DOWN so fast that a gap forms ABOVE C3.

**Conditions:**
1. **C2 is bearish**: `C2.close < C2.open` (red impulse candle - the strong down move)
2. **Gap exists ABOVE C3**: `C1.low > C3.high` (price dropped DOWN, leaving a gap above)
3. **Gap size**: `gap_size = C1.low - C3.high` must be ≥ `α × ATR`

**Result**: The POI zone is created from **C3**, with `zone_type = "resistance"` (price may reject here on retest)

```
┌─────────────────────────────────────────────────────────────────────────────────────┐
│                              BEARISH FVG STRUCTURE                                  │
├─────────────────────────────────────────────────────────────────────────────────────┤
│                                                                                     │
│  Price                                                                              │
│    │                                                                                │
│    │  ┌─────────┐            ┌─────────┐                                            │
│    │  │         │            │    ↓    │                                            │
│    │  │   C1    │            │   C2    │ Bearish                                    │
│    │  │         │            │  (red)  │ move DOWN                                  │
│    │  │Reference│            │Displace-│                                            │
│    │  │ candle  │            │  ment   │                                            │
│    │  │         │            │         │                                            │
│    │  └─────────┘            └─────────┘                                            │
│    │             │ ← C1.low (gap_top)                                               │
│    │             ╔════════════════════════════════════════════╗                     │
│    │             ║           F V G   G A P                   ║                     │
│    │             ║   (Unfilled selling pressure zone)        ║                     │
│    │             ║   gap_size = C1.low - C3.high             ║                     │
│    │             ╚════════════════════════════════════════════╝                     │
│    │                                            │          │ ← C3.high (gap_bottom) │
│    │                                            ├──────────┤                        │
│    │                                            │    C3    │ ← Confirmation candle  │
│    │                                            │  (POI)   │   (becomes POI zone)   │
│    │                                            │          │                        │
│    │                                            └──────────┘                        │
│    │                                                                                │
│    └─────────────────────────────────────────────────────────────────────▶ Time     │
│                                                                                     │
│  ✅ DETECTION LOGIC:                                                                │
│  • C2.close < C2.open (bearish impulse candle)                                      │
│  • C1.low > C3.high (gap exists ABOVE C3)                                           │
│  • gap_size ≥ α × ATR (ATR-based threshold)                                         │
│                                                                                     │
│  📍 POI ZONE OUTPUT:                                                                │
│  • zone_type: "resistance"                                                          │
│  • poi_candle: C3 (the confirmation candle)                                         │
│  • When price retraces UP to this gap, it may find RESISTANCE and reject            │
│                                                                                     │
└─────────────────────────────────────────────────────────────────────────────────────┘
```

---

#### 🎯 Direction-Based FVG Detection

The algorithm selectively looks for FVGs based on market direction:

| Market Direction | FVGs Detected | Why |
|------------------|---------------|-----|
| **Bullish** | Bullish FVGs only | Looking for support zones to enter LONG |
| **Bearish** | Bearish FVGs only | Looking for resistance zones to enter SHORT |
| **Ranged** | Both Bullish AND Bearish | Trade both directions in range-bound markets |

---

#### 📊 Algorithm Implementation

```go
// FindFairValueGaps finds Fair Value Gap (FVG) events that create POI zones.
//
// Algorithm:
// 1. BULLISH FVG (support): C3.low > C1.high (upward gap, price jumped UP)
//    - C2 should be bullish (impulse candle)
//    - Creates SUPPORT zone (price may bounce when retesting)
//
// 2. BEARISH FVG (resistance): C1.low > C3.high (downward gap, price dropped DOWN)
//    - C2 should be bearish (impulse candle)
//    - Creates RESISTANCE zone (price may reject when retesting)
func FindFairValueGaps(candles CandleSlice, direction string, cfg FVGConfig) []FVGZone {
	if len(candles) < 3 {
		return nil
	}

	// Calculate ATR for gap validation
	atr := CalculateATRSingle(candles, cfg.ATRPeriod)
	minGapThreshold := atr * cfg.ATRMultiplier

	var fvgZones []FVGZone

	// Determine which FVG types to find based on direction
	findBullish := direction == "bullish" || direction == "ranged"
	findBearish := direction == "bearish" || direction == "ranged"

	for i := 2; i < len(candles); i++ {
		c1 := &candles[i-2] // Reference candle
		c2 := &candles[i-1] // Impulse candle
		c3 := &candles[i]   // Confirmation candle

		// BULLISH FVG CHECK (Upward gap - creates SUPPORT)
		// Gap exists BELOW C3: C3.low > C1.high
		if findBullish {
			c2IsBullish := c2.Close > c2.Open

			if c2IsBullish {
				gapBottom := c1.High // Lower boundary
				gapTop := c3.Low     // Upper boundary
				gapSize := gapTop - gapBottom

				if gapSize >= minGapThreshold {
					// Check if gap has been tested
					isTested := isGapTestedBullish(candles, i, gapTop, gapBottom)

					if !isTested {
						fvgZones = append(fvgZones, FVGZone{
							FVGType:       "bullish",
							FVGCandleIdx:  i,
							GapSize:       gapSize,
							GapTop:        gapTop,
							GapBottom:     gapBottom,
							POICandle:     c3,
							ZoneType:      "support",
							ATR:           atr,
							ATRMultiplier: cfg.ATRMultiplier,
						})
					}
				}
			}
		}

		// BEARISH FVG CHECK (Downward gap - creates RESISTANCE)
		// Gap exists ABOVE C3: C1.low > C3.high
		if findBearish {
			c2IsBearish := c2.Close < c2.Open

			if c2IsBearish {
				gapBottom := c3.High // Lower boundary
				gapTop := c1.Low     // Upper boundary
				gapSize := gapTop - gapBottom

				if gapSize >= minGapThreshold {
					// Check if gap has been tested
					isTested := isGapTestedBearish(candles, i, gapTop, gapBottom)

					if !isTested {
						fvgZones = append(fvgZones, FVGZone{
							FVGType:       "bearish",
							FVGCandleIdx:  i,
							GapSize:       gapSize,
							GapTop:        gapTop,
							GapBottom:     gapBottom,
							POICandle:     c3,
							ZoneType:      "resistance",
							ATR:           atr,
							ATRMultiplier: cfg.ATRMultiplier,
						})
					}
				}
			}
		}
	}

	return fvgZones
}
```

---

#### 📋 FVG Output Structure

Each detected FVG returns a dictionary with the following fields:

| Field | Type | Description |
|-------|------|-------------|
| `fvg_type` | str | `"bullish"` or `"bearish"` |
| `fvg_candle_idx` | int | Index of C3 (confirmation candle) in the DataFrame |
| `gap_size` | float | Absolute size of the gap in price units |
| `gap_top` | float | Upper boundary of the gap |
| `gap_bottom` | float | Lower boundary of the gap |
| `c1_low` / `c1_high` | float | C1's low (bullish) or high (bearish) boundary |
| `c3_high` / `c3_low` | float | C3's high (bullish) or low (bearish) boundary |
| `poi_candle` | Series | The full C3 candle data (becomes the POI zone) |
| `zone_type` | str | `"support"` (bullish) or `"resistance"` (bearish) |
| `atr` | float | ATR value used for validation |
| `atr_multiplier` | float | α multiplier used for threshold calculation |

---

#### 🔒 FVG Validation Rules

For an FVG to be considered **valid**, it must pass TWO validation checks:

##### 1. ATR-Based Gap Size Validation

Instead of using a fixed percentage of price, gap size is validated against ATR (Average True Range):

```
gap_size >= α × ATR(n)

Where:
- α = ATR multiplier (configurable, default: 0.15)
- n = ATR period (configurable, default: 20)
```

**Why ATR-based?**
- ATR adapts to market volatility automatically
- A gap in a volatile market needs to be larger to be significant
- A gap in a quiet market can be smaller but still meaningful
- Recommended α range: **0.10 to 0.25**

##### 2. Gap Must NOT Have Been Tested

A gap is considered **tested** (and therefore INVALID) if any subsequent candle has entered the gap zone. Once price has **touched** the gap, the imbalance is considered "filled" and the FVG loses its significance as a trade entry zone.

---

###### 🟢 Bullish FVG - Gap Tested Algorithm

For a **Bullish FVG**, the gap exists **ABOVE** C3 (between `C3.high` and `C1.low`).

**Gap Zone Boundaries:**
- `gap_top` = C1.low (upper boundary)
- `gap_bottom` = C3.high (lower boundary)

**Tested Condition:**
A bullish gap is TESTED if any subsequent candle's **LOW** has dropped INTO the gap zone.

```go
// isGapTestedBullish checks if a bullish FVG gap has been tested.
// A bullish FVG gap is BELOW C3 (between C1.high and C3.low).
// It's TESTED if any subsequent candle's LOW dropped INTO the gap zone.
func isGapTestedBullish(candles CandleSlice, fvgCandleIdx int, gapTop, gapBottom float64) bool {
	for j := fvgCandleIdx + 1; j < len(candles); j++ {
		if candles[j].Low <= gapTop {
			return true
		}
	}
	return false
}
```

**Visual Diagram:**

```
┌─────────────────────────────────────────────────────────────────────────────────────┐
│                         BULLISH FVG - GAP TESTED CHECK                              │
├─────────────────────────────────────────────────────────────────────────────────────┤
│                                                                                     │
│  SCENARIO A: UNTESTED (VALID)           │  SCENARIO B: TESTED (INVALID)             │
│                                         │                                           │
│  Subsequent candles stay ABOVE gap:     │  Subsequent candle's LOW enters gap:      │
│                                         │                                           │
│       ┌───┐  ┌───┐  ┌───┐               │       ┌───┐                               │
│       │   │  │   │  │   │ All lows      │       │   │                               │
│       └───┘  └───┘  └───┘ above gap_top │       └─┬─┘ ← candle.low                  │
│                          ↓              │         │                                 │
│  ════════════════════════════ gap_top   │  ═══════│══════════════════ gap_top       │
│  ║                          ║ (C1.low)  │  ║      ▼    TOUCHED!     ║               │
│  ║      FVG GAP ZONE        ║           │  ║      ●                 ║               │
│  ║      (untouched)         ║           │  ║      Price entered     ║               │
│  ║                          ║           │  ║      the gap zone      ║               │
│  ════════════════════════════ gap_bottom│  ══════════════════════════ gap_bottom    │
│       ┌───────┐               (C3.high) │       ┌───────┐                           │
│       │  C3   │                         │       │  C3   │                           │
│       │(POI)  │                         │       │(POI)  │                           │
│       └───────┘                         │       └───────┘                           │
│                                         │                                           │
│  CHECK: candle.low <= gap_top?          │  CHECK: candle.low <= gap_top?            │
│         NO for all candles              │         YES! (at least one)               │
│                                         │                                           │
│  RESULT: ✅ NOT TESTED → VALID FVG      │  RESULT: ❌ TESTED → INVALID FVG          │
│                                         │                                           │
└─────────────────────────────────────────────────────────────────────────────────────┘
```

---

###### 🔴 Bearish FVG - Gap Tested Algorithm

For a **Bearish FVG**, the gap exists **BELOW** C3 (between `C1.high` and `C3.low`).

**Gap Zone Boundaries:**
- `gap_top` = C3.low (upper boundary)
- `gap_bottom` = C1.high (lower boundary)

**Tested Condition:**
A bearish gap is TESTED if any subsequent candle's **HIGH** has risen INTO the gap zone.

```go
// isGapTestedBearish checks if a bearish FVG gap has been tested.
// A bearish FVG gap is ABOVE C3 (between C3.high and C1.low).
// It's TESTED if any subsequent candle's HIGH rose INTO the gap zone.
func isGapTestedBearish(candles CandleSlice, fvgCandleIdx int, gapTop, gapBottom float64) bool {
	for j := fvgCandleIdx + 1; j < len(candles); j++ {
		if candles[j].High >= gapBottom {
			return true
		}
	}
	return false
}
```

**Visual Diagram:**

```
┌─────────────────────────────────────────────────────────────────────────────────────┐
│                         BEARISH FVG - GAP TESTED CHECK                              │
├─────────────────────────────────────────────────────────────────────────────────────┤
│                                                                                     │
│  SCENARIO A: UNTESTED (VALID)           │  SCENARIO B: TESTED (INVALID)             │
│                                         │                                           │
│       ┌───────┐                         │       ┌───────┐                           │
│       │  C3   │                         │       │  C3   │                           │
│       │(POI)  │                         │       │(POI)  │                           │
│       └───────┘                         │       └───────┘                           │
│  ════════════════════════════ gap_top   │  ══════════════════════════ gap_top       │
│  ║                          ║ (C3.low)  │  ║      Price entered     ║               │
│  ║      FVG GAP ZONE        ║           │  ║      the gap zone      ║               │
│  ║      (untouched)         ║           │  ║      ●                 ║               │
│  ║                          ║           │  ║      ▲    TOUCHED!     ║               │
│  ════════════════════════════ gap_bottom│  ═══════│══════════════════ gap_bottom    │
│                          ↑    (C1.high) │         │                                 │
│       ┌───┐  ┌───┐  ┌───┐               │       ┌─┴─┐ ← candle.high                 │
│       │   │  │   │  │   │ All highs     │       │   │                               │
│       └───┘  └───┘  └───┘ below gap_bot │       └───┘                               │
│                                         │                                           │
│  Subsequent candles stay BELOW gap:     │  Subsequent candle's HIGH enters gap:     │
│                                         │                                           │
│  CHECK: candle.high >= gap_bottom?      │  CHECK: candle.high >= gap_bottom?        │
│         NO for all candles              │         YES! (at least one)               │
│                                         │                                           │
│  RESULT: ✅ NOT TESTED → VALID FVG      │  RESULT: ❌ TESTED → INVALID FVG          │
│                                         │                                           │
└─────────────────────────────────────────────────────────────────────────────────────┘
```

---

###### 📊 Summary Table

| FVG Type | Gap Location | How Price Tests It | Check Condition |
|----------|--------------|-------------------|-----------------|
| **Bullish** | ABOVE C3 (between C3.high and C1.low) | Price drops DOWN into gap | `candle.low <= gap_top` |
| **Bearish** | BELOW C3 (between C1.high and C3.low) | Price rises UP into gap | `candle.high >= gap_bottom` |

**Why Invalidate Tested Gaps?**

Once price has **touched** the gap zone:
1. The imbalance has been "filled" or partially filled
2. Institutional orders that created the gap have likely been executed
3. The zone loses its magnetic pull for price
4. Trading a tested gap increases risk of failed entries

---

#### ⚙️ Configuration

FVG detection parameters are configured in `configs/shared.yaml (merged with configs/service_*.yaml)`:

```yaml
strategy:
  smart_money_execution:
    # Fair Value Gap (FVG) Detection Parameters
    # Gap validation: gap_size >= fvg_atr_multiplier × ATR(fvg_atr_period)
    fvg_atr_multiplier: 0.15  # α multiplier for ATR-based gap validation (0.1 - 0.25 recommended)
    fvg_atr_period: 20        # ATR period for FVG gap size validation
```

| Parameter | Default | Description |
|-----------|---------|-------------|
| `fvg_atr_multiplier` | 0.15 | α in the formula `gap >= α × ATR`. Higher = stricter filtering |
| `fvg_atr_period` | 20 | Number of candles for ATR calculation |

---

#### 💡 Why C3 Becomes the POI (Not the Gap)

In this implementation, the **confirmation candle (C3)** becomes the POI zone, not the gap itself. This is because:

1. **C3 represents the reaction**: The market's reaction to the displacement is captured in C3
2. **Tradeable zone**: C3's OHLC values provide clear boundaries for zone creation
3. **Consistency**: Aligns with how swing-based POIs use the candle that formed the swing

The gap between C1 and C3 is the **imbalance area**, but C3 is where we look for price to react when retesting

---

## Service C: Trade Execution

**File**: `internal/services/execution/service.go`

**Purpose**: Monitors price action within POI zones and executes trades when reversal patterns form.

### Swing Point Pattern Detection

Service C uses a **single-candle swing point pattern** for trade entries. The pattern identifies a swing point (Candle A) within a POI zone where price shows clear rejection and subsequent respect of that level.

#### Long Entry Pattern (Bullish Swing Point in Support Zone)

```
┌────────────────────────────────────────────────────────────────────────────────┐
│                    LONG ENTRY - SWING POINT VALIDATION                         │
├────────────────────────────────────────────────────────────────────────────────┤
│                                                                                │
│  STEP 1a: STRONG WICK VALIDATION                                               │
│  ───────────────────────────────                                               │
│  • Candle A must have STRONG lower wick (buyer rejection signal)               │
│  • lower_wick = min(open, close) - low                                         │
│  • wick_ratio = lower_wick / (high - low)                                      │
│  • wick_ratio must be >= strong_wick_ratio (default: 30%)                      │
│                                                                                │
│  STEP 1b: ZONE OVERLAP                                                         │
│  ─────────────────────                                                         │
│  • SUPPORT zone [poi_low, poi_high]                                            │
│    - Zone must "cut" through Candle A's range:                                 │
│      candle_low <= poi_high AND candle_high >= poi_low                         │
│  • This ensures the zone overlaps with the candle's price range.               │
│    No strict body/wick positioning required.                                   │
│                                                                                │
│  STEP 2: SWING VALIDATION - WICK RESPECT (Previous N candles)                    │
│  ────────────────────────────────────────────────────────────────              │
│  • Check N candles BEFORE Candle A (N = wick_respect_candles, default: 10)     │
│  • Wick level = candle_a.low + (lower_wick × wick_respect_ratio), default 50%  │
│  • ALL must have: low >= wick level (wick_respect_ratio configurable, def 0.5)│
│  • Confirms Candle A is a valid swing low point                                │
│                                                                                │
│            │                                                                   │
│        ┌───┴───┐      │                                                        │
│        │       │  ┌───┴──┐                                                     │
│        │       │  │      │   │     ┌────┐                                      │
│        └───┬───┘  │      │ ┌─┴──┐  │    │   All lows stay                      │
│            │      └──┬───┘ │    │  └─┬──┘   ABOVE 50% wick level               │
│                      │     └────┘    │                                         │
│  ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ 50% wick level             │
│                                           ┌───────┐                            │
│                                           │   A   │ ← body                     │
│  ─────────────────────────────────────────└───────┘───── Candle A low          │
│                                               │  ← Strong lower wick           │
│                                               │                                │
│                                                                                │
│  STEP 3: FAILED AUCTION - WICK RESPECT (All candles AFTER Candle A)             │
│  ──────────────────────────────────────────────────────────────────────        │
│  • ALL candles after Candle A must respect wick level (wick_respect_ratio)     │
│  • wick_level = candle_a.low + (lower_wick × wick_respect_ratio), default 0.5  │
│  • If any candle.low < wick_level → Pattern INVALID                            │
│                                                                                │
│                                                   │                            │
│                                               ┌───┴────┐                       │
│                                   │   ┌────┐  │        │                       │
│                               ┌───┴──┐│    │  │        │  All subsequent       │
│                               │      ││    │  └────────┘  lows stay ABOVE      │
│                               │      │└─┬──┘      │       50% wick level       │
│                               └──────┘  │                                      │
│  ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ 50% wick level             │
│                          ┌───────┐                                             │
│                          │   A   │ ← body                                      │
│  ────────────────────────└───────┘──────────────────── Candle A low            │
│                              │  ← Strong lower wick                            │
│                                                                                │
│                          ┌───────┐ ← Candle A body top                         │
│                          │       │                                             │
│  ─────────────────────── │ ─ ─ ─ │ ─────────────────── 50% body level          │
│                          │   A   │                                             │
│                          └───────┘ ← Candle A body bottom                      │
│                              │     All subsequent lows must stay ABOVE 50%     │
│                                                                                │
│  STEP 4: ZONE BREAKOUT CONFIRMATION (Optional - Configurable)                   │
│  ──────────────────────────────────────────────────────────────                │
│  • Most recent candle must close ABOVE the support zone                        │
│  • latest_candle.close > poi_high (zone upper boundary)                        │
│  • Confirms price has broken out in bullish direction                          │
│  • Can be disabled via config: zone_breakout_confirmation_enabled: false       │
│                                                                                │
│  RESULT IF ALL PASS:                                                           │
│  • Direction: LONG                                                             │
│  • Stop Loss: POI zone lower boundary (poi_low)                                │
│                                                                                │
└────────────────────────────────────────────────────────────────────────────────┘
```

#### Short Entry Pattern (Bearish Swing Point in Resistance Zone)

```
┌────────────────────────────────────────────────────────────────────────────────┐
│                    SHORT ENTRY - SWING POINT VALIDATION                        │
├────────────────────────────────────────────────────────────────────────────────┤
│                                                                                │
│  STEP 1a: STRONG WICK VALIDATION                                               │
│  ───────────────────────────────                                               │
│  • Candle A must have STRONG upper wick (seller rejection signal)              │
│  • upper_wick = high - max(open, close)                                        │
│  • wick_ratio = upper_wick / (high - low)                                      │
│  • wick_ratio must be >= strong_wick_ratio (default: 30%)                      │
│                                                                                │
│  STEP 1b: ZONE OVERLAP                                                         │
│  ─────────────────────                                                         │
│  • RESISTANCE zone [poi_low, poi_high]                                         │
│    - Zone must "cut" through Candle A's range:                                 │
│      candle_low <= poi_high AND candle_high >= poi_low                         │
│  • This ensures the zone overlaps with the candle's price range.               │
│    No strict body/wick positioning required.                                   │
│                                                                                │
│  STEP 2: SWING VALIDATION - WICK RESPECT (Previous N candles)                    │
│  ────────────────────────────────────────────────────────────────              │
│  • Check N candles BEFORE Candle A (N = wick_respect_candles, default: 10)     │
│  • Wick level = candle_a.high - (upper_wick × wick_respect_ratio), default 50% │
│  • ALL must have: high <= wick level (wick_respect_ratio configurable, def 0.5) │
│  • Confirms Candle A is a valid swing high point                               │
│                                                                                │
│                                               │  ← Strong upper wick           │
│  ─────────────────────────────────────────────│───── Candle A high             │
│                                           ┌───────┐                            │
│                                           │   A   │ ← body                     │
│  ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─└───────┘─ ─ 50% wick level          │
│                      │     └────┘    │                                         │
│            │      └──┬───┘ │    │  └─┬──┘   All highs stay                      │
│        │       │  │      │ ┌─┴──┐  │    │   BELOW 50% wick level               │
│        │       │  │      │   │     ┌────┐                                      │
│        └───┬───┘  │      │                                                     │
│            │      └──────┘                                                     │
│                                                                                │
│  STEP 3: FAILED AUCTION - WICK RESPECT (All candles AFTER Candle A)             │
│  ──────────────────────────────────────────────────────────────────────        │
│  • ALL candles after Candle A must respect wick level (wick_respect_ratio)     │
│  • INCLUDES the developing candle (latest candle, still forming)                │
│  • wick_level = candle_a.high - (upper_wick × wick_respect_ratio), default 0.5  │
│  • If any candle.high > wick_level → Pattern INVALID                            │
│                                                                                │
│                                               │  ← Strong upper wick           │
│  ─────────────────────────────────────────────│───── Candle A high             │
│                                           ┌───────┐                            │
│                                           │   A   │ ← body                     │
│  ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─└───────┘─ ─ 50% wick level          │
│                               └──────┘  │                                      │
│                               │      │└─┬──┘      │  [Developing]              │
│                               │      ││    │  └────────┘  All subsequent       │
│                                   │   ┌────┐  │        │  highs stay BELOW     │
│                               ┌───┴──┐│    │  │        │  50% wick level       │
│                                       └────┘  └───┬────┘  (including developing)│
│                                                   │                            │
│                                                                                │
│  STEP 4: ZONE BREAKOUT CONFIRMATION (Optional - Configurable)                   │
│  ──────────────────────────────────────────────────────────────                │
│  • Most recent candle must close BELOW the resistance zone                     │
│  • latest_candle.close < poi_low (zone lower boundary)                         │
│  • Confirms price has broken out in bearish direction                          │
│  • Can be disabled via config: zone_breakout_confirmation_enabled: false       │
│                                                                                │
│  RESULT IF ALL PASS:                                                           │
│  • Direction: SHORT                                                            │
│  • Stop Loss: POI zone upper boundary (poi_high)                               │
│                                                                                │
└────────────────────────────────────────────────────────────────────────────────┘
```

---

#### Pattern Detection Priority

Execution checks in order; each pattern can be **enabled/disabled** in `configs/shared.yaml (merged with configs/service_*.yaml)` under `strategy.smart_money_execution`:

| Order | Pattern | Config key | Default |
|-------|---------|------------|---------|
| 1 | **Displacement Entry (Momentum zone rejection)** | `displacement_entry_enabled` | `true` |
| 2 | **Breakout Candle (Zone-touch + close-through)** | `breakout_candle_enabled` | `true` |
| 3 | **Swing Point Pattern** | `swing_point_enabled` | `true` |

Only enabled patterns are tried; if one returns a valid signal, the rest are skipped for that zone.

---

### Displacement Entry (Momentum Zone Rejection Pattern)

**Current Go implementation (updated)**:

A momentum-based entry that:

- finds a **breakout/displacement candle** in older **closed** candles (strong body + small wicks),
- defines an **execution zone candle** as the candle immediately **before** that breakout candle,
- uses the **forming candle (-1)** as the signal candle,
- triggers only if the signal candle shows a wick-based rejection while interacting with the execution zone.

This implementation is zone-aware (it is evaluated per liquidation zone), and can optionally enforce that both the breakout and signal candles touch the liquidation zone by **body overlap**.

#### What is a Displacement Candle?

A displacement candle shows **strong commitment** in a direction:
- **Large body**: Body size ≥ ATR × `displacement_atr_multiplier` (default: 2.0)
- **Small wicks**: Both upper and lower wicks ≤ `displacement_max_wick_pct` of candle range (default: 20%)
- **Direction match**: Must align with market direction (bearish candle for bearish market)

#### Candle Position Rules

| Position | Role | Description |
|----------|------|-------------|
| **-1** (forming) | **Signal Candle** | Current forming candle. Its wick is checked in real-time for zone entry. |
| **-2** (last closed) | **SKIPPED** | Too close to signal candle. Cannot be a displacement candle. |
| **older closed candles** | **Breakout/Displacement Search** | Search window is capped by `displacement_lookback_candles` and the candles available (`candles_required`). |

**Why skip -2?**
- The signal candle needs at least one candle of "space" from the displacement candle
- If -2 were the displacement, the signal candle would be immediately after it with no time for price to move away and return

#### Algorithm Steps

> Note: The diagrams below describe an earlier “unvisited zone” interpretation. The current Go implementation uses an **execution-zone candle** (candle before breakout) plus wick/close checks (see the “Current Go implementation” note above).

```
┌────────────────────────────────────────────────────────────────────────────────┐
│                    DISPLACEMENT ENTRY ALGORITHM                                 │
├────────────────────────────────────────────────────────────────────────────────┤
│                                                                                │
│  STEP 1: FIND DISPLACEMENT CANDLES (in lookback window)                        │
│  ────────────────────────────────────────────────────────────────────────────  │
│                                                                                │
│  Candle positions from current:                                                │
│    -21  -20  -19  ... -4  -3  │  -2   │  -1 (forming)                          │
│    ←───────────────────────────→      │       ↑                                │
│         Displacement scan range       │  Signal candle                         │
│                                   ↑   │  (forming, check its wick)             │
│                              SKIP -2  │                                        │
│                          (too close)  │                                        │
│                                                                                │
│  For each candle in range (excluding signal candle):                           │
│    ✓ body_size >= ATR × displacement_atr_multiplier                            │
│    ✓ upper_wick <= range × displacement_max_wick_pct                           │
│    ✓ lower_wick <= range × displacement_max_wick_pct                           │
│    ✓ Direction matches market (bearish candle for bearish market)              │
│                                                                                │
├────────────────────────────────────────────────────────────────────────────────┤
│                                                                                │
│  STEP 2: MARK UNVISITED ZONE                                                   │
│  ────────────────────────────────────────────────────────────────────────────  │
│                                                                                │
│  The "unvisited zone" is the body of the displacement candle MINUS             │
│  any area already covered by the next candle's wick:                           │
│                                                                                │
│  BEARISH displacement:                                                         │
│    zone_top = body_top (open price)                                            │
│    zone_bottom = max(body_bottom, next_candle.high)                            │
│                                                                                │
│  BULLISH displacement:                                                         │
│    zone_bottom = body_bottom (open price)                                      │
│    zone_top = min(body_top, next_candle.low)                                   │
│                                                                                │
├────────────────────────────────────────────────────────────────────────────────┤
│                                                                                │
│  STEP 3: CHECK SIGNAL CANDLE REQUIREMENTS                                      │
│  ────────────────────────────────────────────────────────────────────────────  │
│                                                                                │
│  Signal candle = FORMING candle (-1) - we check its current wick in real-time  │
│                                                                                │
│  For BEARISH entry (SHORT):                                                    │
│    ✓ Upper wick >= signal_range × displacement_signal_min_wick_pct (30%)       │
│    ✓ Upper wick enters or crosses the unvisited zone                           │
│    ✓ Wick must penetrate at least 50% into the zone (displacement_zone_pct)    │
│    ✓ Close < 50% of displacement body (rejection confirmed)                    │
│                                                                                │
│  For BULLISH entry (LONG):                                                     │
│    ✓ Lower wick >= signal_range × displacement_signal_min_wick_pct (30%)       │
│    ✓ Lower wick enters or crosses the unvisited zone                           │
│    ✓ Wick must penetrate at least 50% into the zone (displacement_zone_pct)    │
│    ✓ Close > 50% of displacement body (rejection confirmed)                    │
│                                                                                │
└────────────────────────────────────────────────────────────────────────────────┘
```

#### Visual: Bearish Displacement Entry (SHORT)

```text
Price ↑
          ▲
          │
          │    ┌─────┐ ← Displacement candle at -3 or earlier (RED, large body)
          │    │█████│   body >= 2× ATR, wicks <= 20% of range
          │    │█████│
   open → │    │█████│ ← Zone Top (body_top)
          │    │█████│
          │    │█████│   ← UNVISITED ZONE
          │    │█████│
  close → │    └─────┘ ← Zone Bottom (adjusted by next candle.high)
          │
          │         ┌────┐ ← Candle at -2 (SKIPPED from displacement search)
          │         │    │   This candle partially covers zone but is too close
          │         │    │   to be a displacement candle itself
          │         └────┘
          │
          │              ┌──┬──┐ ← Signal candle at -1 (FORMING)
          │              │  │  │   Upper wick enters zone (>= 30% of range)
          │              │  │  │   Close < 50% of displacement body
          │              │  ↓  │   = REJECTION CONFIRMED
          │              └─────┘
          │                 ↓
          │              SHORT ENTRY
          │
          └──────────────────────────────────────────────→ Time

          Position:     -3          -2              -1 (forming)
```

#### Visual: Bullish Displacement Entry (LONG)

```text
Price ↑
          ▲
          │              LONG ENTRY
          │                 ↑
          │              ┌─────┐ ← Signal candle at -1 (FORMING)
          │              │  ↑  │   Lower wick enters zone (>= 30% of range)
          │              │  │  │   Close > 50% of displacement body
          │              │  │  │   = REJECTION CONFIRMED
          │              └──┴──┘
          │
          │         ┌────┐ ← Candle at -2 (SKIPPED from displacement search)
          │         │    │   This candle partially covers zone but is too close
          │         │    │   to be a displacement candle itself
          │         └────┘
          │
  close → │    ┌─────┐ ← Zone Top (adjusted by next candle.low)
          │    │█████│
          │    │█████│   ← UNVISITED ZONE
          │    │█████│
   open → │    │█████│ ← Zone Bottom (body_bottom)
          │    │█████│
          │    │█████│   body >= 2× ATR, wicks <= 20% of range
          │    └─────┘ ← Displacement candle at -3 or earlier (GREEN, large body)
          │
          └──────────────────────────────────────────────→ Time

          Position:     -3          -2              -1 (forming)
```

#### Stop Loss and Take Profit (current behavior)

| Direction | Stop Loss Placement | Take Profit |
|-----------|---------------------|-------------|
| SHORT | Beyond the **execution-zone candle high** (+ SL buffer in Service C) | Adaptive TP based on SL distance |
| LONG | Beyond the **execution-zone candle low** (+ SL buffer in Service C) | Adaptive TP based on SL distance |

#### Configuration

| Parameter | Default | Description |
|-----------|---------|-------------|
| `displacement_entry_enabled` | `true` | Enable/disable displacement entry |
| `displacement_lookback_candles` | `20` | Number of candles to scan for displacement candles |
| `displacement_min_candles_away` | `0` | Require breakout candle to be at least N candles behind the forming signal candle (0 disables) |
| `displacement_max_wick_pct` | `0.20` | Max wick size as % of candle range for displacement candle |
| `displacement_atr_period` | `14` | ATR period for body size validation |
| `displacement_atr_multiplier` | `2.0` | Displacement body must be >= ATR × this value |
| `displacement_rejection_enabled` | `false` | Enable/disable execution-zone invalidation check |
| `displacement_rejection_pct` | `0.50` | Invalidate if candles after breakout already retraced into the execution-zone candle body beyond this pct |
| `displacement_signal_min_wick_pct` | `0.30` | Signal candle min wick size as % of its range |
| `displacement_zone_penetration_pct` | `0.50` | Signal wick must penetrate at least this % into the **execution-zone candle range** |
| `displacement_require_liquidation_zone_touch` | `false` | If true, both breakout and signal candle **bodies** must overlap the liquidation zone \([poiLow, poiHigh]\) |

---

### Breakout Candle Entry (Zone-Touch Close-Through Pattern)

A simple entry trigger designed for “confirming” a move out of the POI zone using the **last N closed 15m candles** (excluding the latest/developing candle).

- **Bearish market (resistance)**: find a **bearish** candle whose **upper wick touches** the POI zone and whose **close is below** the zone:  
  \(\text{low} \le \text{poi\_high} \land \text{high} \ge \text{poi\_low}\) and \(\text{close} < \text{poi\_low}\) → **SHORT**
- **Bullish market (support)**: find a **bullish** candle whose **lower wick touches** the POI zone and whose **close is above** the zone:  
  \(\text{low} \le \text{poi\_high} \land \text{high} \ge \text{poi\_low}\) and \(\text{close} > \text{poi\_high}\) → **LONG**
- **Strength filter 1 (range vs ATR)**: candle range \((\text{high} - \text{low})\) must be at least `breakout_candle_atr_multiplier × ATR(breakout_candle_atr_period)`.
- **Strength filter 2 (body vs wicks)**: candle body fraction \(\frac{|\text{close}-\text{open}|}{\text{high}-\text{low}}\) must be **≥ `breakout_candle_min_body_ratio`** (e.g. 0.8 → body is ≥ 80% of the full range), to avoid long upper/lower wicks.
- **Respect filter (N candles before breakout)**:
  - **Bullish**: For the `breakout_candle_respect_candles` prior closed candles, **all** of their **highs** must be **below** the breakout candle's **close** price. This confirms a true breakout above prior price action.
  - **Bearish**: For the `breakout_candle_respect_candles` prior closed candles, **all** of their **lows** must be **above** the breakout candle's **close** price. This confirms a true breakout below prior price action.

#### Visual: Bullish Breakout Candle (Support Zone)

```text
Price ↑

          ▲                      prior candles respecting support
          │
   high   │         ┌────┐         ┌────┐        ┌────┐
          │         │    │         │    │        │    │
          │         │    │         │    │        │    │
   poi_high ────────┴────┴─────────┴────┴────────┴────┴────────  ← support zone TOP
          │          ↑  ↑           ↑  ↑         ↑  ↑
          │         wicks           wicks       wicks
          │        (all highs must be BELOW breakout candle's close)
          │
          │                         ┌────┐  ← Breakout Candle
          │                         │    │  body mostly above zone
          │                         │    │
   poi_low ─────────────────────────┴────┴──────────────────────  ← support zone BOTTOM
          │                          ↑                            wick tail into zone
          │
          └──────────────────────────────────────────────→ Time
```

- All **prior N candles** before breakout:
  - Their **highs** must be **below** the breakout candle's **close** price.
  - Confirms the breakout candle truly breaks above prior price action.
- Breakout candle:
  - **Touches** the support zone (candle range overlaps zone).
  - **Closes above** the zone (\(\text{close} > \text{poi\_high}\)).
  - Has **strong body**: `body / (high - low) ≥ breakout_candle_min_body_ratio`.
  - Has **range >= ATR×multiplier**.

#### Visual: Bearish Breakout Candle (Resistance Zone)

```text
Price ↑

          ▲                         ┌────┐  ← Breakout Candle
   high   │                         │    │  body mostly below zone
          │                         │    │
   poi_high ────────────────────────┴────┴──────────────────────  ← resistance zone TOP
          │                          ↓                            wick tail into zone
          │
   poi_low ────────┬────┬─────────┬────┬────────┬────┬──────────  ← resistance zone BOTTOM
          │        │    │         │    │        │    │
          │        │    │         │    │        │    │
          │        └────┘         └────┘        └────┘
          │         ↑  ↑           ↑  ↑         ↑  ↑
          │        wicks           wicks       wicks
          │   (all lows must be ABOVE breakout candle's close)
          │
          └──────────────────────────────────────────────→ Time
```

- All **prior N candles** before breakout:
  - Their **lows** must be **above** the breakout candle's **close** price.
  - Confirms the breakout candle truly breaks below prior price action.
- Breakout candle:
  - **Touches** the resistance zone (candle range overlaps zone).
  - **Closes below** the zone (\(\text{close} < \text{poi\_low}\)).
  - Has **strong body** (body ratio ≥ `breakout_candle_min_body_ratio`).
  - Has **range >= ATR×multiplier**.

**Risk rules for Breakout Candle**

- **Stop loss**: at the **other extreme** of the trigger candle  
  - Long: SL = candle.low  
  - Short: SL = candle.high
- **Take profit**: uses `breakout_candle_tp_multiplier` (or the breakout-specific adaptive TP table) depending on configuration.

#### Configuration

| Parameter | Default | Description |
|-----------|---------|-------------|
| `breakout_candle_enabled` | `false` | Enable/disable Breakout Candle |
| `breakout_candle_scan_candles` | `2` | Scan this many **closed** candles (excluding developing candle) |
| `breakout_candle_tp_multiplier` | `3.0` | Fixed TP multiplier used for Breakout Candle |

### Execution by Market Type

Different market directions result in different zone types and trade setups:

#### BULLISH Market Execution

```
┌────────────────────────────────────────────────────────────────────────────────┐
│                         BULLISH MARKET EXECUTION                               │
├────────────────────────────────────────────────────────────────────────────────┤
│                                                                                │
│  ZONE TYPES ACTIVE:                                                            │
│  • SUPPORT zones only (from swing lows and bullish FVGs)                       │
│  • Looking for LONG entries (buy dips)                                         │
│                                                                                │
│  POI ZONE CALCULATION:                                                         │
│  • Full candle range: [candle.low, candle.high]                                │
│  • Wider zones to capture the entire demand area                               │
│                                                                                │
│  TRADE SETUP:                                                                  │
│  • Entry: Long when price rejects support zone                                 │
│  • Stop Loss: POI zone lower boundary (zone_low)                               │
│  • Take Profit: Entry + (Entry - SL) × tp_multiplier                           │
│                                                                                │
│  Price                                                                         │
│    │         Trend direction ↗                                                 │
│    │                                  ╱╲                                       │
│    │                                 ╱  ╲                                      │
│    │                        ╱╲     ╱    ╲                                      │
│    │                       ╱  ╲   ╱                                            │
│    │              ╱╲     ╱    ╲ ╱  TP Target                                   │
│    │             ╱  ╲   ╱      ╲   ▲                                           │
│    │    ╱╲     ╱    ╲ ╱           │                                            │
│    │   ╱  ╲   ╱      ╲            │                                            │
│    │  ╱    ╲ ╱ ┌──────────────────┼────┐ Entry                                 │
│    │       ╲╱  │  SUPPORT ZONE    │    │                                       │
│    │           │  (POI)           │    │                                       │
│    │           └──────────────────┼────┘ SL (zone_low)                         │
│    │                              ▼                                            │
│    └───────────────────────────────────────▶ Time                              │
│                                                                                │
└────────────────────────────────────────────────────────────────────────────────┘
```

#### BEARISH Market Execution

```
┌────────────────────────────────────────────────────────────────────────────────┐
│                         BEARISH MARKET EXECUTION                               │
├────────────────────────────────────────────────────────────────────────────────┤
│                                                                                │
│  ZONE TYPES ACTIVE:                                                            │
│  • RESISTANCE zones only (from swing highs and bearish FVGs)                   │
│  • Looking for SHORT entries (sell rallies)                                    │
│                                                                                │
│  POI ZONE CALCULATION:                                                         │
│  • Full candle range: [candle.low, candle.high]                                │
│  • Wider zones to capture the entire supply area                               │
│                                                                                │
│  TRADE SETUP:                                                                  │
│  • Entry: Short when price rejects resistance zone                             │
│  • Stop Loss: POI zone upper boundary (zone_high)                              │
│  • Take Profit: Entry - (SL - Entry) × tp_multiplier                           │
│                                                                                │
│  Price                                                                         │
│    │                              ▲                                            │
│    │           ┌──────────────────┼────┐ SL (zone_high)                        │
│    │           │  RESISTANCE ZONE │    │                                       │
│    │           │  (POI)           │    │                                       │
│    │  ╱╲       └──────────────────┼────┘ Entry                                 │
│    │ ╱  ╲ ╱╲                      │                                            │
│    │╱    ╲  ╲   ╱╲                │                                            │
│    │      ╲  ╲ ╱  ╲               │                                            │
│    │       ╲  ╲    ╲   ╱╲        ▼ TP Target                                   │
│    │        ╲  ╲    ╲ ╱  ╲                                                     │
│    │         ╲  ╲    ╲    ╲                                                    │
│    │          ╲  ╲         ╲                                                   │
│    │              Trend direction ↘                                            │
│    └───────────────────────────────────────▶ Time                              │
│                                                                                │
└────────────────────────────────────────────────────────────────────────────────┘
```

#### RANGED Market Execution

```
┌────────────────────────────────────────────────────────────────────────────────┐
│                         RANGED MARKET EXECUTION                                │
├────────────────────────────────────────────────────────────────────────────────┤
│                                                                                │
│  ZONE TYPES ACTIVE:                                                            │
│  • BOTH support AND resistance zones                                           │
│  • Looking for mean-reversion trades (fade the extremes)                       │
│                                                                                │
│  POI ZONE CALCULATION:                                                         │
│  • Wick-only zones for precision:                                              │
│    - Resistance: [max(open, close), high] (upper wick)                         │
│    - Support: [low, min(open, close)] (lower wick)                             │
│  • Tighter zones = more precise entries                                        │
│                                                                                │
│  TRADE SETUPS:                                                                 │
│  • At SUPPORT: Long entry (buy the dip)                                        │
│  • At RESISTANCE: Short entry (sell the rally)                                 │
│                                                                                │
│  Price                                                                         │
│    │           ┌────────────────────┐ Resistance zone (upper wick)             │
│    │           │  Sell here         │                                          │
│    │   ╱╲      └────────────────────┘                                          │
│    │  ╱  ╲  ╱╲       ╱╲                                                        │
│    │ ╱    ╲╱  ╲     ╱  ╲    ╱╲                                                 │
│    │╱          ╲   ╱    ╲  ╱  ╲                                                │
│    │            ╲ ╱      ╲╱    ╲                                               │
│    │             ╲             ╲                                               │
│    │           ┌────────────────────┐ Support zone (lower wick)                │
│    │           │  Buy here          │                                          │
│    │           └────────────────────┘                                          │
│    │                                                                           │
│    │           Price oscillates between zones                                  │
│    └───────────────────────────────────────▶ Time                              │
│                                                                                │
│  RATIONALE FOR WICK-BASED ZONES:                                               │
│  • In ranging markets, precise levels matter more                              │
│  • Wicks represent actual rejection areas                                      │
│  • Upper wick = sellers rejected higher prices                                 │
│  • Lower wick = buyers rejected lower prices                                   │
│                                                                                │
└────────────────────────────────────────────────────────────────────────────────┘
```

#### Ranged Market POI Zone Selection Logic

For ranged markets, POI zones are created using the **`create_poi_zones_from_swings`** function (`internal/core/poi_zones.go`):

**Inputs:**
- **Swing data:** Service A's `filtered_highs` and `filtered_lows` (list of `(candle_index, price)` tuples).
- **Zone counts:** `ranged_max_resistance_zones` (default 3) and `ranged_max_support_zones` (default 3) from config.

**Zone Selection:**
- **Resistance zones:** Top N swing highs by price (highest first) → `sorted(swing_highs, key=price, reverse=True)[:N]`.
- **Support zones:** Bottom N swing lows by price (lowest first) → `sorted(swing_lows, key=price)[:N]`.

**Zone Boundaries (wick-based for ranged):**

| Zone type | Formula | Meaning |
|-----------|---------|---------|
| **Resistance** | `zone_low = max(open, close)`, `zone_high = high` | Upper wick only (sellers rejected higher prices) |
| **Support** | `zone_low = low`, `zone_high = min(open, close)` | Lower wick only (buyers rejected lower prices) |

**Service B Processing:**
- For ranged, no BOS (Break of Structure) is run.
- POI zones come from `create_poi_zones_from_swings(..., direction="ranged")`.
- No FVG zones are added for ranged markets (only wick-based swing zones for precision).
- Final liquidation zones use `zone_low`/`zone_high` from the POI dict (wick-based), then apply tolerance expansion if configured.

**Summary:**
1. Use Service A filtered swing highs and lows.
2. Resistance = top N swing highs by price → zone = **upper wick** `[body_top, high]`.
3. Support = bottom N swing lows by price → zone = **lower wick** `[low, body_bottom]`.
4. N = 3 for each (configurable via `ranged_max_resistance_zones` and `ranged_max_support_zones`).

---

### Risk Management and Position Sizing

#### Stop Loss and Take Profit Calculation

```
┌────────────────────────────────────────────────────────────────────────────────┐
│                    RISK MANAGEMENT CALCULATIONS                                │
├────────────────────────────────────────────────────────────────────────────────┤
│                                                                                │
│  LONG TRADE:                                                                   │
│  ───────────                                                                   │
│  entry_price = current market price (live from API)                            │
│  sl_price = POI zone lower boundary (zone_low)                                 │
│  sl_distance = entry_price - sl_price                                          │
│  tp_price = entry_price + (sl_distance × tp_multiplier)                        │
│                                                                                │
│  Example (tp_multiplier = 1.0):                                                │
│  - Entry: $100.00                                                              │
│  - SL: $98.00 (zone_low)                                                       │
│  - SL distance: $2.00                                                          │
│  - TP: $100.00 + ($2.00 × 1.0) = $102.00                                       │
│  - Risk/Reward: 1:1                                                            │
│                                                                                │
│  SHORT TRADE:                                                                  │
│  ────────────                                                                  │
│  entry_price = current market price (live from API)                            │
│  sl_price = POI zone upper boundary (zone_high)                                │
│  sl_distance = sl_price - entry_price                                          │
│  tp_price = entry_price - (sl_distance × tp_multiplier)                        │
│                                                                                │
│  Example (tp_multiplier = 1.0):                                                │
│  - Entry: $100.00                                                              │
│  - SL: $102.00 (zone_high)                                                     │
│  - SL distance: $2.00                                                          │
│  - TP: $100.00 - ($2.00 × 1.0) = $98.00                                        │
│  - Risk/Reward: 1:1                                                            │
│                                                                                │
└────────────────────────────────────────────────────────────────────────────────┘
```

#### Adaptive TP Multiplier (Reward:Risk from SL distance % of entry)

When `risk_management.tp_multiplier_by_pattern.<pattern>.enabled` is `true`, the TP multiplier is chosen **dynamically** from a configurable table based on **SL distance as a percentage of entry price**, instead of using the fixed `tp_multiplier_bullish` / `tp_multiplier_bearish` / `tp_multiplier_ranged` values.

**Logic (at execution time):**

1. **sl_distance** = absolute distance from entry to stop loss (same as used for TP).
2. **distance_pct** = (sl_distance / entry_price) × 100  (SL distance as % of entry).
3. **Min SL check (optional)**: if `min_sl_distance_pct` is set and `distance_pct < min`, the trade is **SKIPPED** as too noisy (SL too tight to be meaningful).
4. **Max SL clamp (optional)**: if `max_sl_distance_pct_cap` is set and `distance_pct > cap`, Service C **moves SL closer** so that distance_pct = cap.
5. **Lookup**: use the **first** bracket where `distance_pct < max_sl_distance_pct`; its `tp_multiplier` is the R:R used. If no bracket matches, use `default_multiplier`.

**Rationale:** Tighter stops (smaller distance % of entry) imply higher R:R target. Wider stops (larger %) use a lower R:R. Trades with extremely tight stops (below min) are skipped to avoid noise.

**Example:** distance_pct = 0.25% → first bracket with `max_sl_distance_pct > 0.25` is 0.3 → `tp_multiplier = 3` (3:1 R:R).  
**Example:** distance_pct = 1.2% → no bracket matches → `default_multiplier = 1.3`.

**Config:** See `risk_management.adaptive_tp_multiplier.max_sl_distance_pct_cap` for the shared clamp, and `risk_management.tp_multiplier_by_pattern` for per-pattern tables. Brackets are specified as a list of `{max_sl_distance_pct, tp_multiplier}` where `max_sl_distance_pct` is in **percent** (e.g. 0.1 = 0.1%, 1 = 1%). Brackets are checked in ascending order.

When adaptive TP is **disabled**, the fixed TP multipliers per market type are used as before.

#### Position Sizing

```
┌────────────────────────────────────────────────────────────────────────────────┐
│                       POSITION SIZING                                          │
├────────────────────────────────────────────────────────────────────────────────┤
│                                                                                │
│  Configuration:                                                                │
│  trade_amount_usdt = 50.0  (from configs/shared.yaml (merged with configs/service_*.yaml))                                  │
│                                                                                │
│  Calculation:                                                                  │
│  quantity = trade_amount_usdt / entry_price                                    │
│                                                                                │
│  Example:                                                                      │
│  - trade_amount_usdt = $50                                                     │
│  - entry_price = $0.0830                                                       │
│  - quantity = 50 / 0.0830 = 602.41 units                                       │
│                                                                                │
│  Minimum quantity check:                                                       │
│  if quantity < 0.001:                                                          │
│      quantity = 0.001  # Exchange minimum                                      │
│                                                                                │
└────────────────────────────────────────────────────────────────────────────────┘
```

---

## Core Modules Reference

All shared analysis logic resides in `internal/core/`:

### swing_analysis.go

| Function | Parameters | Returns | Description |
|----------|------------|---------|-------------|
| `FindSwingPoints` | `candles, cfg` | `(highs, lows)` | Detect local extrema |
| `ApplyBullishCriteria` | `candles, highs, lows` | `(filtered_highs, filtered_lows)` | Filter for HH/unbroken lows |
| `ApplyBearishCriteria` | `candles, highs, lows` | `(filtered_highs, filtered_lows)` | Filter for unbroken highs/LL |
| `FilterSwingsByDirection` | `candles, highs, lows, direction` | `(filtered_highs, filtered_lows)` | Direction-aware filtering |
| `FindLongestIncreasingSubsequence` | `values` | `[]int` | LIS indices (HH/HL structure) |
| `FindLongestDecreasingSubsequence` | `values` | `[]int` | LDS indices (LH/LL structure) |
| `AnalyzeMarketStructure` | `candles, cfg` | `MarketStructureResult` | Swing Subsequence algorithm |

### poi_zones.go

| Function | Parameters | Returns | Description |
|----------|------------|---------|-------------|
| `CreatePOIZonesFromSwings` | `candles, highs, lows, cfg, direction` | `[]POIZone` | Create POI zones with direction-aware boundaries |

### fvg_analysis.go

| Function | Parameters | Returns | Description |
|----------|------------|---------|-------------|
| `FindFairValueGaps` | `candles, direction, cfg` | `[]FVGZone` | Detect FVG patterns |
| `FilterFVGByDirection` | `zones, direction` | `[]FVGZone` | Filter FVG by market type |

### redis.go (Redis keys)

| Function | Parameters | Returns | Description |
|----------|------------|---------|-------------|
| `directionKey` | `symbol` | `string` | Generate `{prefix}:direction:{symbol}` |
| `liquidationKey` | `symbol` | `string` | Generate `{prefix}:liquidation:{symbol}` |
| `executionKey` | `symbol` | `string` | Generate `{prefix}:execution:{symbol}` |

---

## Configuration Reference

### Swing Subsequence Algorithm Parameters

```yaml
redis:
  analysis_timeframe: "4h"           # Timeframe for market structure analysis (configurable)
  
  # Cascading Direction Detection - tries multiple configs until direction found
  # Each entry: [validation_candles, swing_point_lookback]
  direction_detection_cascade:
    - [120, 5]  # First: 120 candles, lookback 5 (widest view)
    - [70, 3]   # Second: 70 candles, lookback 3 (medium view)
    - [30, 3]   # Third: 30 candles, lookback 3 (narrow view)
  
  min_swings_required: 3             # Minimum swing highs AND lows required for direction analysis
  subsequence_threshold_pct: 50.0    # Min % of swings that must form LIS/LDS for trend
  tiebreaker_delta_threshold_pct: 3.0  # Min % delta for tiebreaker to be conclusive
  # BULLISH = LIS(highs) >= threshold AND LIS(lows) >= threshold
  # BEARISH = LDS(highs) >= threshold AND LDS(lows) >= threshold
  # CONFLICT (both valid) = Use first-to-last delta % as tiebreaker (both must exceed threshold)
  # If tiebreaker inconclusive (deltas < threshold) → move to next cascade
  # RANGED = otherwise
  
  # Manipulation Candle Filter - use body instead of range for extreme wicks
  manipulation_filter_enabled: true        # Enable manipulation candle filtering
  manipulation_wick_threshold: 0.65        # Wick % threshold (0.65 = 65% wicks)
  manipulation_atr_multiplier: 3.0         # Range must be >= this × ATR to be manipulation
  
  analysis_interval_seconds: 600     # Service A & B execution interval (configurable)
  execution_interval_seconds: 180    # Service C execution interval (configurable)
  direction_ttl: 30000               # TTL for direction data in seconds (configurable)
  liquidation_ttl: 180000            # TTL for liquidation zone data in seconds (configurable)
```

### Pattern Detection Parameters

```yaml
strategy:
  smart_money_execution:
    candles_required: 10              # Total candles to fetch (configurable)
    analysis_candles: 8               # Candles for analysis (configurable)
    
    # Pattern enables (checked in order: displacement → breakout → swing_point)
    displacement_entry_enabled: true  # Enable/disable displacement entry
    breakout_candle_enabled: true     # Enable/disable Breakout Candle
    swing_point_enabled: true         # Enable/disable swing point pattern
    
    # Displacement Entry Parameters
    displacement_lookback_candles: 20   # Candles to scan for displacement candles
    displacement_min_candles_away: 0    # Require breakout candle to be at least N candles behind the signal candle (0 disables)
    displacement_max_wick_pct: 0.20     # Max wick size as % of range for displacement candle
    displacement_atr_period: 14         # ATR period for body size validation
    displacement_atr_multiplier: 2.0    # Body must be >= ATR × this value
    displacement_rejection_enabled: false # Enable/disable execution-zone invalidation check
    displacement_rejection_pct: 0.50      # Invalidate if candles after breakout retraced into exec-zone body beyond this pct
    displacement_signal_min_wick_pct: 0.30  # Signal candle min wick size as % of its range
    displacement_zone_penetration_pct: 0.50  # Signal wick must penetrate this % into the execution-zone candle range
    displacement_require_liquidation_zone_touch: false # If true, breakout+signal candle bodies must overlap the liquidation zone
    
    # Swing Point Parameters
    pattern_detection_lookback: 3     # Candles to scan for patterns (configurable)
    strong_wick_ratio: 0.35           # Strong wick ratio for Candle A (configurable)
    wick_respect_candles: 10          # Number of candles BEFORE Candle A that must respect swing level (configurable)
    wick_respect_ratio: 0.5           # Ratio of wick for respect level in Steps 2 & 3 (0.5 = 50%, configurable)
    confirmation_margin_percent: 0.0015  # Confirmation buffer (configurable)
    wick_respect_tolerance: 0.0       # Tolerance for wick validation (configurable)
    zone_breakout_confirmation_enabled: false  # Enable/disable Step 4 (configurable)
    
    # General settings
    execution_timeframe: "15m"        # Execution timeframe (configurable: 5m, 15m, 30m, etc.)
    trade_amount_usdt: 10.0           # Position size in USDT (configurable)
    sl_type: "behind_candle"          # Stop loss type: "behind_candle" or "liquidity_zone" (configurable)
```

### Risk Management Parameters

```yaml
risk_management:
  # Fixed TP multipliers (used when adaptive_tp_multiplier.enabled is false)
  tp_multiplier_bullish: 1.5          # TP multiplier for bullish market
  tp_multiplier_bearish: 1.5         # TP multiplier for bearish market
  tp_multiplier_ranged: 1.5          # TP multiplier for ranged market

  # Shared clamp for SL distance % (applies to all patterns)
  adaptive_tp_multiplier:
    max_sl_distance_pct_cap: 0.85     # Hard cap (in %) for SL distance (% of entry)
    min_sl_distance_pct: 0.5          # Min SL distance (in %); trades below this are SKIPPED as noisy
    enforce_max_sl_distance_pct: false # Deprecated: cap only clamps TP lookup
    default_multiplier: 1.3          # Used when distance_pct >= last bracket
    brackets: []                     # Deprecated when tp_multiplier_by_pattern is used

  # Per-pattern TP multiplier tables (preferred)
  tp_multiplier_by_pattern:
    displacement:
      enabled: true
      default_multiplier: 1.5
      brackets:
        - max_sl_distance_pct: 0.10
          tp_multiplier: 10
        - max_sl_distance_pct: 0.20
          tp_multiplier: 1.5
        # ...
    swing_point:
      enabled: true
      default_multiplier: 1.3
      brackets:
        - max_sl_distance_pct: 0.10
          tp_multiplier: 10
        # ...
    breakout_candle:
      enabled: true
      default_multiplier: 1.3
      brackets:
        - max_sl_distance_pct: 0.10
          tp_multiplier: 10
        # ...
```

---

## Data Flow and Pipeline

```
┌──────────────────────────────────────────────────────────────────────────────────────────┐
│                                    COMPLETE PIPELINE                                     │
└──────────────────────────────────────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────────────────────────────────────┐
│ PHASE 1: MARKET STRUCTURE ANALYSIS (Service A - Configurable interval)                 │
├─────────────────────────────────────────────────────────────────────────────────────────┤
│                                                                                         │
│  ┌───────────────────┐                                                                  │
│  │ CoinDCX API       │                                                                  │
│  │ GET /candles      │                                                                  │
│  │ Configurable      │                                                                  │
│  │ timeframe × N     │                                                                  │
│  │ candles           │                                                                  │
│  └─────────┬─────────┘                                                                  │
│            │                                                                            │
│            ▼                                                                            │
│  ┌─────────────────────────────────────────────────────────────────────────────────┐   │
│  │                         SWING DETECTION                                          │   │
│  │  find_swing_points(df, lookback=3)                                               │   │
│  │  ├── Iterate through candles [3, len-3]                                          │   │
│  │  ├── Check if high > all neighbors → swing_high                                  │   │
│  │  └── Check if low < all neighbors → swing_low                                    │   │
│  └─────────────────────────────────────────────────────────────────────────────────┘   │
│            │                                                                            │
│            ▼                                                                            │
│  ┌─────────────────────────────────────────────────────────────────────────────────┐   │
│  │                         SWING SUBSEQUENCE ANALYSIS                               │   │
│  │  analyze_market_structure(df, lookback=config, threshold_pct=config)             │   │
│  │  ├── Find LIS(highs), LDS(highs) for Higher/Lower Highs                          │   │
│  │  ├── Find LIS(lows), LDS(lows) for Higher/Lower Lows                             │   │
│  │  ├── Calculate thresholds: max(2, count × threshold_pct / 100)                   │   │
│  │  ├── BULLISH if LIS(highs) >= thresh AND LIS(lows) >= thresh                     │   │
│  │  └── BEARISH if LDS(highs) >= thresh AND LDS(lows) >= thresh                     │   │
│  └─────────────────────────────────────────────────────────────────────────────────┘   │
│            │                                                                            │
│            ▼                                                                            │
│  ┌─────────────────────────────────────────────────────────────────────────────────┐   │
│  │                         SWING FILTERING                                          │   │
│  │  if direction == "bullish":                                                      │   │
│  │      apply_bullish_criteria() → HH + unbroken lows                               │   │
│  │  elif direction == "bearish":                                                    │   │
│  │      apply_bearish_criteria() → unbroken highs + LL                              │   │
│  │  else:                                                                           │   │
│  │      use raw swings                                                              │   │
│  └─────────────────────────────────────────────────────────────────────────────────┘   │
│            │                                                                            │
│            ▼                                                                            │
│  ┌───────────────────┐                                                                  │
│  │ Redis SETEX       │                                                                  │
│  │ PREFIX:direction:SYM │                                                                  │
│  │ TTL: Configurable (redis.direction_ttl, default: 30000s)                            │
│  └───────────────────┘                                                                  │
│                                                                                         │
└─────────────────────────────────────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────────────────────────────────────┐
│ PHASE 2: LIQUIDATION ZONE ANALYSIS (Service B - Configurable interval)                 │
├─────────────────────────────────────────────────────────────────────────────────────────┤
│                                                                                         │
│  ┌───────────────────┐                                                                  │
│  │ Redis GET         │                                                                  │
│  │ PREFIX:direction:SYM │                                                                  │
│  │ {direction, swings}│                                                                 │
│  └─────────┬─────────┘                                                                  │
│            │                                                                            │
│            ▼                                                                            │
│  ┌─────────────────────────────────────────────────────────────────────────────────┐   │
│  │                         POI ZONE CREATION                                        │   │
│  │  create_poi_zones_from_swings(df, highs, lows, direction)                        │   │
│  │  ├── Sort highs by price desc → top 2 → resistance zones                         │   │
│  │  ├── Sort lows by price asc → bottom 2 → support zones                           │   │
│  │  ├── Zone boundaries:                                                            │   │
│  │  │   ├── bullish/bearish: full candle [low, high]                                │   │
│  │  │   └── ranged: wick only [body_edge, extreme]                                  │   │
│  │  └── Return list of zone dicts                                                   │   │
│  └─────────────────────────────────────────────────────────────────────────────────┘   │
│            │                                                                            │
│            ▼                                                                            │
│  ┌─────────────────────────────────────────────────────────────────────────────────┐   │
│  │                         BOS DETECTION                                            │   │
│  │  Find breaks of structure:                                                       │   │
│  │  ├── Bullish: candle closes above swing high → prev candle = support POI         │   │
│  │  └── Bearish: candle closes below swing low → prev candle = resistance POI       │   │
│  └─────────────────────────────────────────────────────────────────────────────────┘   │
│            │                                                                            │
│            ▼                                                                            │
│  ┌─────────────────────────────────────────────────────────────────────────────────┐   │
│  │                         FVG DETECTION                                            │   │
│  │  find_fair_value_gaps(df, direction)                                             │   │
│  │  ├── Bullish FVG: C1.low > C3.high → support zone                                │   │
│  │  └── Bearish FVG: C3.low > C1.high → resistance zone                             │   │
│  └─────────────────────────────────────────────────────────────────────────────────┘   │
│            │                                                                            │
│            ▼                                                                            │
│  ┌───────────────────┐                                                                  │
│  │ Redis SETEX       │                                                                  │
│  │ PREFIX:liquidation:SYM│                                                                 │
│  │ TTL: Configurable (redis.liquidation_ttl, default: 180000s)                          │
│  └───────────────────┘                                                                  │
│                                                                                         │
└─────────────────────────────────────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────────────────────────────────────┐
│ PHASE 3: TRADE EXECUTION (Service C - Configurable interval)                            │
├─────────────────────────────────────────────────────────────────────────────────────────┤
│                                                                                         │
│  ┌───────────────────┐                                                                  │
│  │ Redis KEYS        │                                                                  │
│  │ PREFIX:liquidation:* │                                                                  │
│  │ Get active symbols│                                                                  │
│  └─────────┬─────────┘                                                                  │
│            │                                                                            │
│            ▼                                                                            │
│  ┌───────────────────┐                                                                  │
│  │ CoinDCX API       │                                                                  │
│  │ GET /candles      │                                                                  │
│  │ Configurable      │                                                                  │
│  │ execution         │                                                                  │
│  │ timeframe × N     │                                                                  │
│  │ candles           │                                                                  │
│  └─────────┬─────────┘                                                                  │
│            │                                                                            │
│            ▼                                                                            │
│  ┌─────────────────────────────────────────────────────────────────────────────────┐   │
│  │                         ZONE CHECK                                               │   │
│  │  For each POI zone:                                                              │   │
│  │  ├── Check if candle A or B touches zone                                         │   │
│  │  │   (poi_low <= candle.low <= poi_high OR                                       │   │
│  │  │    poi_low <= candle.high <= poi_high)                                        │   │
│  │  └── If touched → proceed to pattern validation                                  │   │
│  └─────────────────────────────────────────────────────────────────────────────────┘   │
│            │                                                                            │
│            ▼                                                                            │
│  ┌─────────────────────────────────────────────────────────────────────────────────┐   │
│  │                         PATTERN VALIDATION                                       │   │
│  │  _check_reversal_pattern(candle_a, candle_b, direction, df)                      │   │
│  │  ├── Step 1: Strong wick check (lower_wick/range >= strong_wick_ratio)             │   │
│  │  ├── Step 1.5: Swing validation (prev 5 candles respect level)                   │   │
│  │  ├── Step 2: Confirmation (B closes beyond A + margin)                           │   │
│  │  └── Step 3: Failed auction (all candles after A, including developing,        │   │
│  │              must respect wick level via wick_respect_ratio, default 50%)       │   │
│  └─────────────────────────────────────────────────────────────────────────────────┘   │
│            │                                                                            │
│            ▼ (if pattern valid)                                                         │
│  ┌─────────────────────────────────────────────────────────────────────────────────┐   │
│  │                         TRADE EXECUTION                                          │   │
│  │  ├── Get live price from API                                                     │   │
│  │  ├── Calculate SL = zone boundary                                                │   │
│  │  ├── Calculate TP = entry ± (SL_distance × tp_multiplier)                        │   │
│  │  ├── Calculate quantity = trade_amount / entry_price                             │   │
│  │  ├── Check for existing position                                                 │   │
│  │  └── Place MARKET order with SL/TP                                               │   │
│  └─────────────────────────────────────────────────────────────────────────────────┘   │
│            │                                                                            │
│            ▼                                                                            │
│  ┌───────────────────┐     ┌───────────────────┐                                       │
│  │ CoinDCX API       │     │ MongoDB           │                                       │
│  │ POST /order       │     │ trades collection │                                       │
│  │ Market + SL/TP    │     │ Store trade data  │                                       │
│  └───────────────────┘     └───────────────────┘                                       │
│                                                                                         │
└─────────────────────────────────────────────────────────────────────────────────────────┘
```

---

## Files Structure

```
go-scalping/
├── configs/
│   ├── shared.yaml                    # Shared config (deep-merged with service configs)
│   ├── service_a.yaml                 # Service A overrides
│   ├── service_b.yaml                 # Service B overrides
│   └── service_c.yaml                 # Service C overrides
├── internal/
│   ├── core/                          # Shared analysis modules (swings/BOS/FVG/POI/patterns)
│   ├── services/
│   │   ├── direction/service.go       # Service A implementation
│   │   ├── liquidation/service.go     # Service B implementation
│   │   └── execution/service.go       # Service C implementation
│   ├── exchange/                      # CoinDCX client + signing + rounding/precision
│   │   └── coindcx.go
│   └── repository/                    # Redis + MongoDB
│       ├── redis.go
│       └── mongodb.go
├── cmd/                               # Go “scripts” + service entry points
│   ├── service_a/main.go
│   ├── service_b/main.go
│   ├── service_c/main.go
│   ├── validate_step1_direction/main.go
│   ├── validate_step2_liquidation/main.go
│   ├── validate_step3_execution/main.go
│   └── monitor_services/main.go
├── static/markets_details.json        # Cached CoinDCX market precision/increments
└── src/ui/                            # Next.js UI
```
