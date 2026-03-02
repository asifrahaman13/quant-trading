# Candlestick Patterns for LTF Confirmation

**This document describes all candlestick patterns used for Lower Timeframe (LTF) confirmation in the execution service.**

---

## Overview

Candlestick patterns are used to confirm entries after price touches or penetrates an entry zone (Order Block, FVG, or OTE zone). All pattern detection logic is centralized in `internal/core/candlestick_patterns.go`.

### Critical Rule: Skip Developing Candle

**All pattern detection starts from `len(candles) - 2` (the last CLOSED candle), NOT `len(candles) - 1` (the developing candle).**

The developing candle is still forming and its final shape is unknown. Using it for pattern detection would lead to false signals.

```text
Index:     0    1    2    ...   len-3   len-2   len-1
           │    │    │           │       │       │
           ▼    ▼    ▼           ▼       ▼       ▼
        ┌────┬────┬────┬─────┬────────┬────────┬────────┐
        │ C0 │ C1 │ C2 │ ... │ C(n-3) │ C(n-2) │ C(n-1) │
        └────┴────┴────┴─────┴────────┴────────┴────────┘
                                         ↑         ↑
                                    Last Closed  Developing
                                    (use this)   (SKIP!)
```

### Pattern Detection Flow

```text
┌─────────────────────────────────────────────────────────────────┐
│                  LTF Confirmation Flow                          │
├─────────────────────────────────────────────────────────────────┤
│                                                                 │
│  1. Price touches entry zone (OB/FVG/OTE)                      │
│                    ↓                                            │
│  2. Fetch LTF candles (1m timeframe)                           │
│                    ↓                                            │
│  3. Check patterns in priority order:                          │
│     ├── Engulfing Pattern                                      │
│     ├── Morning Star (bullish) / Evening Star (bearish)        │
│     ├── Tweezer Bottom (bullish) / Tweezer Top (bearish)       │
│     └── Three White Soldiers (bullish) / Three Black Crows     │
│                    ↓                                            │
│  4. If pattern found → Calculate SL from last 5 candles        │
│                    ↓                                            │
│  5. Execute trade with confirmation                            │
│                                                                 │
└─────────────────────────────────────────────────────────────────┘
```

---

## Pattern 1: Engulfing Pattern

A two-candle reversal pattern where the second candle completely engulfs the body of the first.

### Bullish Engulfing (Long Entry)

```text
Requirements:
- Previous candle: Bearish (close < open)
- Current candle: Bullish (close > open)
- Current body engulfs previous body
- Body ratio >= engulfing_min_body_ratio (default: 1.3)
- Upper wick (rejection) <= engulfing_max_wick_ratio of candle range (default: 30%)
- First candle must touch the zone
```

```text
         ┌─────┐
         │     │  ← Upper wick must be small (< 30% of range)
    ┌────┤█████│  ← Current (GREEN) engulfs previous
    │████│█████│
    │████│█████│
    └────┴─────┘
      ↑      ↑
   Previous  Current
    (RED)   (GREEN)
═══════════════════  ← Zone
```

### Bearish Engulfing (Short Entry)

```text
Requirements:
- Previous candle: Bullish (close > open)
- Current candle: Bearish (close < open)
- Current body engulfs previous body
- Body ratio >= engulfing_min_body_ratio (default: 1.3)
- Lower wick (rejection) <= engulfing_max_wick_ratio of candle range (default: 30%)
- First candle must touch the zone
```

```text
═══════════════════  ← Zone
    ┌────┬─────┐
    │████│█████│
    │████│█████│
    └────┤█████│  ← Current (RED) engulfs previous
         │     │  ← Lower wick must be small (< 30% of range)
         └─────┘
      ↑      ↑
   Previous  Current
   (GREEN)   (RED)
```

---

## Pattern 2: Morning Star (Bullish Reversal)

A three-candle bullish reversal pattern indicating a potential bottom.

### Requirements

```text
- First candle: Large bearish body (body/range >= three_consecutive_min_body)
- Star candle: Small body (body/range <= star_body_ratio, default: 0.3)
- Third candle: Large bullish body (body/range >= three_consecutive_min_body)
- Third candle closes above midpoint of first candle
- Star midpoint is below first candle's close
- First candle must touch the zone
```

