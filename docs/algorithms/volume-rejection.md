# Volume Rejection Algorithm

**Note**: This algorithm is used by the **Watchlist Service** to detect high-probability reversal setups based on volume and price action within liquidation zones.

---

## Overview

Volume Rejection detects when price rejects from a liquidation zone with **abnormally high volume**, followed by a **strong confirmation candle** in the expected direction. This pattern indicates institutional activity and often precedes significant price moves.

**Priority**: Volume Rejection has the **highest priority** (priority: 0) among all patterns, meaning it triggers aggressive entry when detected.

---

## Algorithm Logic

### Bearish Volume Rejection (at Resistance Zone)

```text
Step 1: Find a REJECTION CANDLE that:
        - Has volume >= 2x average volume (configurable)
        - Has upper wick >= 30% of candle range (rejection at top)
        - Upper wick TOUCHES the resistance zone (high >= zone_low)
        - Is the HIGHEST candle in the lookback period (extreme point validation)

Step 2: Within next 5 candles, find a CONFIRMATION CANDLE that:
        - Is a RED candle (close < open)
        - Has volume >= 1.5x average volume
        - Has body >= 80% of candle range (strong momentum, little wick)

Step 3: Pattern must be within max_age_candles from current candle
```

### Bullish Volume Rejection (at Support Zone)

```text
Step 1: Find a REJECTION CANDLE that:
        - Has volume >= 2x average volume (configurable)
        - Has lower wick >= 30% of candle range (rejection at bottom)
        - Lower wick TOUCHES the support zone (low <= zone_high)
        - Is the LOWEST candle in the lookback period (extreme point validation)

Step 2: Within next 5 candles, find a CONFIRMATION CANDLE that:
        - Is a GREEN candle (close > open)
        - Has volume >= 1.5x average volume
        - Has body >= 80% of candle range (strong momentum, little wick)

Step 3: Pattern must be within max_age_candles from current candle
```

---

## Zone Touch Requirement

**IMPORTANT**: The rejection candle must touch the liquidation zone to be valid.

```text
For Bearish (Resistance Zone):
┌─────────────────────────────────────────────────────────────────┐
│  Zone High ─────────────────────────────────────────────────────│
│       │                                                         │
│       │  ← Resistance Zone                                      │
│       │                                                         │
│  Zone Low ──────────────────────────────────────────────────────│
└─────────────────────────────────────────────────────────────────┘
        ↑
        │ Rejection candle's HIGH must be >= Zone Low
        │ (wick touches or enters the zone)

For Bullish (Support Zone):
┌─────────────────────────────────────────────────────────────────┐
│  Zone High ─────────────────────────────────────────────────────│
│       │                                                         │
│       │  ← Support Zone                                         │
│       │                                                         │
│  Zone Low ──────────────────────────────────────────────────────│
└─────────────────────────────────────────────────────────────────┘
        ↓
        │ Rejection candle's LOW must be <= Zone High
        │ (wick touches or enters the zone)
```

---

## Extreme Point Validation

**IMPORTANT**: The rejection candle must be at an extreme point among ALL fetched candles.

```text
For Bearish:
- Rejection candle's HIGH must be the HIGHEST high among ALL candles
- This ensures we're catching the actual TOP of the move

For Bullish:
- Rejection candle's LOW must be the LOWEST low among ALL candles
- This ensures we're catching the actual BOTTOM of the move

The comparison uses ALL candles fetched for watchlist analysis (typically 500-2000 candles
depending on configuration), not just a small lookback window.
```

This validation filters out false signals where a high-volume wick occurs during a trend continuation rather than at a true reversal point.

---

## Visual Example (Bearish Volume Rejection)

