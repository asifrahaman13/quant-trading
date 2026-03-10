# Order Block Algorithm

**This section documents the complete Order Block detection algorithm, including impulsive move tracking, engulfed candle filtering, invalidation rules, and FVG filtering.**

---

## Order Block Overview

An Order Block (OB) represents the last opposite-colored candle before a significant impulsive move. It marks an area where institutional orders were placed, making it a high-probability entry zone for future price reactions.

### Core SMC Principles Implemented

1. **Institutional Footprint**: OBs mark areas where smart money accumulated/distributed
2. **Impulsive Move Validation**: Requires significant displacement after the OB candle
3. **Engulfed Candle Filtering**: Consolidation candles are ignored for cleaner detection
4. **Invalidation Rules**: OBs become invalid when price closes through them
5. **FVG Filtering**: FVGs within OB impulsive moves are discarded (OB is superior entry)

---

## Order Block Detection Logic

### Bearish Order Block (Resistance Zone)

```text
Pattern: Last BULLISH candle before impulsive BEARISH move
Requirements:
- OB candle is bullish (close > open)
- Followed by MinImpulsive bearish candles (default: 1)
- Displacement from OB body to lowest point >= OB body × DisplacementMult
- Allows up to MaxOppositeInMove opposite candles within the sequence
```

### Bullish Order Block (Support Zone)

```text
Pattern: Last BEARISH candle before impulsive BULLISH move
Requirements:
- OB candle is bearish (close < open)
- Followed by MinImpulsive bullish candles (default: 1)
- Displacement from OB body to highest point >= OB body × DisplacementMult
- Allows up to MaxOppositeInMove opposite candles within the sequence
```

---

## Engulfed Candle Filtering

Before analyzing impulsive moves, the algorithm filters out "engulfed" candles - candles whose body is completely contained within the previous significant candle's body range. This removes noise and consolidation from the analysis.

### How It Works

```text
1. Start from the most recent candle (anchor)
2. Go backwards through candles
3. For each candle, check if its body is engulfed by the anchor's body:
   - Body High <= Anchor Body High
   - Body Low >= Anchor Body Low
4. If engulfed → skip it (consolidation noise)
5. If NOT engulfed → it's significant, add to filtered list, make it new anchor
6. Process only filtered "significant" candles for impulsive move detection
```

### Visual Example

```text
Anchor Candle:
    ┌─────┐
    │     │
    ├─────┤ Body High = 105
    │█████│
    │█████│ ← Anchor Body
    │█████│
    ├─────┤ Body Low = 100
    │     │
    └─────┘

Engulfed Candle (FILTERED OUT):
    ┌─────┐
    │     │
    ├─────┤ Body High = 103 (≤ 105 ✓)
    │█████│
    ├─────┤ Body Low = 101 (≥ 100 ✓)
    │     │
    └─────┘
    → Body is within [100, 105] → IGNORED

Significant Candle (KEPT):
    ┌─────┐
    │     │
    ├─────┤ Body High = 108 (> 105 ✗)
    │█████│
    │█████│
    ├─────┤ Body Low = 102
    │     │
    └─────┘
    → Body breaks above anchor → SIGNIFICANT
```

### Benefits

1. **Cleaner Detection**: Removes small consolidation candles that don't contribute to the move
2. **Better OB Identification**: Focuses on candles that actually moved price
3. **Reduced Noise**: Filters out indecision/ranging periods within impulsive moves

---

## Detection Start Point

Order Block detection starts **5 candles before the extreme swing point**. This ensures the OB candle that forms just before the swing high/low is included in the scan.

```go
// Start 5 candles before the swing to include potential OB candles
startIdx = chochResult.SwingIndex - 5
if startIdx < 0 {
    startIdx = 0
}
```

### Why 5 Candles Before?

- The OB candle is typically the **last opposite candle before the swing**
- The swing candle itself might be part of the impulsive move
- Starting earlier ensures we don't miss valid OBs at the swing point

---

## Impulsive Move Tracking

