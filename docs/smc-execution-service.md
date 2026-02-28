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

### Zone Touch Logic

The system checks if **any** of the last X candles (configurable) touched or penetrated the entry zone, not just the current price:

```go
// For each candle in the lookback period:
// - Long: candle.Low <= zoneHigh (touched from above or penetrated)
// - Short: candle.High >= zoneLow (touched from below or penetrated)
```

### Confirmation Pattern Types

#### 1. Zone Rejection (Highest Priority)

A candle touches the zone and the next candle closes in the trade direction.

```
Short Setup:
  Candle N:   Touches zone (high >= zoneLow)
  Candle N+1: Closes BELOW the zone (close < zoneLow)
  → Zone Rejection confirmed

Long Setup:
  Candle N:   Touches zone (low <= zoneHigh)
  Candle N+1: Closes ABOVE the zone (close > zoneHigh)
  → Zone Rejection confirmed
```

#### 2. Engulfing Pattern

A candle that completely engulfs the previous candle's body, indicating strong reversal momentum.

```
Bearish Engulfing (Short):
  - Current candle is bearish (close < open)
  - Previous candle is bullish (close > open)
  - Current body engulfs previous body (with 0.1% tolerance)
  - Current body size >= previous body × min_body_ratio

Bullish Engulfing (Long):
  - Current candle is bullish (close > open)
  - Previous candle is bearish (close < open)
  - Current body engulfs previous body (with 0.1% tolerance)
  - Current body size >= previous body × min_body_ratio
```

**Note**: The engulfing detection scans ALL available candles, not just the last two.

#### 3. Rejection Wick

A candle at the **extreme swing point** with a significant wick that **taps into the zone** but **closes outside** (rejection). This shows price tested the zone at the swing extreme but was rejected.

```
Short Setup:
  - Candle must be at the SWING HIGH (highest high among all candles)
  - Upper wick must cross INTO the zone (high >= zoneLow)
  - Close must stay BELOW the zone (close < zoneLow) - rejection
  - Upper wick >= body × rejection_wick_ratio (default: 2.0)
  - Upper wick >= ATR × rejection_wick_min_atr_pct (default: 0.3)

Long Setup:
  - Candle must be at the SWING LOW (lowest low among all candles)
  - Lower wick must cross INTO the zone (low <= zoneHigh)
  - Close must stay ABOVE the zone (close > zoneHigh) - rejection
  - Lower wick >= body × rejection_wick_ratio (default: 2.0)
  - Lower wick >= ATR × rejection_wick_min_atr_pct (default: 0.3)
```

**Key Point**: The candle must be at the extreme swing point (highest high for short, lowest low for long). The wick tapping into the zone shows price tested that level at the extreme, while the close staying outside confirms rejection - a strong reversal signal.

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
- [Entry, SL, TP](./smc-entry-sl-tp.md)