```text
                    Resistance Zone
    ════════════════════════════════════════════
                         │
                    ┌────┴────┐  ← Rejection Candle
                    │    │    │     - Volume: 2.5x average
                    │    │    │     - Upper wick: 35% of range
                    │    ▼    │     - Wick touches zone
                    │  ┌───┐  │
                    │  │   │  │
                    │  │   │  │
                    └──┴───┴──┘
                         │
                    ┌────┴────┐  ← Confirmation Candle
                    │  ┌───┐  │     - RED candle
                    │  │███│  │     - Volume: 1.8x average
                    │  │███│  │     - Body: 85% of range
                    │  │███│  │     - Strong selling pressure
                    │  └───┘  │
                    └─────────┘
                         │
                         ▼
                    SHORT ENTRY
                    SL: Above rejection high
```

---

## Visual Example (Bullish Volume Rejection)

```text
                         │
                    ┌────┴────┐  ← Confirmation Candle
                    │  ┌───┐  │     - GREEN candle
                    │  │███│  │     - Volume: 1.6x average
                    │  │███│  │     - Body: 82% of range
                    │  │███│  │     - Strong buying pressure
                    │  └───┘  │
                    └─────────┘
                         │
                    ┌────┴────┐  ← Rejection Candle
                    │  ┌───┐  │     - Volume: 2.2x average
                    │  │   │  │     - Lower wick: 40% of range
                    │  │   │  │     - Wick touches zone
                    │  │   │  │
                    │  └───┘  │
                    │    │    │
                    │    ▼    │
                    └─────────┘
    ════════════════════════════════════════════
                    Support Zone
                         │
                         ▼
                    LONG ENTRY
                    SL: Below rejection low
```

---

## Why Volume Matters

### Rejection Candle (2x+ Volume)

- **Institutional activity**: Large volume indicates big players are active
- **Liquidity grab**: Price swept into the zone to fill large orders
- **Rejection signal**: The wick shows price was rejected from the zone

### Confirmation Candle (1.5x+ Volume, 80%+ Body)

- **Follow-through**: Confirms the rejection wasn't a fake-out
- **Momentum**: Large body shows strong directional commitment
- **Reduced wick**: Little wick means no hesitation, clean move

---

## Entry and Stop Loss

### Entry Price

Entry is at the **confirmation candle's close price** (market entry when pattern is detected).

### Stop Loss Placement

```text
Bearish (Short):
- SL = Rejection candle's HIGH
- Rationale: If price breaks above the rejection high, the pattern is invalidated

Bullish (Long):
- SL = Rejection candle's LOW
- Rationale: If price breaks below the rejection low, the pattern is invalidated
```

### Take Profit

Take profit uses the same liquidity targets as other patterns (from the Liquidation Service).

---

## Configuration Parameters

| Parameter | Description | Default |
|-----------|-------------|---------|
| `name` | Display name for the pattern | "Volume Rejection" |
| `priority` | Pattern priority (lower = higher priority) | 0 |
| `aggressive_entry` | Enter immediately without LTF confirmation | true |
| `max_age_candles` | Maximum age of pattern from current candle | 5 |
| `rejection_volume_mult` | Volume multiplier for rejection candle | 2.0 (2x average) |
| `rejection_min_wick_pct` | Minimum wick percentage for rejection | 0.30 (30%) |
| `confirmation_volume_mult` | Volume multiplier for confirmation candle | 1.5 (1.5x average) |
| `confirmation_min_body_pct` | Minimum body percentage for confirmation | 0.80 (80%) |
| `confirmation_lookback` | Max candles to look for confirmation | 5 |
| `volume_avg_period` | Number of candles to calculate average volume | 20 |

---

## Configuration Example

```yaml
patterns:
  volume_rejection:
    name: "Volume Rejection"
    priority: 0
    aggressive_entry: true
    max_age_candles: 5
    rejection_volume_mult: 2.0
    rejection_min_wick_pct: 0.30
    confirmation_volume_mult: 1.5
    confirmation_min_body_pct: 0.80
    confirmation_lookback: 5
    volume_avg_period: 20
```

---

## Result Data Structure

