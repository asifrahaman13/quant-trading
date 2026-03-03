# Swing Point Detection

Swing points are fundamental building blocks for SMC (Smart Money Concepts) analysis. They identify local highs and lows in price action that represent potential support/resistance levels.

## Overview

A **swing high** is a candle whose high is greater than all neighboring candles within a lookback window. A **swing low** is a candle whose low is less than all neighboring candles within the same window.

## Algorithm

```text
For each candle at index i (where lookback ≤ i < n - lookback):
  
  Swing High Check:
    - Compare candle[i].High with all candles in range [i-lookback, i+lookback]
    - If candle[i].High > all neighbors' highs → Swing High
  
  Swing Low Check:
    - Compare candle[i].Low with all candles in range [i-lookback, i+lookback]
    - If candle[i].Low < all neighbors' lows → Swing Low
```

## Configuration

```yaml
swing:
  lookback: 5                            # Candles to check on each side
  filter_manipulation: true              # Filter out manipulation candles
  manipulation_wick_threshold: 0.65      # 65% wick ratio threshold
  manipulation_atr_multiplier: 3.0       # 3x ATR for abnormal range
  
  # ATR-based swing validation
  atr_swing_validation: true             # Enable ATR validation
  atr_swing_multiplier: 1.5              # Require 1.5x ATR movement on each side
  atr_swing_period: 14                   # ATR calculation period
```

## Manipulation Filtering

Large wick candles with abnormal range are often manipulation (stop hunts). When filtering is enabled:

1. Calculate wick ratio: `(High - Low - Body) / (High - Low)`
2. If wick ratio > threshold AND range > ATR × multiplier:
   - Use candle body instead of full range for swing detection

## ATR-Based Swing Validation

When enabled, swing points must have significant price movement on both sides to be considered valid. This filters out "fake" swing points that don't represent meaningful market structure.

### Algorithm

```text
For a Swing High to be valid:
  1. Calculate ATR at the swing candle
  2. Find the lowest low on the left side (within lookback)
  3. Find the lowest low on the right side (within lookback)
  4. Both movements (swing high - lowest low) must be ≥ ATR × atr_swing_multiplier

For a Swing Low to be valid:
  1. Calculate ATR at the swing candle
  2. Find the highest high on the left side (within lookback)
  3. Find the highest high on the right side (within lookback)
  4. Both movements (highest high - swing low) must be ≥ ATR × atr_swing_multiplier
```

### Visual Example

```text
                    Swing High
                        ●
                       /|\
                      / | \
                     /  |  \
                    /   |   \
                   /    |    \
                  ●     |     ●
              Lowest    |   Lowest
               Left     |    Right
                        |
    ←── Left Move ──→   ←── Right Move ──→
    
    Both moves must be ≥ ATR × multiplier
```

### Benefits

1. **Noise Reduction**: Filters out minor price fluctuations
2. **Significant Structure**: Only keeps swing points with meaningful price movement
3. **Better CHOCH Detection**: More reliable structure break signals
4. **Configurable Sensitivity**: Adjust multiplier based on market conditions

## Functions

| Function | Description |
|----------|-------------|
| `FindSwingPoints` | Full swing detection with ATR filtering |
| `FindSwingPointsSimple` | Basic detection without filtering |
| `FindHighestSwingHigh` | Find highest swing in range |
| `FindLowestSwingLow` | Find lowest swing in range |
| `FindLatestSwingHighBeforeOrAt` | Most recent swing high before index |
| `FindLatestSwingLowBeforeOrAt` | Most recent swing low before index |
| `IsSwingHigh` / `IsSwingLow` | Check if specific index is swing |

## Market Structure Filtering

Swings can be filtered based on market direction:

**Bullish Market:**
- Higher Highs: Each swing high must be higher than all previous
- Higher Lows: Swing lows must not be broken by subsequent candles

**Bearish Market:**
- Lower Highs: Swing highs must not be broken by subsequent candles
- Lower Lows: Each swing low must be lower than all previous

## Usage Example

```go
candles := fetchCandles("BTCUSDT", "15m", 100)

cfg := models.SwingConfig{
    Lookback:              5,
    FilterManipulation:    true,
    ATRSwingValidation:    true,
    ATRSwingMultiplier:    1.5,
    ATRSwingPeriod:        14,
}

swingHighs, swingLows := core.FindSwingPoints(candles, cfg)

for _, sh := range swingHighs {
    fmt.Printf("Swing High at index %d: %.2f\n", sh.Index, sh.Price)
}
```

## Visual Representation

```text
Price
  │     ╱╲ Swing High
  │    ╱  ╲
  │   ╱    ╲    ╱╲
  │  ╱      ╲  ╱  ╲
  │ ╱        ╲╱    ╲
  │╱          Swing Low
  └─────────────────────── Time
```
