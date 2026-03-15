# Fair Value Gap (FVG) Algorithm

**This section documents the complete Fair Value Gap algorithm that works in conjunction with the CHOCH detection.**

---

## FVG Algorithm Overview

The Fair Value Gap (FVG) algorithm identifies imbalances in price action that represent institutional order flow inefficiencies, providing high-probability entry opportunities after CHOCH confirmation.

### Core SMC Principles Implemented

1. **Institutional Flow Tracking**: FVGs mark areas where smart money moved aggressively
2. **Timing Precision**: Only FVGs within specific momentum windows are considered (extreme swing to last closed candle)
3. **Entry Optimization**: ALL valid FVGs and Order Blocks are published for multi-zone monitoring
4. **Gap Validity**: Only unfilled gaps remain valid for trading
5. **Optimal Zone Entry**: Entry price must be within premium/discount zone

### Multi-Zone Entry Strategy

The algorithm publishes ALL valid entry zones (FVGs and Order Blocks) to Redis. The execution service monitors all zones simultaneously and enters when price reacts to any of them.

**Benefits**:
- **Multiple Entry Opportunities**: More entry opportunities across multiple zones
- **Better Risk Distribution**: Not dependent on a single zone
- **Institutional Alignment**: Captures reactions at any valid imbalance

---

## FVG Detection Logic

### Bullish FVG (Support Zone)

```text
Pattern: C1 → C2 → C3
Condition: C3.Low > C1.High (upward gap exists)
Requirements:
- C2 must be bullish candle (C2.Close > C2.Open)
- Gap size must exceed ATR threshold
- Gap must not be completely filled
```

### Bearish FVG (Resistance Zone)

```text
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

### Gap Validity States

- **VALID**: Untouched or partially filled gaps
- **INVALID**: Completely crossed gaps

---

## Timing Window Filter

### BOS Range Filter - FVGs Must Overlap with Internal Structure

FVGs are filtered to only include those that overlap with the price range between the last two BOS (Break of Structure) candles.

```text
IMPORTANT: The range is calculated EXCLUDING the BOS candles themselves.

For both Bearish and Bullish:
1. Find the last two BOS levels
2. Find the LOWEST LOW between them (excluding BOS candles)
3. Find the HIGHEST HIGH between them (excluding BOS candles)
4. FVG must overlap with this range [lowestLow, highestHigh]
```

### Why This Filter?

- **Relevance**: FVGs within the internal structure are part of the current institutional move
- **Timing**: Ensures FVGs are from the recent momentum window
- **Quality**: Filters out old FVGs that may no longer be relevant

### Age Validation - FVG Age Relative to CHOCH Break

FVGs are also filtered by their age relative to the CHOCH break candle:

```text
- FVGs formed BEFORE the CHOCH break candle → Always valid
- FVGs formed AFTER the CHOCH break candle → Must be within fvg_max_age_after_choch_candles

Example with fvg_max_age_after_choch_candles = 5:
  CHOCH Break at index 100
  FVG at index 95 → VALID (before break)
  FVG at index 103 → VALID (3 candles after break, within limit)
  FVG at index 108 → INVALID (8 candles after break, exceeds limit)
```

### Configuration

| Parameter | Description | Default |
|-----------|-------------|---------|
| `fvg_max_age_after_choch_candles` | Max candles AFTER CHOCH break for FVG to be valid | 5 |

---

## FVG Multi-Zone Strategy

The algorithm publishes ALL valid FVGs within the timing window. The execution service monitors all zones and enters when price reacts to any of them.

### Why Multi-Zone

1. **Multiple Entry Opportunities**: More chances to enter trades
2. **Better Coverage**: Captures reactions at any valid imbalance
3. **Institutional Alignment**: Smart money creates multiple imbalances
4. **Risk Distribution**: Not dependent on a single zone

### Selection Process

1. **Filter**: Only FVGs within valid timing window (extreme swing ↔ last closed candle)
2. **Validate**: Direction alignment and zone requirements
3. **Filter OB Overlap**: Discard FVGs that fall within Order Block impulsive move ranges
4. **Publish**: ALL remaining valid FVGs to Redis
5. **Monitor**: Execution service checks all zones for price reaction

---

## FVG Filtering: Order Block Impulsive Move Exclusion

When both FVGs and Order Blocks are detected, FVGs that form within an Order Block's impulsive move range are automatically discarded. This is because:

1. **OB is Superior Entry**: Trading from the Order Block origin provides better risk:reward
2. **Avoid Redundancy**: The FVG is part of the same institutional move as the OB
3. **Cleaner Zones**: Reduces noise by prioritizing the primary pattern

### Filtering Logic

```go
// For each FVG, check if it falls within any OB's impulsive move range
for _, fvg := range fvgPatterns {
    for _, ob := range obPatterns {
        if fvg.PatternCandleIdx >= ob.ImpulsiveStartIdx && 
           fvg.PatternCandleIdx <= ob.ImpulsiveEndIdx {
            // FVG is within OB impulsive move - DISCARD
            break
        }
    }
}
```

### Example

```text
Order Block detected at index 200
  - ImpulsiveStartIdx: 200 (OB candle)
  - ImpulsiveEndIdx: 210 (end of impulsive move)