```go
type VolumeRejectionResult struct {
    Found     bool   // Whether a valid pattern was found
    Direction string // "bullish" or "bearish"

    // Rejection candle info
    RejectionCandleIdx  int
    RejectionCandleTime int64
    RejectionHigh       float64
    RejectionLow        float64
    RejectionOpen       float64
    RejectionClose      float64
    RejectionVolume     float64
    RejectionWickPct    float64

    // Confirmation candle info
    ConfirmationCandleIdx  int
    ConfirmationCandleTime int64
    ConfirmationHigh       float64
    ConfirmationLow        float64
    ConfirmationOpen       float64
    ConfirmationClose      float64
    ConfirmationVolume     float64
    ConfirmationBodyPct    float64

    // Volume stats
    AverageVolume float64

    // Trade levels
    EntryPrice float64 // Confirmation candle close
    StopLoss   float64 // Beyond rejection candle wick
}
```

---

## Cache Data Structure

When published to Redis, the volume rejection data is stored in the watchlist:

```go
type WatchlistVolumeRejection struct {
    Direction              string  `json:"direction"`
    RejectionCandleIdx     int     `json:"rejection_candle_idx"`
    RejectionCandleTime    int64   `json:"rejection_candle_time"`
    RejectionHigh          float64 `json:"rejection_high"`
    RejectionLow           float64 `json:"rejection_low"`
    RejectionVolume        float64 `json:"rejection_volume"`
    RejectionWickPct       float64 `json:"rejection_wick_pct"`
    ConfirmationCandleIdx  int     `json:"confirmation_candle_idx"`
    ConfirmationCandleTime int64   `json:"confirmation_candle_time"`
    ConfirmationHigh       float64 `json:"confirmation_high"`
    ConfirmationLow        float64 `json:"confirmation_low"`
    ConfirmationVolume     float64 `json:"confirmation_volume"`
    ConfirmationBodyPct    float64 `json:"confirmation_body_pct"`
    AverageVolume          float64 `json:"average_volume"`
    EntryPrice             float64 `json:"entry_price"`
    StopLoss               float64 `json:"stop_loss"`
    PatternName            string  `json:"pattern_name"`
    PatternPriority        int     `json:"pattern_priority"`
    AggressiveEntry        bool    `json:"aggressive_entry"`
    MaxAgeCandles          int     `json:"max_age_candles"`
    Timeframe              string  `json:"timeframe"`
}
```

---

## Execution Flow

1. **Watchlist Service** detects volume rejection within liquidation zones
2. Pattern data is cached in Redis with `volume_rejection` field
3. **Execution Service** checks for volume rejection first (highest priority)
4. If `aggressive_entry: true` and pattern is recent enough:
   - Enters immediately at market price
   - Sets SL beyond rejection candle's wick
   - Uses liquidity targets for TP

---

## Frontend Display

Volume Rejection patterns are displayed in the UI with:

- **Badge**: "Vol Reject" with red styling
- **Zone**: Rejection candle's low to high
- **Broken Level**: Stop loss level (rejection wick extreme)

---

## Comparison with Other Patterns

| Pattern | Priority | Entry Type | Zone Requirement | Confirmation |
|---------|----------|------------|------------------|--------------|
| **Volume Rejection** | 0 (highest) | Aggressive | Must touch zone | Volume + body % |
| Liquidity Sweep | 1 | Aggressive | Must sweep zone | Wick rejection |
| Structure Break | 2 | LTF CHOCH | Must touch zone | LTF structure break |
| FVG | 3 | Limit order | Within zone | Price returns to gap |
| Order Block | 4 | Limit order | Within zone | Price returns to OB |

---

## Related Documentation

- [CHOCH Algorithm](./choch.md)
- [Liquidation Zones](../services/liquidation.md)
- [Watchlist Service](../services/watchlist.md)
- [Execution Service](../services/execution.md)
- [Entry, SL, TP](../trading/entry-sl-tp.md)
