# Orderflow Scalping Algorithms

This document describes the orderflow-based scalping algorithms used for **trade confirmation**. These algorithms analyze Binance aggTrade data to **confirm** the expected direction at liquidation zones.

## Core Philosophy: Confirmation, Not Signal Generation

**IMPORTANT**: Orderflow algorithms do NOT generate independent trading signals. They serve as **confirmation** of the HTF direction at a zone.

### The Confirmation Logic

```
IF price at RESISTANCE zone AND HTF BEARISH:
    Look for: absorption of buyers, delta exhaustion, sell imbalances appearing
    = Confirms SHORT

IF price at SUPPORT zone AND HTF BULLISH:
    Look for: absorption of sellers, delta exhaustion, buy imbalances appearing
    = Confirms LONG
```

### Why This Matters

1. **Zone provides context**: We already know the expected direction from HTF analysis
2. **Orderflow validates**: We check if market participants are behaving as expected
3. **No contradictions**: If orderflow shows opposite behavior, we skip the trade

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
Delta exhaustion occurs when aggressive traders (buyers or sellers) push hard but price stops responding. This indicates trapped traders and confirms reversal at the zone.

### At Resistance Zone (Confirms SHORT)
```
Conditions:
1. Price trending UP (higher highs)
2. Delta strongly POSITIVE (buyers aggressive)
3. Price STOPS making new highs
4. Candle closes with small body or bearish
= Buyers exhausted, confirms SHORT
```

### At Support Zone (Confirms LONG)
```
Conditions:
1. Price trending DOWN (lower lows)
2. Delta strongly NEGATIVE (sellers aggressive)
3. Price STOPS making new lows
4. Candle closes with small body or bullish
= Sellers exhausted, confirms LONG
```

### Configuration Parameters

| Parameter | Description | Default |
|-----------|-------------|---------|
| `lookback_candles` | Number of candles to analyze for trend | 5 |
| `min_delta_threshold_pct` | Minimum delta as % of volume | 60 |
| `price_stall_atr_mult` | Price movement threshold as ATR multiplier | 0.3 |
| `body_ratio_max` | Maximum body/range ratio for exhaustion candle | 0.4 |
| `min_wick_ratio` | Minimum wick ratio for rejection | 0.3 |

---

## Algorithm 2: Absorption

### Concept
Absorption is one of the strongest confirmation signals. It occurs when a large limit order absorbs aggressive market orders without price moving. This indicates smart money positioning at the zone.

### At Resistance Zone (Confirms SHORT)
```
Conditions:
1. Price at resistance level
2. High buy volume (aggressive buyers)
3. Delta POSITIVE (more buying)
4. But candle closes BEARISH
5. Large volume at the high of candle
= Sellers absorbing buyers, confirms SHORT
```

### At Support Zone (Confirms LONG)
```
Conditions:
1. Price at support level
2. High sell volume (aggressive sellers)
3. Delta NEGATIVE (more selling)
4. But candle closes BULLISH
5. Large volume at the low of candle
= Buyers absorbing sellers, confirms LONG
```

### Configuration Parameters

| Parameter | Description | Default |
|-----------|-------------|---------|
| `lookback_candles` | Candles to analyze | 3 |
| `min_volume_mult` | Minimum volume as multiple of average | 1.5 |
| `absorption_zone_ticks` | Ticks from high/low to check for absorption | 3 |
| `min_absorption_ratio` | Min ratio of volume at extreme vs total | 0.3 |
| `min_absorption_candles` | Minimum consecutive candles showing absorption | 1 |

---

## Algorithm 3: Imbalance Flip

### Concept
Footprint imbalances show where one side dominated. A flip from buy imbalances to sell imbalances (or vice versa) confirms the expected reversal at the zone.

### Imbalance Definition (Diagonal)
```
Buy Imbalance:  buyVol[N] > sellVol[N+1] * imbalance_ratio
Sell Imbalance: sellVol[N] > buyVol[N-1] * imbalance_ratio
```

### At Resistance Zone (Confirms SHORT)
```
Sequence:
1. Uptrend with buy imbalances
2. At resistance: sell imbalances appear
3. Confirms sellers taking control
= Confirms SHORT
```

### At Support Zone (Confirms LONG)
```
Sequence:
1. Downtrend with sell imbalances
2. At support: buy imbalances appear
3. Confirms buyers taking control
= Confirms LONG
```

### Configuration Parameters

| Parameter | Description | Default |
|-----------|-------------|---------|
| `lookback_candles` | Candles to analyze for imbalance pattern | 5 |
| `imbalance_ratio` | Ratio threshold for imbalance (e.g., 3.0 = 3:1) | 3.0 |
| `min_imbalances_trend` | Minimum imbalances in trend direction | 3 |
| `min_flip_imbalances` | Minimum opposite imbalances for flip | 2 |
| `min_imbalance_volume_mult` | Minimum volume multiplier vs average | 1.5 |

---

## Algorithm 4: Volume Spike No Progress

