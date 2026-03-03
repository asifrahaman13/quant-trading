# ATR (Average True Range)

ATR measures market volatility by calculating the average range of price movement over a period. It's used throughout the system for dynamic thresholds and manipulation detection.

## Formula

**True Range (TR)** for each candle:
```text
TR = max(
    High - Low,
    |High - Previous Close|,
    |Low - Previous Close|
)
```

**ATR** is the Simple Moving Average of TR over N periods:
```text
ATR = SMA(TR, period)
```

## Implementation

```go
func CalculateATR(candles CandleSlice, period int) []float64 {
    tr := make([]float64, len(candles))
    
    for i := range candles {
        if i == 0 {
            tr[i] = candles[i].High - candles[i].Low
        } else {
            prevClose := candles[i-1].Close
            tr[i] = max(
                candles[i].High - candles[i].Low,
                abs(candles[i].High - prevClose),
                abs(candles[i].Low - prevClose),
            )
        }
    }
    
    // Calculate SMA of TR
    return SMA(tr, period)
}
```

## Usage in the System

### 1. FVG Gap Validation
FVG gaps must be significant relative to ATR:
```go
minGapThreshold := atr * cfg.MinGapATRPct  // e.g., 30% of ATR
if gapSize >= minGapThreshold {
    // Valid FVG
}
```

### 2. Manipulation Detection
Candles with abnormal range are filtered:
```go
if candleRange >= atr * manipulationMultiplier {
    // Potential manipulation candle
}
```

### 3. Dynamic Stop Loss
ATR-based stop loss adapts to volatility:
```go
stopLoss := entryPrice - (atr * slMultiplier)
```

## Configuration

```yaml
atr:
  period: 14              # Standard ATR period
  fvg_min_gap_pct: 0.30   # FVG must be 30% of ATR
  manipulation_mult: 3.0   # 3x ATR = manipulation
```

## Helper Functions

| Function | Description |
|----------|-------------|
| `CalculateATR` | Returns ATR array for all candles |
| `CalculateATRSingle` | Returns latest ATR value only |
| `GetEffectiveHighLow` | Adjusts high/low for manipulation candles |

## Example

```go
candles := fetchCandles("BTCUSDT", "15m", 100)
atr := core.CalculateATR(candles, 14)

latestATR := atr[len(atr)-1]
fmt.Printf("Current ATR: %.2f\n", latestATR)

// Use for FVG validation
minFVGSize := latestATR * 0.30
```

## Visual Interpretation

```text
High ATR = High Volatility = Wider stops, larger FVG threshold
Low ATR  = Low Volatility  = Tighter stops, smaller FVG threshold

Price
  │    ╱╲
  │   ╱  ╲     High ATR period
  │  ╱    ╲   (large candles)
  │ ╱      ╲
  │─────────────────────────
  │ ─ ─ ─ ─   Low ATR period
  │          (small candles)
  └─────────────────────────── Time
```
