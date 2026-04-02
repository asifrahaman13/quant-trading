# Orderflow Scalping Algorithms

This document describes the orderflow-based scalping algorithms used for trade confirmation. These algorithms analyze Binance aggTrade data to identify high-probability reversal and continuation setups.

## Overview

Orderflow analysis examines the actual executed trades (market orders hitting the order book) to understand:
- **Who is aggressive**: Buyers (lifting asks) vs Sellers (hitting bids)
- **Where volume clusters**: Price levels with significant activity
- **Absorption**: Large limit orders absorbing aggressive orders
- **Imbalances**: Disproportionate buy vs sell activity at price levels

## Data Source

All algorithms use Binance Futures `aggTrades` REST API:
- `m: true` = Buyer was maker = **SELL** (taker sold into bid)
- `m: false` = Seller was maker = **BUY** (taker bought from ask)

---

## Algorithm 1: Delta Exhaustion

### Concept
Delta exhaustion occurs when aggressive traders (buyers or sellers) push hard but price stops responding. This indicates trapped traders and an imminent reversal.

### Bullish Reversal (Bottom)
```
Conditions:
1. Price trending DOWN (lower lows)
2. Delta strongly NEGATIVE (sellers aggressive)
3. Price STOPS making new lows
4. Candle closes with small body or bullish
```

### Bearish Reversal (Top)
```
Conditions:
1. Price trending UP (higher highs)
2. Delta strongly POSITIVE (buyers aggressive)
3. Price STOPS making new highs
4. Candle closes with small body or bearish
```

### Configuration Parameters

| Parameter | Description | Default |
|-----------|-------------|---------|
| `lookback_candles` | Number of candles to analyze for trend | 5 |
| `min_delta_threshold` | Minimum absolute delta to consider "strong" | Configurable per symbol |
| `price_stall_atr_mult` | Price movement threshold as ATR multiplier | 0.3 |
| `body_ratio_max` | Maximum body/range ratio for exhaustion candle | 0.4 |

### Detection Logic
```
1. Calculate cumulative delta over lookback period
2. Check if delta direction matches price direction
3. Detect price stall (current candle range < ATR * multiplier)
4. Confirm exhaustion candle characteristics
5. Signal reversal in opposite direction
```

---

## Algorithm 2: Absorption

### Concept
Absorption is one of the strongest reversal signals. It occurs when a large limit order absorbs aggressive market orders without price moving. This indicates smart money positioning.

### Bearish Absorption (at Resistance)
```
Conditions:
1. Price at resistance level
2. High buy volume (aggressive buyers)
3. Delta POSITIVE (more buying)
4. But candle closes BEARISH
5. Large volume at the high of candle
```

### Bullish Absorption (at Support)
```
Conditions:
1. Price at support level
2. High sell volume (aggressive sellers)
3. Delta NEGATIVE (more selling)
4. But candle closes BULLISH
5. Large volume at the low of candle
```

### Configuration Parameters

| Parameter | Description | Default |
|-----------|-------------|---------|
| `lookback_candles` | Candles to analyze | 3 |
| `min_volume_mult` | Minimum volume as multiple of average | 1.5 |
| `absorption_zone_ticks` | Ticks from high/low to check for absorption | 3 |
| `min_absorption_ratio` | Min ratio of volume at extreme vs total | 0.3 |
| `opposite_close_required` | Require candle close opposite to delta | true |

### Detection Logic
```
1. Identify high volume candle (> avg * multiplier)
2. Calculate delta direction
3. Check volume concentration at price extreme
4. Verify candle close is opposite to delta
5. Signal reversal
```

---

## Algorithm 3: Imbalance Flip

### Concept
Footprint imbalances show where one side dominated. A flip from buy imbalances to sell imbalances (or vice versa) signals a trend change.

### Imbalance Definition
```
Buy Imbalance:  buyVol > sellVol * imbalance_ratio at a price level
Sell Imbalance: sellVol > buyVol * imbalance_ratio at a price level
```

### Bearish Flip (Top Reversal)
```
Sequence:
1. Uptrend with buy imbalances
2. At the top: sell imbalances appear
3. Price reverses down
```

### Bullish Flip (Bottom Reversal)
```
Sequence:
1. Downtrend with sell imbalances
2. At the bottom: buy imbalances appear
3. Price reverses up
```

### Configuration Parameters

| Parameter | Description | Default |
|-----------|-------------|---------|
| `lookback_candles` | Candles to analyze for imbalance pattern | 5 |
| `imbalance_ratio` | Ratio threshold for imbalance (e.g., 3.0 = 3:1) | 3.0 |
| `min_imbalances_trend` | Minimum imbalances in trend direction | 3 |
| `min_flip_imbalances` | Minimum opposite imbalances for flip | 2 |
| `stacked_imbalance_levels` | Consecutive levels for "stacked" imbalance | 3 |

### Detection Logic
```
1. Count buy vs sell imbalances in lookback period
2. Identify dominant imbalance direction (trend)
3. Detect flip: opposite imbalances appearing
4. Confirm with price action
5. Signal reversal
```

---

## Algorithm 4: Volume Spike No Progress

### Concept
When there's a huge volume spike but price barely moves, it indicates absorption and an imminent reversal. Big players are accumulating/distributing.

### Pattern
```
What you see:
- Huge volume (2x+ average)
- Small candle body
- Price doesn't progress

What it means:
- Big players absorbing
- Reversal imminent
```

### Configuration Parameters

