# Execution Service (5M Timeframe)

**Purpose**: Execute precise SMC entries within 4H liquidity zones using 5M structure analysis.

---

## Pattern Detection Hierarchy

### 1. CHOCH (Change of Character) - REQUIRED

- **Purpose**: Confirms structure change and provides swing point reference  
- **Mode**: Can be used as direct entry (`choch_as_direct_entry: true`) or confirmation only
- **Flow**: CHOCH confirms → Look for FVG/Order Block → Precise entry (or direct entry if enabled)
- **Entry Level**: Configurable via `choch_entry_level_pct` (default: 0.50)

### 2. Fair Value Gap (FVG) - PRIMARY ENTRY

- **Formation**: 3-candle gap structure with institutional timing
- **Entry**: 60% mitigation of gap range (configurable via `fvg_entry_level_pct`)
- **Priority**: First valid FVG after extreme swing point within timing window
- **Zone Overlap**: Configurable via `fvg_require_liquidation_zone_touch` (default: false)

### 3. Order Block - SECONDARY ENTRY (Currently Disabled)

- **Formation**: Opposite candle before impulsive move with displacement validation
- **Entry**: 50% mitigation of Order Block body (configurable via `order_block_entry_level_pct`)
- **Impulsive Move**: Requires `order_block_min_impulsive` candles (default: 2), allows up to `order_block_max_opposite_in_move` opposite candles within the sequence (default: 1)
- **Displacement**: Movement from OB body to extreme point must be >= OB body × `order_block_displacement_mult`
- **Status**: Disabled by default (`order_block_enabled: false`)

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

### Interface Definitions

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
- [Entry, SL, TP](./smc-entry-sl-tp.md)
