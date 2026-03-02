# Execution Service (5M Timeframe)

**Purpose**: Execute precise SMC entries within 4H liquidity zones using 5M structure analysis.

---

## Pattern Detection Hierarchy

### 1. CHOCH (Change of Character) - CONFIRMATION

- **Purpose**: Confirms structure change and provides swing point reference  
- **Mode**: Used as confirmation for FVG/Order Block entries when `choch_enabled: true`
- **Flow**: CHOCH confirms → Look for FVG/Order Block → Precise entry
- **Entry Level**: Configurable via `choch_entry_level_pct` (default: 0.50)

### 2. Fair Value Gap (FVG) - PRIMARY ENTRY

- **Formation**: 3-candle gap structure with institutional timing
- **Entry**: 60% mitigation of gap range (configurable via `fvg_entry_level_pct`)
- **Multi-Zone**: ALL valid FVGs are published; execution monitors all zones
- **Zone Overlap**: Configurable via `fvg_require_liquidation_zone_touch` (default: false)
- **FVG Filtering**: FVGs that form within an Order Block's impulsive move range are automatically discarded

### 3. Order Block - SECONDARY ENTRY

- **Formation**: Opposite candle before impulsive move with displacement validation
- **Entry**: 50% mitigation of Order Block body (configurable via `order_block_entry_level_pct`)
- **Impulsive Move**: Requires `order_block_min_impulsive` candles (default: 2), allows up to `order_block_max_opposite_in_move` opposite candles within the sequence (default: 1)
- **Displacement**: Movement from OB body to extreme point must be >= OB body × `order_block_displacement_mult`
- **Detection Start**: Begins 5 candles before the extreme swing point to capture OB candles that form just before the swing
- **Invalidation**: OB is invalidated if any candle AFTER the impulsive move closes 50% into the opposite side of the OB zone

---

## LTF Confirmation Patterns

The execution service uses Lower Timeframe (LTF) confirmation patterns to validate entries. These patterns are checked when price touches or penetrates an entry zone.

All pattern detection logic is centralized in `internal/core/candlestick_patterns.go` and implements the `CandlestickPatternDetector` interface.

### Zone Touch Logic

The system checks if **any** of the last X candles (configurable) touched or penetrated the entry zone, not just the current price:

```go
// For each candle in the lookback period:
// - Long: candle.Low <= zoneHigh (touched from above or penetrated)
// - Short: candle.High >= zoneLow (touched from below or penetrated)
```

### Available Confirmation Patterns

| Pattern | Direction | Candles | Description |
|---------|-----------|---------|-------------|
| **Engulfing** | Both | 2 | Current candle engulfs previous body |
| **Morning Star** | Bullish | 3 | Large bearish → Small body → Large bullish |
| **Evening Star** | Bearish | 3 | Large bullish → Small body → Large bearish |
| **Tweezer Bottom** | Bullish | 2 | Matching lows with reversal |
| **Tweezer Top** | Bearish | 2 | Matching highs with reversal |
| **Three White Soldiers** | Bullish | 3 | Three consecutive bullish with small upper wicks |
| **Three Black Crows** | Bearish | 3 | Three consecutive bearish with small lower wicks |

**For detailed pattern descriptions with visual diagrams, see [Candlestick Patterns](./smc-candlestick-patterns.md).**

### Pattern Priority

Patterns are checked in this order (first match wins):

1. Engulfing Pattern
2. Morning Star (bullish) / Evening Star (bearish)
3. Tweezer Bottom (bullish) / Tweezer Top (bearish)
4. Three White Soldiers (bullish) / Three Black Crows (bearish)

### Stop Loss Calculation

All patterns calculate SL from the **extreme of the last 5 candles**:
- **Long**: SL = lowest low among last 5 candles
- **Short**: SL = highest high among last 5 candles

---

## FVG Detection Pipeline

The FVG detection system uses a modular pipeline architecture with dedicated interfaces for each responsibility:

### Pipeline Components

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
│  2. Entry Calculator                                             │
│     └── DefaultEntryCalculator: 60% into FVG (configurable)     │
│                    ↓                                             │
│  3. Entry Validator                                              │
│     └── OptimalZoneEntryValidator: Premium/discount validation  │
│                    ↓                                             │
│  4. Stop Loss Calculator                                         │
│     └── SwingBasedStopLossCalculator: SL behind protected swing │
│                    ↓                                             │
│  5. Output: ALL valid FVGs with entry/SL (multi-zone strategy)  │
│                                                                  │
└─────────────────────────────────────────────────────────────────┘
```

### Interface Definitions

```go
// FVGFilter filters FVG zones based on specific criteria
type FVGFilter interface {
    Filter(zones []models.FVGZone) []models.FVGZone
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

### Timing Window Filter

FVGs are only valid within the momentum window between the extreme swing point and the last closed candle:

```
extremeSwingIdx <= fvgCandleIdx <= lastClosedCandleIdx (len(candles) - 2)
```

**Note**: The last candle (`len(candles) - 1`) is ignored as it's the developing candle.

### Entry Price Validation

The entry price must be within the optimal zone based on direction:

| Direction | Requirement | Rationale |
|-----------|-------------|-----------|
| **Long (Bullish)** | Entry price ≤ Zone High | Buy at discount |
| **Short (Bearish)** | Entry price ≥ Zone Low | Sell at premium |

If the calculated FVG entry price (60% into the gap) falls outside the optimal zone, the FVG is rejected.

---

## Zone Entry Validation (Premium/Discount)

Before executing any trade, the system validates that the entry price is within the **correct zone** based on market direction. This ensures we buy at discount (for longs) and sell at premium (for shorts).

### Validation Rules

| Direction | Requirement | Rationale |
|-----------|-------------|-----------|
| **Long (Bullish)** | Entry price ≤ Zone High | Buy at discount - within or below the zone |
| **Short (Bearish)** | Entry price ≥ Zone Low | Sell at premium - within or above the zone |

### Visual Representation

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

### Implementation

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

### Why This Matters

- **Institutional Logic**: Smart money accumulates at discount (for longs) and distributes at premium (for shorts)
- **Risk Management**: Entering within the zone provides better stop loss placement
- **Higher Probability**: Trades aligned with institutional order flow have higher success rates

---

## Related Documentation

- [SMC Overview](./smc-overview.md)
- [CHOCH Algorithm](./smc-choch-algorithm.md)
- [FVG Algorithm](./smc-fvg-algorithm.md)
- [Order Block Algorithm](./smc-orderblock-algorithm.md)
- [Candlestick Patterns](./smc-candlestick-patterns.md)
- [Entry, SL, TP](./smc-entry-sl-tp.md)
