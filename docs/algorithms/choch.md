# CHOCH Algorithm (Execution Service)

**Note**: This CHOCH algorithm is used by Service C (Execution) on the 5M timeframe. The Direction Service (Service A) uses a separate HTF CHOCH detection algorithm documented in [Direction Service](./smc-direction-service.md).

---

## Extreme Swing Point Detection Algorithm

The execution service uses a specific algorithm to find the **extreme swing point** (highest high or lowest low) within the analysis window. This is the foundation of CHOCH detection.

### Algorithm: `findLowestSwingPoint` (for Bullish CHOCH)

```go
func findLowestSwingPoint(candles, startIdx, endIdx, lookback):
    lowestSwing = null
    
    // Iterate through candles, leaving room for lookback on both sides
    for i = startIdx + lookback to endIdx - lookback:
        current = candles[i]
        isSwingLow = true
        
        // Check if current candle LOW is lower than ALL surrounding candles
        for j = i - lookback to i + lookback:
            if j == i: continue
            if current.Low > candles[j].Low:
                isSwingLow = false
                break
        
        // If it's a valid swing low, check if it's the lowest we've found
        if isSwingLow:
            if lowestSwing == null OR current.Low < lowestSwing.Price:
                lowestSwing = {Index: i, Price: current.Low}
    
    return lowestSwing
```

### Algorithm: `findHighestSwingPoint` (for Bearish CHOCH)

```go
func findHighestSwingPoint(candles, startIdx, endIdx, lookback):
    highestSwing = null
    
    // Iterate through candles, leaving room for lookback on both sides
    for i = startIdx + lookback to endIdx - lookback:
        current = candles[i]
        isSwingHigh = true
        
        // Check if current candle HIGH is higher than ALL surrounding candles
        for j = i - lookback to i + lookback:
            if j == i: continue
            if current.High < candles[j].High:
                isSwingHigh = false
                break
        
        // If it's a valid swing high, check if it's the highest we've found
        if isSwingHigh:
            if highestSwing == null OR current.High > highestSwing.Price:
                highestSwing = {Index: i, Price: current.High}
    
    return highestSwing
```

### Key Points

1. **Lookback Validation**: A candle is only a swing point if its high/low is greater/less than ALL candles within the lookback period on BOTH sides
2. **Extreme Selection**: Among all valid swing points, we select the one with the most extreme price (lowest low or highest high)
3. **Range**: The search is performed within `choch_analysis_candles` (e.g., 350 candles)
4. **Lookback Period**: Controlled by `choch_swing_lookback` (e.g., 15 candles)

### Visual Example

```text
Lookback = 3, Finding LOWEST swing point

Candle Lows: [100, 98, 95, 92, 94, 96, 90, 88, 91, 93, 85, 87, 89]
                        ↑                  ↑              ↑
                       92                 88             85
                    (swing)            (swing)        (swing)
                                                    ↑ LOWEST = 85

Result: Extreme swing point at index 10, price 85
```

---

## Core Algorithm Flow

### For BEARISH Market (HTF Direction)

```go
Step 1: Find HIGHEST swing point among choch_analysis_candles (e.g., 350 candles)
        - Use swing point validation with choch_swing_lookback (e.g., 15 candles)
        - This is the EXTREME swing point (highest point in recent history)

Step 2: Find FIRST swing LOW prior to that highest swing point
        - Look backwards from highest swing point index
        - Find the first validated swing low that occurred BEFORE the highest swing
        - This is the TARGET swing point to be broken

Step 3: Find FIRST break after the extreme swing point
        - Scan candles AFTER the highest swing point chronologically
        - Look for first candle that closes BELOW the target swing low price
        - Stop at first break - ignore any subsequent breaks

Step 4: Validate timing of the first break
        - Check if first break occurred within choch_max_age_candles from current candle
        - If within age limit → Continue to confirmation validation
        - If too old → Swing point invalid, reject signal

Step 5: CHOCH Break Confirmation (NEW in v3.3)
        - If choch_confirmation_enabled = true, validate subsequent candles
        - Check next choch_confirmation_lookback candles (e.g., 5 candles) after break
        - Count how many candles respect the broken level (don't close above broken level)
        - Require minimum choch_confirmation_required_count (e.g., 3/5) to respect level
        - If confirmation passes → CHOCH confirmed, else → reject signal

Step 6: Set correct SL reference  
        - SL placed behind HIGHEST swing point (extreme swing)
        - NOT behind the target swing being broken
```