FVG detected at index 205
  - Falls within OB impulsive range [200, 210]
  - FVG is DISCARDED

FVG detected at index 215
  - Outside OB impulsive range
  - FVG is KEPT
```

---

## Complete SMC Integration Flow

### CHOCH + FVG Trading Flow

```text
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
   ├─ Publish ALL valid FVGs to Redis
   ├─ Calculate Entry Price (60% mitigation) for each
   ├─ Validate Entry vs Zone (premium/discount)
   └─ Calculate Stop Loss (behind protected swing)
5. Order Execution:
   ├─ Monitor ALL published zones
   ├─ Enter when price reacts to any zone
   ├─ Set Stop Loss behind Extreme Swing Point
   └─ Monitor for Fill and Management
```

### Integration Points

1. **CHOCH Confirmation**: Provides protected swing for SL calculation
2. **Liquidation Zones**: FVGs must overlap with institutional zones
3. **Entry Calculation**: 60% into selected valid FVG (configurable)
4. **Entry Validation**: Must be within optimal zone (premium/discount)
5. **Risk Management**: SL at protected swing point from CHOCH

---

## Configuration Parameters

### FVG Settings in service_watchlist.yaml

```yaml
strategy:
  smart_money_execution:
    # FVG Configuration
    fvg_enabled: true
    fvg_entry_level_pct: 0.60                    # 60% mitigation into FVG
    fvg_min_gap_atr_pct: 0.20                    # Minimum gap size as % of ATR (20%)
    fvg_mitigation_pct: 0.618                    # Fib retracement for refined zone (61.8%)
    fvg_swing_lookback: 10                       # Lookback for swing point detection (SL)
    
    # Age Validation
    fvg_max_age_after_choch_candles: 5           # Max candles after CHOCH break for FVG
    
    # CHOCH Integration (FVG requires CHOCH confirmation)
    choch_max_age_candles: 10                    # Maximum CHOCH age from present
```

### FVG Refined Zone (Fib Retracement)

The FVG refined zone is calculated using the `fvg_mitigation_pct` (default 0.618 = 61.8%):

```text
For Bullish FVG (price retraces DOWN into gap):
  - refinedBottom = gapBottom
  - refinedTop = gapBottom + (gapSize × mitigationPct)

For Bearish FVG (price retraces UP into gap):
  - refinedTop = gapTop
  - refinedBottom = gapTop - (gapSize × mitigationPct)
```

**Note**: ALL valid FVGs are published to Redis with both raw zone and refined zone. The execution service monitors all zones and enters when price reacts to any of them.

### ATR Configuration in Code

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

### Market Setup

- **Direction**: Bearish (from Service A)
- **Liquidation Zone**: [1.9206, 1.9469] (from Service B)
- **Extreme Swing**: 1.9976 @ idx=446 (highest swing)
- **CHOCH Break**: 1.9372 @ idx=448 (first break below target)

### FVG Analysis Process

1. **Timing Window**: Candles 446-448 (very narrow - 2 candles)
2. **FVG Search**: Look for bearish FVGs at idx 446, 447, or 448
3. **Gap Validation**: Check ATR threshold and unfilled status
4. **Zone Overlap**: Must overlap with liquidation zone [1.9206, 1.9469]
5. **Entry Calculation**: If valid FVG found → 10% mitigation entry

---

## FVG Detection Pipeline Components

| Component | Description |
|-----------|-------------|
| `TimingFilter` | Filters FVGs by timing window (extreme swing to last closed candle) |
| `DirectionFilter` | Filters FVGs by direction alignment |
| `ZoneOverlapFilter` | Filters FVGs by liquidation zone overlap (when enabled) |
| `DefaultEntryCalculator` | Calculates entry price (60% into FVG) |
| `OptimalZoneEntryValidator` | Validates entry is within premium/discount zone |
| `SwingBasedStopLossCalculator` | Calculates SL behind protected swing |

**Note**: ALL valid FVGs are returned (no selection/filtering to single FVG).

---

## Performance Notes

- FVG analysis: O(n²) complexity for gap testing
- CHOCH detection: O(n) for swing point validation
- Liquidity target generation: O(n) for swing filtering and sorting
- Combined: Optimized with early exits and filtered processing
- Pipeline architecture allows easy extension and testing

---

## Related Documentation

- [SMC Overview](./smc-overview.md)
- [CHOCH Algorithm](./smc-choch-algorithm.md)
- [Entry, SL, TP](./smc-entry-sl-tp.md)
- [Execution Service](./smc-execution-service.md)
