# Orderflow Scalping Algorithms

This document describes the orderflow-based scalping algorithms used for trade confirmation at liquidation zones. These algorithms analyze Binance aggTrade data to identify high-probability reversal setups.

## Overview

Orderflow analysis examines the actual executed trades (market orders hitting the order book) to understand:
- **Who is aggressive**: Buyers (lifting asks) vs Sellers (hitting bids)
- **Where volume clusters**: Price levels with significant activity
- **Absorption**: Large limit orders absorbing aggressive orders
- **Imbalances**: Disproportionate buy vs sell activity at price levels
- **Divergence**: When price and delta disagree (delta wins)

## Data Source

All algorithms use Binance Futures `aggTrades` REST API:
- `m: true` = Buyer was maker = **SELL** (taker sold into bid)
- `m: false` = Seller was maker = **BUY** (taker bought from ask)

## Execution Context

**IMPORTANT**: Orderflow analysis only runs when price touches a liquidation zone:

```
1. Liquidation Zone detected (from liquidation service)
         ↓
2. Price touches the zone
         ↓
3. ONLY THEN → Run orderflow analysis
         ↓
4. If orderflow pattern detected + matches HTF direction → Signal
```

This ensures we only analyze orderflow at known important levels where reversals are likely.

---

## Global Filters

These filters apply to all algorithms:

| Filter | Config Parameter | Default | Description |
|--------|------------------|---------|-------------|
| **Delta Intensity** | `min_delta_intensity_pct` | 40 | Delta must be ≥ 40% of volume (one side clearly dominating) |
| **Max Age** | N/A | 2 candles | Signals must be on current or previous candle |
| **HTF Direction** | N/A | Required | All signals must match Higher Timeframe direction |

---

## Algorithm 0: Delta Divergence (Highest Priority)

### Concept
Delta divergence is the **#1 professional signal**. When price and cumulative delta disagree, delta wins. This indicates exhaustion before price confirms it.

### Bullish Divergence (Bottom)
```
Conditions:
1. Price makes LOWER LOW
2. But cumulative delta makes HIGHER LOW
3. Sellers losing conviction = reversal up
```

### Bearish Divergence (Top)
```
Conditions:
1. Price makes HIGHER HIGH
2. But cumulative delta makes LOWER HIGH
3. Buyers losing conviction = reversal down
```

### Configuration Parameters

| Parameter | Description | Default |
|-----------|-------------|---------|
| `lookback_candles` | Candles to find swing highs/lows | 10 |
| `min_swing_size` | Minimum swing size as ATR multiplier | 0.5 |
| `divergence_pct` | Minimum divergence percentage | 20 |

### Detection Logic
```
1. Find swing highs/lows in lookback period
2. Track cumulative delta at each swing point
3. Compare price swings vs delta swings
4. If price makes new extreme but delta doesn't = divergence
5. Signal reversal in delta's direction
```

---

## Algorithm 1: Delta Exhaustion

### Concept
Delta exhaustion occurs when aggressive traders push hard but price stops responding. This indicates trapped traders and an imminent reversal. Now includes **wick analysis** for rejection confirmation.

### Bullish Reversal (Bottom)
```
Conditions:
1. Price trending DOWN (lower lows)
2. Delta strongly NEGATIVE (≥70% of volume)
3. Price STOPS making new lows
4. Candle closes with small body
5. Long LOWER WICK (≥40% of range) = rejection
```

### Bearish Reversal (Top)
```
Conditions:
1. Price trending UP (higher highs)
2. Delta strongly POSITIVE (≥70% of volume)
3. Price STOPS making new highs
4. Candle closes with small body
5. Long UPPER WICK (≥40% of range) = rejection
```

### Configuration Parameters