### For BULLISH Market (HTF Direction)

```go  
Step 1: Find LOWEST swing point among choch_analysis_candles
        - This becomes the EXTREME swing point (lowest in recent history)

Step 2: Find FIRST swing HIGH prior to that lowest swing point
        - This becomes the TARGET swing point to be broken

Step 3: Find FIRST break after the extreme swing point  
        - Look for first candle that closes ABOVE the target swing high price

Step 4: Validate timing of the first break
        - Check if first break occurred within choch_max_age_candles from current candle
        - If within age limit → Continue to confirmation validation
        - If too old → Swing point invalid, reject signal

Step 5: CHOCH Break Confirmation (NEW in v3.3)
        - If choch_confirmation_enabled = true, validate subsequent candles
        - Check next choch_confirmation_lookback candles (e.g., 5 candles) after break
        - Count how many candles respect the broken level (don't close below broken level)  
        - Require minimum choch_confirmation_required_count (e.g., 3/5) to respect level
        - If confirmation passes → CHOCH confirmed, else → reject signal

Step 6: Set SL behind LOWEST swing point (extreme swing)
```

---

## First Break Only Principle

### The "First Break Only" Rule

```text
CRITICAL PRINCIPLE: Only the FIRST break of a swing point matters.
Once a swing is broken, it becomes invalid forever - no second chances.
```

### Implementation Logic

```go
// Scan candles after extreme swing point
for i := extremeSwingPoint.Index + 1; i < len(candles); i++ {
    candle := candles[i]
    
    if breakCondition(candle, targetSwingPoint) {
        // Found FIRST break - this is the ONLY one that matters
        firstBreakIdx = i
        break // STOP scanning - no more breaks matter
    }
}

// Age validation on FIRST break only
if firstBreakIdx != -1 {
    candlesAgo := currentCandleIdx - firstBreakIdx
    if candlesAgo <= cfg.CHOCHMaxAgeCandles {
        // VALID: First break is recent enough
        return CHOCH_CONFIRMED  
    } else {
        // INVALID: First break too old, swing point is dead
        return CHOCH_REJECTED
    }
}

// No subsequent breaks are ever checked for this swing point
```

### Real Example

```text
Symbol: 1000000MOGUSDT (from actual logs)

Extreme Swing (HIGHEST): 0.1717 @ Index 295 (21:45:00)
Target Swing (swing LOW): 0.1642 @ Index 255 (18:25:00)

First Break: Index 296 (21:50:00) - Price: 0.1636
Age: 202 candles ago (way too old, max_age=7)
Result: REJECTED ❌

Later breaks at indices 350, 400, 450, etc. → COMPLETELY IGNORED
(The swing point died when the first break aged out)
```

---

## CHOCH Confirmation Validation

### Lower High / Higher Low Confirmation (v3.4)

**Confirms that buyers/sellers are losing power after the CHOCH break by requiring a failed attempt to exceed the extreme swing point.**

### Confirmation Logic

After a CHOCH break is detected, the algorithm looks for a swing point that confirms the reversal:

```text
1. CHOCH Break Detected (Initial validation passes)
   ├── Age validation: candlesAgo <= choch_max_age_candles
   └── Break detection: price closes beyond target swing

2. Swing Confirmation Validation (if choch_confirmation_enabled)
   ├── For Bearish CHOCH:
   │   ├── Look for a SWING HIGH after the break
   │   ├── This swing high must be LOWER than the extreme swing high
   │   └── Confirms: Buyers failed to push higher (Lower High = bearish confirmation)
   │
   └── For Bullish CHOCH:
       ├── Look for a SWING LOW after the break
       ├── This swing low must be HIGHER than the extreme swing low
       └── Confirms: Sellers failed to push lower (Higher Low = bullish confirmation)

3. Final Decision
   ├── Swing confirmation found → CHOCH CONFIRMED
   └── No confirming swing OR swing exceeded extreme → CHOCH REJECTED
```