### Visual

```text
    ┌─────┐
    │█████│  ← 1st: Large bearish
    │█████│
    │█████│
    └──┬──┘
       │
       ├──┐  ← 2nd: Small body (star/doji)
       └──┘
       │
    ┌──┴──┐
    │█████│
    │█████│  ← 3rd: Large bullish (closes above 1st midpoint)
    │█████│
    └─────┘
═══════════════  ← Zone (1st candle touches)
```

---

## Pattern 3: Evening Star (Bearish Reversal)

A three-candle bearish reversal pattern indicating a potential top.

### Requirements

```text
- First candle: Large bullish body (body/range >= three_consecutive_min_body)
- Star candle: Small body (body/range <= star_body_ratio, default: 0.3)
- Third candle: Large bearish body (body/range >= three_consecutive_min_body)
- Third candle closes below midpoint of first candle
- Star midpoint is above first candle's close
- First candle must touch the zone
```

### Visual

```text
═══════════════  ← Zone (1st candle touches)
    ┌─────┐
    │█████│
    │█████│  ← 1st: Large bullish
    │█████│
    └──┬──┘
       │
       ├──┐  ← 2nd: Small body (star/doji)
       └──┘
       │
    ┌──┴──┐
    │█████│
    │█████│  ← 3rd: Large bearish (closes below 1st midpoint)
    │█████│
    └─────┘
```

---

## Pattern 4: Tweezer Bottom (Bullish Reversal)

A two-candle pattern with matching lows, indicating support.

### Requirements

```text
- First candle: Bearish (close < open)
- Second candle: Bullish (close > open)
- Lows match within tolerance (tweezer_tolerance_pct, default: 0.02%)
- Both candles must touch/reject from the zone
```

**Note**: The tolerance should be very tight (0.02%) for a valid Tweezer. Highs/lows must be nearly identical - this represents price hitting the exact same resistance/support level twice.

### Visual

```text
    ┌─────┐  ┌─────┐
    │█████│  │     │
    │█████│  │█████│
    │█████│  │█████│
    └──┬──┘  └──┬──┘
       │        │
       └────────┘  ← Matching lows (within tolerance)
═══════════════════  ← Zone
```

---

## Pattern 5: Tweezer Top (Bearish Reversal)

A two-candle pattern with matching highs, indicating resistance.

### Requirements

```text
- First candle: Bullish (close > open)
- Second candle: Bearish (close < open)
- Highs match within tolerance (tweezer_tolerance_pct, default: 0.02%)
- Both candles must touch/reject from the zone
```

**Note**: The tolerance should be very tight (0.02%) for a valid Tweezer. Highs/lows must be nearly identical - this represents price hitting the exact same resistance/support level twice.

### Visual

```text
═══════════════════  ← Zone
       ┌────────┐  ← Matching highs (within tolerance)
       │        │
    ┌──┴──┐  ┌──┴──┐
    │█████│  │█████│
    │█████│  │█████│
    │     │  │█████│
    └─────┘  └─────┘
```

---

## Pattern 6: Three White Soldiers (Bullish Continuation)

A three-candle bullish pattern showing strong buying momentum.

### Requirements

```text
- All three candles: Bullish (close > open)
- Each closes higher than the previous
- Each opens within the body of the previous candle
- Body size: body/range >= three_consecutive_min_body (default: 0.5)
- Upper wick: wick/range <= three_consecutive_max_wick (default: 0.2)
- First candle must originate from the zone
```

### Visual

```text
                 ┌───┐
                 │███│  ← 3rd (highest close, small upper wick)
              ┌──┴───┘
              │███│     ← 2nd (opens in 1st body, small upper wick)
           ┌──┴───┘
           │███│        ← 1st (originates from zone, small upper wick)
           └───┘
═══════════════════════  ← Zone
```

### Why Small Upper Wicks Matter

```text
✅ Valid Soldier (strong momentum):     ❌ Invalid Soldier (rejection):
       │                                        │
    ┌──┴──┐  ← small wick (≤20%)               │
    │█████│                                 ┌──┴──┐  ← large wick (>20%)
    │█████│                                 │█████│
    └─────┘                                 └─────┘
    
Small upper wick = buyers in control     Large upper wick = selling pressure
```

---