| Parameter | Description | Default |
|-----------|-------------|---------|
| `lookback_candles` | Number of candles to analyze for trend | 8 |
| `min_delta_threshold_pct` | Minimum delta as % of total volume | 70 |
| `price_stall_atr_mult` | Price movement threshold as ATR multiplier | 0.2 |
| `body_ratio_max` | Maximum body/range ratio for exhaustion candle | 0.4 |
| `min_wick_ratio` | Minimum rejection wick as % of range | 0.4 |

### Detection Logic
```
1. Calculate cumulative delta over lookback period
2. Check if delta direction matches price direction
3. Detect price stall (current candle range < ATR * multiplier)
4. Check for rejection wick (long wick opposite to trend)
5. Signal reversal in opposite direction
```

---

## Algorithm 2: Absorption (Multi-Candle)

### Concept
Absorption is one of the strongest reversal signals. It occurs when large limit orders absorb aggressive market orders without price moving. Now tracks absorption **over multiple candles** for stronger confirmation.

### Bearish Absorption (at Resistance)
```
Conditions:
1. High buy volume over 2+ candles (≥2.5x average)
2. Delta POSITIVE (more buying)
3. But candles close BEARISH or fail to progress
4. ≥40% of volume concentrated at highs
5. Price not progressing up
```

### Bullish Absorption (at Support)
```
Conditions:
1. High sell volume over 2+ candles (≥2.5x average)
2. Delta NEGATIVE (more selling)
3. But candles close BULLISH or fail to progress
4. ≥40% of volume concentrated at lows
5. Price not progressing down
```

### Configuration Parameters

| Parameter | Description | Default |
|-----------|-------------|---------|
| `lookback_candles` | Candles for average volume calculation | 10 |
| `min_volume_mult` | Minimum volume as multiple of average | 2.5 |
| `absorption_zone_ticks` | Ticks from high/low to check for absorption | 3 |
| `min_absorption_ratio` | Min ratio of volume at extreme vs total | 0.4 |
| `opposite_close_required` | Require candle close opposite to delta | true |
| `min_absorption_candles` | Minimum consecutive candles showing absorption | 2 |

### Detection Logic
```
1. Calculate average volume over lookback
2. Track absorption characteristics over multiple candles
3. Check volume concentration at price extremes
4. Verify price is not progressing despite volume
5. Signal reversal
```

---

## Algorithm 3: Imbalance Flip

### Concept
Footprint imbalances show where one side dominated. A flip from buy imbalances to sell imbalances (or vice versa) signals a trend change.

### Diagonal Imbalance Definition (Professional Method)
```
Buy Imbalance:  BuyVol[N] > SellVol[N+1] * ratio (buyers at N overwhelming sellers above)
Sell Imbalance: SellVol[N] > BuyVol[N-1] * ratio (sellers at N overwhelming buyers below)
```

### Significance Check
**IMPORTANT**: Imbalances must be **significant** relative to recent activity:
```
minSignificantVolume = avgLevelVolume × min_imbalance_volume_mult
```
An imbalance only counts if its dominant volume ≥ `minSignificantVolume`.

### Bearish Flip (Top Reversal)
```
Conditions:
1. Previous candle had ≥5 SIGNIFICANT buy imbalances
2. Current candle has ≥4 SIGNIFICANT sell imbalances
3. Sell imbalances > buy imbalances (dominance)
4. Delta is NEGATIVE (confirms sellers winning)
```

### Bullish Flip (Bottom Reversal)
```
Conditions:
1. Previous candle had ≥5 SIGNIFICANT sell imbalances
2. Current candle has ≥4 SIGNIFICANT buy imbalances
3. Buy imbalances > sell imbalances (dominance)
4. Delta is POSITIVE (confirms buyers winning)
```

### Configuration Parameters

