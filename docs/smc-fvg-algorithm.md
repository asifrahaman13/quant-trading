# Fair Value Gap (FVG) Algorithm

**This section documents the complete Fair Value Gap algorithm that works in conjunction with the CHOCH detection.**

---

## FVG Algorithm Overview

The Fair Value Gap (FVG) algorithm identifies imbalances in price action that represent institutional order flow inefficiencies, providing high-probability entry opportunities after CHOCH confirmation.

### Core SMC Principles Implemented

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

### Gap Validity States

- **VALID**: Untouched or partially filled gaps
- **INVALID**: Completely crossed gaps

---

## Timing Window Filter

### SMC Timing Rule - FVGs Only Valid Within Momentum Window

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

### Timing Window Examples

#### Bearish Market Setup
```
Highest Swing (idx=100) → FVG1 (idx=120) → CHOCH Break (idx=160) → FVG2 (idx=180) → Current (idx=200)
                           ✅ VALID                                  ✅ VALID        ❌ INVALID (developing)
```

#### Bullish Market Setup
```
Lowest Swing (idx=100) → FVG1 (idx=120) → CHOCH Break (idx=160) → FVG2 (idx=180) → Current (idx=200)
                          ✅ VALID                                  ✅ VALID        ❌ INVALID (developing)
```

### Rejection Reasons

- **Before Extreme Swing**: "Not part of current institutional move"
- **Developing Candle**: "Candle not yet closed"

---

## FVG Selection Strategy

The algorithm selects the **oldest FVG** within the valid timing window that overlaps with the liquidation zone.

### Why Oldest FVG

1. **Closest to Institutional Move**: First imbalance created by smart money
2. **Highest Momentum**: Maximum institutional flow velocity  
3. **Best Risk-Reward**: Closest to the source of the move
4. **Least Likely to be Filled**: Fresh institutional inefficiency

### Selection Process

1. **Filter**: Only FVGs within valid timing window (extreme swing ↔ CHOCH break)
2. **Sort**: Chronological order (oldest first)
3. **Select**: First valid FVG that overlaps liquidation zone
4. **Validate**: Direction alignment and zone requirements

---

## Complete SMC Integration Flow

### CHOCH + FVG Trading Flow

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

### Integration Points

1. **CHOCH Confirmation**: Provides protected swing for SL calculation
2. **Liquidation Zones**: FVGs must overlap with institutional zones
3. **Entry Calculation**: 60% into selected valid FVG (configurable)
4. **Entry Validation**: Must be within optimal zone (premium/discount)
5. **Risk Management**: SL at protected swing point from CHOCH

---

## Configuration Parameters

### FVG Settings in service_execution.yaml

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
| `FirstFVGSelector` / `LastFVGSelector` | Selects oldest or newest FVG |
| `DefaultEntryCalculator` | Calculates entry price (60% into FVG) |
| `OptimalZoneEntryValidator` | Validates entry is within premium/discount zone |
| `CHOCHBasedStopLossCalculator` | Calculates SL behind protected swing |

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
