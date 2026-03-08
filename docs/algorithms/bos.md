# Break of Structure (BOS)

Break of Structure occurs when price breaks through a significant swing point, indicating continuation of the current trend.

## Overview

- **Bullish BOS**: Price **CLOSES** ABOVE a swing high
- **Bearish BOS**: Price **CLOSES** BELOW a swing low

**Critical: BOS requires a candle CLOSE beyond the swing point, not just a wick touch.**

The candle BEFORE the break becomes a Point of Interest (POI) zone.

## Candle Close Requirement

BOS validation is strict - only candle **closes** count, not wicks:

```text
❌ INVALID BOS: Wick breaks swing but candle closes inside
   ┌─────┐
   │     │ Wick (above swing high - doesn't count!)
   ├─────┤
   │█████│ Close (below swing high)
   │█████│
   └─────┘
   ─────── Swing High

✅ VALID BOS: Candle body closes beyond swing
   ┌─────┐
   │█████│ Close (above swing high - BOS confirmed!)
   │█████│
   ├─────┤
   │     │
   └─────┘
   ─────── Swing High
```

## Algorithm

### Bullish BOS Detection

```text
For each swing high:
  1. Find the first candle AFTER the swing that:
     - CLOSES ABOVE the swing high price
  2. Mark the candle BEFORE the break as POI (support zone)
```

### Bearish BOS Detection

```text
For each swing low:
  1. Find the first candle AFTER the swing that:
     - CLOSES BELOW the swing low price
  2. Mark the candle BEFORE the break as POI (resistance zone)
```

## BOS for Order Block Validation

Order Blocks **require** a valid BOS to be considered valid. An Order Block without a subsequent BOS is discarded.

| OB Direction | BOS Requirement |
|--------------|-----------------|
| **Bearish OB** | Impulsive move must have at least one candle that **CLOSES** below previous swing low |
| **Bullish OB** | Impulsive move must have at least one candle that **CLOSES** above previous swing high |

This ensures Order Blocks represent genuine institutional activity that caused a structural break in the market.

## Implementation

```go
func FindBullishBOSZones(candles CandleSlice, swingHighs []SwingPoint) []BOSZone {
    var bosZones []BOSZone
    
    for _, sh := range swingHighs {
        for i := sh.Index + 1; i < len(candles); i++ {
            candle := candles[i]
            
            // Check: candle CLOSES above swing high (wick doesn't count)
            if candle.Close > sh.Price {
                poiCandle := candles[i-1]
                bosZones = append(bosZones, BOSZone{
                    BOSCandleIdx: i,
                    SwingIdx:     sh.Index,
                    SwingPrice:   sh.Price,
                    BOSPrice:     candle.Close,
                    POICandle:    poiCandle,
                    ZoneType:     ZoneTypeSupport,
                })
                break // Only first BOS for each swing
            }
        }
    }
    return bosZones
}
```

## BOS Zone Structure

```go
type BOSZone struct {
    BOSCandleIdx int           // Index of the break candle
    SwingIdx     int           // Index of the broken swing
    SwingPrice   float64       // Price level that was broken
    BOSPrice     float64       // Close price of break candle
    POICandle    *Candle       // The candle before break (POI)
    ZoneType     string        // "support" or "resistance"
}
```

## Trading Application

1. **Identify BOS** → Confirms trend continuation
2. **Mark POI Zone** → Potential entry on retest
3. **Wait for Retest** → Price returns to POI zone
4. **Enter Trade** → In direction of the break

## Visual Example

**Bullish BOS:**
```text
Price
  │           ╱ BOS Candle (closes above swing high)
  │          ╱
  │    ╱╲   ╱
  │   ╱  ╲ ╱ ← POI Zone (candle before break)
  │  ╱    ╳
  │ ╱    ╱ ╲
  │╱    ╱   Swing High
  └─────────────────────── Time
```

**Bearish BOS:**
```text
Price
  │╲    ╲   Swing Low
  │ ╲    ╲ ╱
  │  ╲    ╳
  │   ╲ ╱ ╲ ← POI Zone (candle before break)
  │    ╲   ╲
  │          ╲
  │           ╲ BOS Candle (closes below swing low)
  └─────────────────────── Time
```

## Difference from CHOCH

| Aspect | BOS | CHOCH |
|--------|-----|-------|
| Meaning | Trend continuation | Trend reversal |
| Break Direction | Same as trend | Opposite to trend |
| Signal | Continue trading direction | Change trading direction |