Each Order Block tracks its impulsive move range using two indices:

| Field | Description |
|-------|-------------|
| `ImpulsiveStartIdx` | Index of the OB candle (start of impulsive move) |
| `ImpulsiveEndIdx` | Index where the impulsive move ends |

### Impulsive Move Detection Algorithm

```text
1. Filter out engulfed candles to get "significant" candles only
2. Start from an impulsive candle
3. Go backwards through significant candles, counting impulsive ones
4. Allow up to MaxOppositeInMove consecutive opposite candles
5. When we hit MaxOppositeInMove+1 consecutive opposite candles, the move breaks
6. The FIRST opposite candle in the breaking streak is the OB candle
```

### Index Adjustment

When Order Blocks are detected from a sliced candle array, all indices are adjusted back to the original array:

```go
for i := range orderBlocks {
    orderBlocks[i].StartIdx += startIdx
    orderBlocks[i].EndIdx += startIdx
    orderBlocks[i].ImpulsiveStartIdx += startIdx
    orderBlocks[i].ImpulsiveEndIdx += startIdx
}
```

---

## Mandatory Break of Structure (BOS) Validation

**Every valid Order Block MUST lead to a Break of Structure.** This is a mandatory validation - Order Blocks that don't cause a BOS are discarded.

### BOS Requirement

| OB Direction | BOS Requirement |
|--------------|-----------------|
| **Bearish OB** | At least one candle must **CLOSE** below the previous swing low |
| **Bullish OB** | At least one candle must **CLOSE** above the previous swing high |

### Critical: Candle CLOSE, Not Wick

The BOS validation requires a **candle close** beyond the swing point, not just a wick touch. This ensures genuine structure breaks rather than false breakouts.

```text
❌ INVALID: Wick touches below swing low but closes above it
   ┌─────┐
   │█████│ Close (above swing low)
   │█████│
   ├─────┤
   │     │
   │     │ Wick (below swing low - doesn't count!)
   └─────┘
   ─────── Swing Low

✅ VALID: Candle body closes below swing low
   ┌─────┐
   │     │
   ├─────┤
   │█████│
   │█████│ Close (below swing low - BOS confirmed!)
   └─────┘
   ─────── Swing Low
```

### BOS Detection Algorithm

```go
// For bearish OB: Find previous swing low, check if any candle CLOSED below it
for i := obIdx; i <= moveEndIdx; i++ {
    if candles[i].Close < previousSwingLow {
        // BOS validated - candle CLOSED below swing low
        return true
    }
}
// No candle closed below swing low - OB is INVALID
return false
```

### Swing Point Lookback

The algorithm searches for swing points within the configured `swing_point_lookback` range before the OB candle. This uses the same lookback value as other swing point detection in the system.

```yaml
strategy:
  smart_money_execution:
    swing_point_lookback: 5  # Used for BOS validation
```

---

## Order Block Invalidation

An Order Block is invalidated when any **closed** candle (after the impulsive move) closes 50% into the opposite side of the OB zone.

### Invalidation Rules

| Direction | Invalidation Condition |
|-----------|------------------------|
| **Bearish OB** | Any candle closes ABOVE 50% of OB zone |
| **Bullish OB** | Any candle closes BELOW 50% of OB zone |

### Key Points