| Parameter | Description | Default |
|-----------|-------------|---------|
| `lookback_candles` | Candles for significance baseline | 12 |
| `imbalance_ratio` | Ratio threshold for imbalance (5:1) | 5.0 |
| `min_imbalances_trend` | Minimum imbalances in trend direction | 5 |
| `min_flip_imbalances` | Minimum opposite imbalances for flip | 4 |
| `stacked_imbalance_levels` | Consecutive levels for "stacked" imbalance | 3 |
| `min_imbalance_volume_mult` | Imbalance volume must be ≥ X × avg level volume | 2.0 |

### Detection Logic
```
1. Calculate average level volume from lookback candles
2. Set minSignificantVolume = avgLevelVolume × 2.0
3. Count SIGNIFICANT diagonal imbalances in previous candle
4. Count SIGNIFICANT diagonal imbalances in current candle
5. Detect flip with dominance and delta confirmation
6. Signal reversal
```

---

## Algorithm 4: Volume Spike No Progress

### Concept
When there's a huge volume spike but price barely moves, it indicates absorption and an imminent reversal. Big players are accumulating/distributing.

### Pattern
```
What you see:
- Huge volume (≥3x average)
- Tiny candle body (≤0.2 ATR)
- Small range (≤0.4 ATR)

What it means:
- Big players absorbing
- Reversal imminent
```

### Configuration Parameters

| Parameter | Description | Default |
|-----------|-------------|---------|
| `lookback_candles` | Candles for average volume calculation | 20 |
| `volume_spike_mult` | Minimum volume multiple for "spike" | 3.0 |
| `max_body_atr_ratio` | Maximum body size as ATR ratio | 0.2 |
| `max_range_atr_ratio` | Maximum range as ATR ratio | 0.4 |

### Detection Logic
```
1. Calculate average volume over lookback
2. Detect volume spike (current > avg × 3.0)
3. Check candle size (body ≤ 0.2 ATR, range ≤ 0.4 ATR)
4. If small candle + big volume = absorption
5. Signal reversal based on delta vs candle close
```

---

## Algorithm 5: Stacked Imbalance Failure

### Concept
Stacked imbalances (5+ consecutive price levels with same imbalance) are strong signals. When price fails to follow through after stacked imbalances, it's a powerful reversal signal - breakout traders are trapped.

### Significance Check
**IMPORTANT**: Stacked imbalances must be **significant** relative to recent activity:
```
minSignificantVolume = avgLevelVolume × min_imbalance_volume_mult
```
Each level in the stack must have dominant volume ≥ `minSignificantVolume`.

### Bearish Failure
```
Conditions:
1. Stacked BUY imbalances appear (5+ consecutive SIGNIFICANT levels)
2. Price does NOT go up
3. Price goes DOWN instead (≥0.5 ATR)
4. Trapped buyers = reversal down
```

### Bullish Failure
```
Conditions:
1. Stacked SELL imbalances appear (5+ consecutive SIGNIFICANT levels)
2. Price does NOT go down
3. Price goes UP instead (≥0.5 ATR)
4. Trapped sellers = reversal up
```

### Configuration Parameters

| Parameter | Description | Default |
|-----------|-------------|---------|
| `min_stacked_levels` | Minimum consecutive imbalance levels | 5 |
| `imbalance_ratio` | Ratio for imbalance detection (5:1) | 5.0 |
| `failure_candles` | Candles to wait for failure confirmation | 3 |
| `failure_atr_mult` | Price move threshold for failure | 0.5 |
| `min_imbalance_volume_mult` | Imbalance volume must be ≥ X × avg level volume | 2.0 |

### Detection Logic
```
1. Calculate average level volume from 10 candles before signal
2. Set minSignificantVolume = avgLevelVolume × 2.0
3. Detect SIGNIFICANT stacked imbalances (5+ consecutive levels)
4. Note the expected direction
5. Wait for 3 confirmation candles
6. If price moves ≥0.5 ATR opposite to expected = failure
7. Signal reversal in actual price direction
```

---

## Algorithm Summary