## Pattern 7: Three Black Crows (Bearish Continuation)

A three-candle bearish pattern showing strong selling momentum.

### Requirements

```text
- All three candles: Bearish (close < open)
- Each closes lower than the previous
- Each opens within the body of the previous candle
- Body size: body/range >= three_consecutive_min_body (default: 0.5)
- Lower wick: wick/range <= three_consecutive_max_wick (default: 0.2)
- First candle must originate from the zone
```

### Visual

```text
═══════════════════════  ← Zone
           ┌───┐
           │███│        ← 1st (originates from zone, small lower wick)
           └──┬┘
              │███│     ← 2nd (opens in 1st body, small lower wick)
              └──┬┘
                 │███│  ← 3rd (lowest close, small lower wick)
                 └───┘
```

### Why Small Lower Wicks Matter

```text
✅ Valid Crow (strong momentum):        ❌ Invalid Crow (rejection):
    ┌─────┐                                 ┌─────┐
    │█████│                                 │█████│
    │█████│                                 └──┬──┘  ← large wick (>20%)
    └──┬──┘  ← small wick (≤20%)               │
       │                                        │
    
Small lower wick = sellers in control    Large lower wick = buying pressure
```

---

## Stop Loss Calculation

For all patterns, the stop loss is calculated from the **extreme of the last 5 candles**:

```go
// For Long: SL = lowest low among last 5 candles
// For Short: SL = highest high among last 5 candles
```

### Visual

```text
Long Entry SL Calculation:
    
    Candle 1   Candle 2   Candle 3   Candle 4   Candle 5 (Pattern)
       │          │          │          │          │
       │          │          │          │          │
       │          │          │          │          │
       └──────────┴──────────┴──────────┴──────────┘
                             ↓
                    SL = Lowest Low
```

---

## Configuration

All pattern parameters are configurable in `service_execution.yaml`:

```yaml
strategy:
  watcher:
    # Engulfing Pattern
    engulfing_enabled: true
    engulfing_min_body_ratio: 1.3  # Current body >= 1.3x previous body
    engulfing_max_wick_ratio: 0.3  # Max rejection wick as % of candle range (30%)

    # Star Patterns (Morning Star, Evening Star)
    morning_star_enabled: true
    evening_star_enabled: true
    star_body_ratio: 0.3  # Star body <= 30% of candle range

    # Tweezer Patterns
    tweezer_top_enabled: true
    tweezer_bottom_enabled: true
    tweezer_tolerance_pct: 0.1  # 0.1% tolerance for matching highs/lows

    # Three White Soldiers / Three Black Crows
    three_white_soldiers_enabled: false  # Disabled by default
    three_black_crows_enabled: false     # Disabled by default
    three_consecutive_min_body: 0.5      # Body >= 50% of candle range
    three_consecutive_max_wick: 0.2      # Rejection wick <= 20% of range

    # Zone Touch
    zone_touch_buffer_pct: 0.1  # 0.1% buffer for zone touch detection
```

---

## Code Organization

```text
internal/
├── core/
│   └── candlestick_patterns.go    ← Pattern detection logic
│       ├── CandlestickConfig      ← Configuration struct
│       ├── CandlestickDetector    ← Main detector struct
│       ├── CheckEngulfingPair()   ← Engulfing detection
│       ├── IsMorningStar()        ← Morning Star detection
│       ├── IsEveningStar()        ← Evening Star detection
│       ├── IsTweezerBottom()      ← Tweezer Bottom detection
│       ├── IsTweezerTop()         ← Tweezer Top detection
│       ├── IsThreeWhiteSoldiers() ← Three White Soldiers detection
│       ├── IsThreeBlackCrows()    ← Three Black Crows detection
│       └── CalculateSLFromCandles() ← SL calculation helper
│
├── interfaces/
│   └── services.go
│       └── CandlestickPatternDetector  ← Interface definition
│
└── services/execution/
    └── service.go                 ← Uses CandlestickDetector
```

---

## Related Documentation

- [SMC Overview](./smc-overview.md)
- [Execution Service](./smc-execution-service.md)
- [Order Block Algorithm](./smc-orderblock-algorithm.md)
- [FVG Algorithm](./smc-fvg-algorithm.md)
- [Entry, SL, TP](./smc-entry-sl-tp.md)