1. **Only check candles AFTER the impulsive move ends** (`ImpulsiveEndIdx + 1`)
2. **Exclude the latest developing candle** (it's not yet closed)
3. **Candles within the impulsive move do NOT trigger invalidation**

### Invalidation Logic

```go
obMidPoint := ob.Low + (ob.High-ob.Low)*0.5
lastClosedIdx := len(candles) - 2  // Exclude developing candle

// Start checking from after the impulsive move ends
invalidationStartIdx := ob.ImpulsiveEndIdx + 1

for i := invalidationStartIdx; i <= lastClosedIdx; i++ {
    closePrice := candles[i].Close
    
    if direction == "bearish" && closePrice > obMidPoint {
        // Bearish OB invalidated - candle closed above 50%
        isInvalidated = true
        break
    }
    
    if direction == "bullish" && closePrice < obMidPoint {
        // Bullish OB invalidated - candle closed below 50%
        isInvalidated = true
        break
    }
}
```

### Why Only After Impulsive Move?

The impulsive move candles are expected to retrace into the OB zone - this is normal price action. Only candles that form **after** the impulsive move completes should be considered for invalidation.

---

## FVG Filtering Based on OB Impulsive Moves

When both FVGs and Order Blocks are detected, FVGs that form within an Order Block's impulsive move range are automatically discarded.

### Rationale

1. **OB is Superior Entry**: Trading from the OB origin provides better risk:reward
2. **Avoid Redundancy**: The FVG is part of the same institutional move
3. **Cleaner Zones**: Reduces noise by prioritizing the primary pattern

### Filtering Logic

```go
func filterFVGsOutsideOBImpulsiveMoves(fvgPatterns, obPatterns) {
    for _, fvg := range fvgPatterns {
        for _, ob := range obPatterns {
            if fvg.PatternCandleIdx >= ob.ImpulsiveStartIdx && 
               fvg.PatternCandleIdx <= ob.ImpulsiveEndIdx {
                // FVG is within OB impulsive move - DISCARD
                break
            }
        }
    }
}
```

### Example

```text
Order Block at index 200:
  - ImpulsiveStartIdx: 200
  - ImpulsiveEndIdx: 210

FVG at index 205: DISCARDED (within [200, 210])
FVG at index 215: KEPT (outside impulsive range)
```

---

## Order Block Zone Selection

Order Block zones can be defined using either the full candle range (High/Low) or the candle body (Open/Close), depending on the candle's volatility relative to ATR.

### ATR-Based Dynamic Zone Selection

When a candle has an unusually large range (indicating potential manipulation or high volatility), using the full range may result in a zone that's too wide. The algorithm dynamically selects the zone boundaries:

```text
If candle_range > ATR × order_block_atr_multiplier:
    Zone = Candle Body (Open/Close)
    Rationale: Large wick likely manipulation, body is more reliable
Else:
    Zone = Full Range (High/Low)
    Rationale: Normal candle, full range represents valid structure
```

### Configuration

```yaml
strategy:
  smart_money_execution:
    order_block_atr_period: 14           # ATR calculation period
    order_block_atr_multiplier: 1.5      # Threshold for body vs range selection
```

### Visual Example

```text
Large Range Candle (Range > 1.5 × ATR):
    ┌─────┐ High
    │     │
    │     │ ← Wick (ignored)
    │     │
    ├─────┤ Body High (Zone High)
    │█████│
    │█████│ ← Body (Zone)
    │█████│
    ├─────┤ Body Low (Zone Low)
    │     │
    │     │ ← Wick (ignored)
    └─────┘ Low

Normal Candle (Range ≤ 1.5 × ATR):
    ┌─────┐ High (Zone High)
    │     │
    │█████│
    │█████│ ← Full Range (Zone)
    │█████│
    │     │
    └─────┘ Low (Zone Low)
```

---

## Configuration Parameters

### Order Block Settings in service_watchlist.yaml

```yaml
strategy:
  smart_money_execution:
    # Order Block Configuration
    order_block_enabled: false                    # Enable/disable OB detection
    order_block_entry_level_pct: 0.50             # 50% mitigation into OB
    order_block_min_impulsive: 2                  # Minimum impulsive candles
    order_block_max_lookback: 300                 # Maximum candles to scan
    order_block_displacement_mult: 2.5            # Displacement multiplier
    order_block_max_opposite_in_move: 2           # Allowed opposite candles in sequence
    
    # ATR-based zone selection
    order_block_atr_period: 14                    # ATR period for zone selection
    order_block_atr_multiplier: 0.786             # Use body if range > ATR × multiplier
```

### Order Block Settings in service_liquidation.yaml

```yaml
strategy:
  smart_money_liquidation:
    # HTF Order Block zones - Last opposing candle before impulse move
    order_block_zones_enabled: true
    order_block_min_candles: 2                    # Minimum candles for valid OB
    order_block_max_age_candles: 186              # Maximum age of OB in candles
    order_block_min_strength: 0.3                 # Minimum strength score
    order_block_min_impulsive: 1                  # Minimum impulsive candles in the move
    order_block_max_lookback: 186                 # Maximum candles to look back for OB
    order_block_displacement_mult: 1.5            # Displacement must be >= this × OB candle range
    order_block_max_opposite_in_move: 2           # Max opposite candles allowed within impulsive move
    
    # Zone selection: if candle range > ATR × multiplier, use body instead of full range
    order_block_atr_period: 14
    order_block_atr_multiplier: 0.786
```

---

## Order Block Data Structures

### OrderBlockConfig

```go
type OrderBlockConfig struct {
    MinImpulsive      int     // Minimum impulsive candles in the move
    MaxLookback       int     // Maximum candles to look back for OB
    DisplacementMult  float64 // Displacement must be >= this × OB body
    MaxOppositeInMove int     // Max opposite candles allowed within impulsive move
    ATRPeriod         int     // ATR period for zone selection (default: 14)
    ATRMultiplier     float64 // If candle range > ATR × this, use body (default: 0.786)
    SwingLookback     int     // Swing lookback for BOS validation
}
```

### OrderBlock Model

```go
type OrderBlock struct {
    High              float64   // OB zone high (candle high)
    Low               float64   // OB zone low (candle low)
    Direction         string    // "bullish" or "bearish"
    StartIdx          int       // OB candle index
    EndIdx            int       // End of OB formation
    IsValid           bool      // Validity status
    ImpulsiveStartIdx int       // Start of impulsive move (OB candle)
    ImpulsiveEndIdx   int       // End of impulsive move
}
```

### PatternResult for Order Block

```go
type PatternResult struct {
    PatternType       string    // "order_block"
    Direction         string    // Trade direction
    EntryPrice        float64   // 50% into OB zone
    PatternSLPrice    float64   // Stop loss price
    StructureHigh     float64   // OB zone high
    StructureLow      float64   // OB zone low
    PatternCandleIdx  int       // OB candle index
    ImpulsiveStartIdx int       // Start of impulsive move
    ImpulsiveEndIdx   int       // End of impulsive move
}
```

---

## Code Organization

### File Structure

```text
internal/
├── core/
│   └── orderblock.go              ← Order Block detection logic
│       ├── OrderBlockConfig       ← Configuration struct
│       ├── OrderBlockDetector     ← Main detector struct
│       ├── DetectOrderBlocks()    ← Detection algorithm
│       ├── DetectMostRecentOrderBlock() ← Single OB detection
│       ├── filterEngulfedCandles()      ← Consolidation filtering
│       └── isBodyEngulfedByAnchor()     ← Body containment check
│
├── interfaces/
│   └── services.go
│       └── OrderBlockDetector     ← Interface definition
│
└── models/
    └── pattern.go
        └── OrderBlock             ← Data structure
```

### Interface Definition

```go
// OrderBlockDetector defines the interface for Order Block detection.
type OrderBlockDetector interface {
    // DetectOrderBlocks finds all valid Order Blocks in the candle data.
    DetectOrderBlocks(candles models.CandleSlice, direction string) []models.OrderBlock

    // DetectMostRecentOrderBlock finds the most recent valid Order Block.
    DetectMostRecentOrderBlock(candles models.CandleSlice, direction string) *models.OrderBlock
}
```

### Compile-Time Verification

```go
// Ensures OrderBlockDetector implements the interface
var _ interfaces.OrderBlockDetector = (*OrderBlockDetector)(nil)
```

---

## Related Documentation

- [SMC Overview](./smc-overview.md)
- [FVG Algorithm](./smc-fvg-algorithm.md)
- [CHOCH Algorithm](./smc-choch-algorithm.md)
- [Execution Service](./smc-execution-service.md)
- [Entry, SL, TP](./smc-entry-sl-tp.md)