| # | Algorithm | Candles | What It Detects | Key Thresholds |
|---|-----------|---------|-----------------|----------------|
| 0 | **Delta Divergence** | 10 | Price vs delta disagreement | 20% divergence |
| 1 | **Delta Exhaustion** | 9 | Aggressive traders trapped | 70% delta, 40% wick |
| 2 | **Absorption** | 12 | Limit orders absorbing market orders | 2.5x volume, 2 candles |
| 3 | **Imbalance Flip** | 2 | Diagonal imbalance direction change | 5:1 ratio, 2x significance |
| 4 | **Volume Spike No Progress** | 21 | High volume, no price movement | 3x volume, 0.2 ATR body |
| 5 | **Stacked Imbalance Failure** | 5 | Stacked imbalances that fail | 5 levels, 2x significance |

---

## Signal Combination

When ANY algorithm triggers a valid signal:
1. Signal direction must match HTF direction
2. Signal must be on current or previous candle (max age = 2)
3. If multiple algorithms agree → higher confidence

**No scoring system** - if any pattern is present and matches HTF, it's published.

---

## Configuration Example

```yaml
orderflow:
  enabled: true
  confirmation_mode: "independent"
  lookback_candles: 20
  min_combined_score: 1.0
  require_multiple_signals: false
  min_delta_intensity_pct: 40
  
  delta_divergence:
    enabled: true
    lookback_candles: 10
    min_swing_size: 0.5
    divergence_pct: 20
  
  delta_exhaustion:
    enabled: true
    lookback_candles: 8
    min_delta_threshold_pct: 70
    price_stall_atr_mult: 0.2
    body_ratio_max: 0.4
    min_wick_ratio: 0.4
  
  absorption:
    enabled: true
    lookback_candles: 10
    min_volume_mult: 2.5
    min_absorption_ratio: 0.4
    opposite_close_required: true
    min_absorption_candles: 2
  
  imbalance_flip:
    enabled: true
    lookback_candles: 12
    imbalance_ratio: 5.0
    min_imbalances_trend: 5
    min_flip_imbalances: 4
    min_imbalance_volume_mult: 2.0
  
  volume_spike_no_progress:
    enabled: true
    lookback_candles: 20
    volume_spike_mult: 3.0
    max_body_atr_ratio: 0.2
    max_range_atr_ratio: 0.4
  
  stacked_imbalance_failure:
    enabled: true
    min_stacked_levels: 5
    imbalance_ratio: 5.0
    failure_candles: 3
    failure_atr_mult: 0.5
    min_imbalance_volume_mult: 2.0
```

---

## Integration with Liquidation Zones

The orderflow algorithms integrate with liquidation zones as confirmation:

```
1. Liquidation service detects zone (clustered stops)
2. Price touches the zone
3. Orderflow algorithms analyze recent candles
4. If orderflow pattern detected + matches HTF direction → Signal published
5. Execution service places trade
```

### Why Liquidation Zones + Orderflow Works

| Component | What It Provides |
|-----------|------------------|
| **Liquidation Zone** | WHERE to look (important price levels) |
| **HTF Direction** | WHICH direction to trade |
| **Orderflow** | WHEN to enter (confirmation of reversal) |

---

## Notes

1. **Significance Matters**: Imbalances are only counted if their volume is ≥2x the average level volume. This filters out noise.

2. **Delta Intensity**: Signals require delta to be ≥40% of volume, ensuring one side is clearly dominating.

3. **Wick Analysis**: Delta exhaustion now requires rejection wicks (≥40% of range) for confirmation.

4. **Multi-Candle Absorption**: Absorption now tracks patterns over 2+ candles for stronger confirmation.

5. **Diagonal Imbalances**: Uses professional footprint method (BuyVol[N] vs SellVol[N+1]) not horizontal comparison.

6. **False Signals**: No algorithm is perfect. Use proper risk management:
   - Stop loss based on structure (below/above swing)
   - Position sizing based on account risk
   - Maximum daily loss limits