| Parameter | Description | Default |
|-----------|-------------|---------|
| `lookback_candles` | Candles for average volume calculation | 20 |
| `volume_spike_mult` | Minimum volume multiple for "spike" | 2.0 |
| `max_body_atr_ratio` | Maximum body size as ATR ratio | 0.3 |
| `max_range_atr_ratio` | Maximum range as ATR ratio | 0.5 |

### Detection Logic
```
1. Calculate average volume over lookback
2. Detect volume spike (current > avg * multiplier)
3. Check candle size (body and range vs ATR)
4. If small candle + big volume = absorption
5. Signal reversal based on candle close direction
```

---

## Algorithm 5: Stacked Imbalance Failure

### Concept
Stacked imbalances (3+ consecutive price levels with same imbalance) are strong signals. When price fails to follow through after stacked imbalances, it's a powerful reversal signal - breakout traders are trapped.

### Bearish Failure
```
Conditions:
1. Stacked BUY imbalances appear (bullish signal)
2. Price does NOT go up
3. Price goes DOWN instead
4. Trapped buyers = reversal down
```

### Bullish Failure
```
Conditions:
1. Stacked SELL imbalances appear (bearish signal)
2. Price does NOT go down
3. Price goes UP instead
4. Trapped sellers = reversal up
```

### Configuration Parameters

| Parameter | Description | Default |
|-----------|-------------|---------|
| `min_stacked_levels` | Minimum consecutive imbalance levels | 3 |
| `imbalance_ratio` | Ratio for imbalance detection | 3.0 |
| `failure_candles` | Candles to wait for failure confirmation | 2 |
| `failure_atr_mult` | Price move threshold for failure | 0.5 |

### Detection Logic
```
1. Detect stacked imbalances (3+ consecutive levels)
2. Note the expected direction
3. Wait for confirmation candles
4. If price moves opposite to expected = failure
5. Signal reversal in actual price direction
```

---

## Combined Signal Scoring

When multiple algorithms trigger, signals are combined with weights:

| Algorithm | Weight | Reason |
|-----------|--------|--------|
| Delta Exhaustion | 1.0 | Common but reliable |
| Absorption | 1.5 | Very strong signal |
| Imbalance Flip | 1.2 | Clear trend change |
| Volume Spike No Progress | 1.3 | Smart money activity |
| Stacked Imbalance Failure | 1.5 | Trapped traders |

### Minimum Score for Entry
```yaml
min_combined_score: 2.0  # At least 2 algorithms or 1 strong + 1 normal
```

---

## Configuration Structure

```yaml
orderflow:
  enabled: true
  
  # Global settings
  timeframe: "1m"  # Must match watchlist timeframe
  lookback_candles: 20  # For volume averages
  
  # Algorithm toggles
  algorithms:
    delta_exhaustion:
      enabled: true
      aggressive_entry: true
      lookback_candles: 5
      min_delta_threshold_pct: 60  # 60% of volume as delta
      price_stall_atr_mult: 0.3
      body_ratio_max: 0.4
      weight: 1.0
      
    absorption:
      enabled: true
      aggressive_entry: true
      lookback_candles: 3
      min_volume_mult: 1.5
      absorption_zone_ticks: 3
      min_absorption_ratio: 0.3
      opposite_close_required: true
      weight: 1.5
      
    imbalance_flip:
      enabled: true
      aggressive_entry: true
      lookback_candles: 5
      imbalance_ratio: 3.0
      min_imbalances_trend: 3
      min_flip_imbalances: 2
      stacked_imbalance_levels: 3
      weight: 1.2
      
    volume_spike_no_progress:
      enabled: true
      aggressive_entry: true
      lookback_candles: 20
      volume_spike_mult: 2.0
      max_body_atr_ratio: 0.3
      max_range_atr_ratio: 0.5
      weight: 1.3
      
    stacked_imbalance_failure:
      enabled: true
      aggressive_entry: true
      min_stacked_levels: 3
      imbalance_ratio: 3.0
      failure_candles: 2
      failure_atr_mult: 0.5
      weight: 1.5
  
  # Combined scoring
  min_combined_score: 2.0
  require_multiple_signals: false  # If true, need 2+ algorithms
```

---

## Integration with Watchlist Service

The orderflow algorithms integrate with the existing watchlist service as confirmation:

```
1. Watchlist detects CHOCH pattern (market structure)
2. Orderflow algorithms analyze recent candles
3. If orderflow confirms direction → signal strength increases
4. If orderflow contradicts → signal filtered out
```

### Confirmation Modes

| Mode | Description |
|------|-------------|
| `required` | Orderflow must confirm, otherwise no signal |
| `boost` | Orderflow confirmation boosts signal score |
| `filter` | Orderflow contradiction filters out signal |
| `independent` | Orderflow can generate signals without CHOCH |

---

## Notes

1. **Timeframe Alignment**: Orderflow analysis must use the same timeframe as the watchlist service for proper confirmation.

2. **Symbol-Specific Thresholds**: High-volume symbols (BTC, ETH) need higher absolute thresholds than low-volume altcoins. Use percentage-based thresholds where possible.

3. **Market Conditions**: These algorithms work best in:
   - Trending markets with clear reversals
   - High volume periods (not during low liquidity)
   - Symbols with good orderflow data (major pairs)

4. **False Signals**: No algorithm is perfect. Use proper risk management:
   - Stop loss based on structure (below/above swing)
   - Position sizing based on signal strength
   - Maximum daily loss limits