### Concept
When there's a huge volume spike but price barely moves, it indicates absorption and confirms reversal at the zone. Big players are accumulating/distributing.

### At Resistance Zone (Confirms SHORT)
```
What you see:
- Huge volume (2x+ average)
- Small candle body
- Price doesn't progress UP
= Sellers absorbing buyers, confirms SHORT
```

### At Support Zone (Confirms LONG)
```
What you see:
- Huge volume (2x+ average)
- Small candle body
- Price doesn't progress DOWN
= Buyers absorbing sellers, confirms LONG
```

### Configuration Parameters

| Parameter | Description | Default |
|-----------|-------------|---------|
| `lookback_candles` | Candles for average volume calculation | 20 |
| `volume_spike_mult` | Minimum volume multiple for "spike" | 2.0 |
| `max_body_atr_ratio` | Maximum body size as ATR ratio | 0.3 |
| `max_range_atr_ratio` | Maximum range as ATR ratio | 0.5 |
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
Stacked imbalances (3+ consecutive price levels with same imbalance) are strong signals. When price fails to follow through after stacked imbalances, it confirms reversal at the zone - breakout traders are trapped.

### At Resistance Zone (Confirms SHORT)
```
Conditions:
1. Stacked BUY imbalances appear (bullish signal)
2. Price does NOT go up
3. Price goes DOWN instead
4. Trapped buyers = confirms SHORT
```

### At Support Zone (Confirms LONG)
```
Conditions:
1. Stacked SELL imbalances appear (bearish signal)
2. Price does NOT go down
3. Price goes UP instead
4. Trapped sellers = confirms LONG
```

### Configuration Parameters

| Parameter | Description | Default |
|-----------|-------------|---------|
| `min_stacked_levels` | Minimum consecutive imbalance levels | 3 |
| `imbalance_ratio` | Ratio for imbalance detection | 3.0 |
| `failure_candles` | Candles to wait for failure confirmation | 2 |
| `failure_atr_mult` | Price move threshold for failure | 0.5 |
| `min_imbalance_volume_mult` | Minimum volume multiplier vs average | 1.5 |

---

## Execution Flow

### When Orderflow Analysis Runs

1. **Price reaches liquidation zone** (support or resistance)
2. **HTF direction is known** (bullish or bearish)
3. **Expected direction is determined**:
   - Resistance + Bearish HTF → expect SHORT confirmation
   - Support + Bullish HTF → expect LONG confirmation
4. **Orderflow algorithms run** looking for patterns that CONFIRM expected direction
5. **Only matching patterns count** - contradicting patterns are ignored

### What Happens

```
Zone: Resistance
HTF: Bearish
Expected: SHORT

Orderflow finds:
- Delta Exhaustion → LONG signal → IGNORED (contradicts)
- Absorption → SHORT signal → CONFIRMED ✓
- Imbalance Flip → SHORT signal → CONFIRMED ✓

Result: SHORT confirmed by 2 patterns
```

---

## Global Filters

### Max Age
Patterns must be detected on the current or previous candle (max 2 candles old).

### HTF Direction Alignment
All patterns MUST align with the expected direction based on zone type and HTF bias. Contradicting patterns are ignored.

---

## Configuration Example

```yaml
orderflow:
  enabled: true
  lookback_candles: 20
  
  delta_exhaustion:
    enabled: true
    lookback_candles: 5
    min_delta_threshold_pct: 60
    price_stall_atr_mult: 0.3
    body_ratio_max: 0.4
    min_wick_ratio: 0.3
  
  absorption:
    enabled: true
    lookback_candles: 3
    min_volume_mult: 1.5
    absorption_zone_ticks: 3
    min_absorption_ratio: 0.3
    min_absorption_candles: 1
  
  imbalance_flip:
    enabled: true
    lookback_candles: 5
    imbalance_ratio: 3.0
    min_imbalances_trend: 3
    min_flip_imbalances: 2
    min_imbalance_volume_mult: 1.5
  
  volume_spike_no_progress:
    enabled: true
    lookback_candles: 20
    volume_spike_mult: 2.0
    max_body_atr_ratio: 0.3
    max_range_atr_ratio: 0.5
  
  stacked_imbalance_failure:
    enabled: true
    min_stacked_levels: 3
    imbalance_ratio: 3.0
    failure_candles: 2
    failure_atr_mult: 0.5
    min_imbalance_volume_mult: 1.5
```

---

## Summary

| Algorithm | What It Detects | Confirms |
|-----------|-----------------|----------|
| Delta Exhaustion | Trapped aggressive traders | Reversal at zone |
| Absorption | Smart money absorbing | Reversal at zone |
| Imbalance Flip | Control changing hands | Reversal at zone |
| Volume Spike No Progress | Hidden absorption | Reversal at zone |
| Stacked Imbalance Failure | Trapped breakout traders | Reversal at zone |

**Key Point**: These algorithms don't generate independent signals. They **confirm** the expected direction at a liquidation zone based on HTF analysis.
