# Break of Structure (BOS)

Break of Structure occurs when price breaks through a significant swing point, indicating continuation of the current trend.

## Overview

- **Bullish BOS**: Price closes ABOVE a swing high with a bullish candle
- **Bearish BOS**: Price closes BELOW a swing low with a bearish candle

The candle BEFORE the break becomes a Point of Interest (POI) zone.

## Algorithm

### Bullish BOS Detection

```text
For each swing high:
  1. Find the first candle AFTER the swing that:
     - Closes ABOVE the swing high price
     - Is a bullish candle (close > open)
  2. Mark the candle BEFORE the break as POI (support zone)
```

### Bearish BOS Detection

```text
For each swing low:
  1. Find the first candle AFTER the swing that:
     - Closes BELOW the swing low price
     - Is a bearish candle (close < open)
  2. Mark the candle BEFORE the break as POI (resistance zone)
```

## Implementation

```go
func FindBullishBOSZones(candles CandleSlice, swingHighs []SwingPoint) []BOSZone {
    var bosZones []BOSZone
    
    for _, sh := range swingHighs {
        for i := sh.Index + 1; i < len(candles); i++ {
            candle := candles[i]
            
            // Check: closes above swing high AND is bullish
            if candle.Close > sh.Price && candle.Close > candle.Open {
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