### Visual Example: Bearish CHOCH with Lower High Confirmation

```text
        [HIGHEST Swing High] ← Extreme point (e.g., 100.00)
              /\
             /  \
            /    \
    [Swing Low]   \          ← Target swing broken
         ↓         \
    - - - - - - - - \- - - - ← Broken level
                     \
                      ● ← Break candle (closes below swing low)
                     /
                    /
        [NEW Swing High] ← Must be LOWER than 100.00 (e.g., 98.50)
                          ✅ Lower High = Buyers losing power = CONFIRMED
```

### Practical Examples

#### Example 1: Bearish CHOCH with Lower High Confirmation
```text
Extreme Swing High: 1.2600
Target Swing Low: 1.2500
Break Candle: Close at 1.2495 (✅ breaks below target swing low)

After break, looking for a swing high that is LOWER than 1.2600:
- New Swing High forms at 1.2580 (lower than 1.2600)
- ✅ Lower High confirmed = Buyers losing power

Result: CHOCH CONFIRMED ✅
```

#### Example 2: Bearish CHOCH with Failed Confirmation
```text
Extreme Swing High: 1.2600
Target Swing Low: 1.2500
Break Candle: Close at 1.2495 (✅ breaks below target swing low)

After break, looking for a swing high that is LOWER than 1.2600:
- New Swing High forms at 1.2620 (HIGHER than 1.2600)
- ❌ Higher High = Buyers still strong

Result: CHOCH REJECTED ❌
```

#### Example 3: Bullish CHOCH with Higher Low Confirmation
```text
Extreme Swing Low: 1.2400
Target Swing High: 1.2500
Break Candle: Close at 1.2505 (✅ breaks above target swing high)

After break, looking for a swing low that is HIGHER than 1.2400:
- New Swing Low forms at 1.2420 (higher than 1.2400)
- ✅ Higher Low confirmed = Sellers losing power

Result: CHOCH CONFIRMED ✅
```

### Benefits

1. **Momentum Confirmation**: Confirms that the opposing side is losing power
2. **Structure Validation**: Validates the trend reversal with a lower high/higher low
3. **False Break Reduction**: Eliminates CHOCH signals where price immediately reverses
4. **SMC Compliance**: Aligns with institutional trading principles (trend confirmation)

---

## CHOCH Result Data Structure

```go
// CHOCHResult stores:
result.ProtectedSwing = extremeSwingPoint.Price  // SL behind EXTREME swing  
result.SwingIndex = extremeSwingPoint.Index      // Location of extreme swing
result.SwingType = "swing_high"/"swing_low"      // Based on extreme swing type
result.BreakCandleIdxs = []int{firstBreakIdx}    // Only first break stored
result.BreakPrice = firstBreakCandle.Close       // First break price
```

---

## Helper Functions

### Extreme Swing Finders

```go
func findLowestSwingPoint(candles CandleSlice, startIdx, endIdx int, lookback int) (SwingPoint, bool)
// Finds the overall LOWEST swing point within a range
// Uses swing validation with lookback period

func findHighestSwingPoint(candles CandleSlice, startIdx, endIdx int, lookback int) (SwingPoint, bool)  
// Finds the overall HIGHEST swing point within a range
// Uses swing validation with lookback period
```

### Prior Swing Finders

```go
func findFirstSwingHighPriorTo(candles CandleSlice, beforeIdx int, lookback int) (SwingPoint, bool)
// Finds FIRST swing high looking backwards from beforeIdx
// Not highest - just the first one encountered going backwards

func findFirstSwingLowPriorTo(candles CandleSlice, beforeIdx int, lookback int) (SwingPoint, bool)
// Finds FIRST swing low looking backwards from beforeIdx  
// Not lowest - just the first one encountered going backwards
```

---

## Related Documentation

- [SMC Overview](./smc-overview.md)
- [Execution Service](./smc-execution-service.md)
- [FVG Algorithm](./smc-fvg-algorithm.md)
- [Entry, SL, TP](./smc-entry-sl-tp.md)
