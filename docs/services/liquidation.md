# Liquidation Service (4H Timeframe)

**Purpose**: Identify institutional liquidity zones where price is likely to react, and generate liquidity targets for TP calculation.

---

## Zone Types

The liquidation service supports multiple zone generation methods (each toggleable):

| Zone Type | Description | Config Toggle |
|-----------|-------------|---------------|
| **Order Block** | Last opposing candle before impulse move | `order_block_zones_enabled: true` |
| **FVG** | Price imbalances (Fair Value Gaps) | `fvg_zones_enabled: true` |
| **OTE** | Fibonacci retracement zones (0.618-0.786) | `ote_zones_enabled: false` |
| **Swing** | Swing-based zones for ranged markets | `swing_zones_enabled: false` |
| **EQH/EQL** | Equal Highs/Lows liquidity pools | `eqhl_zones_enabled: false` |

### Zone Origin Tracking

Each zone stores its **origin candle index** (as "candles from end" - how many HTF candles ago the zone formed) for downstream services (e.g., watchlist) to calculate dynamic lookback periods:

| Zone Type | Origin Field | OriginCandleIdx Value |
|-----------|--------------|----------------------|
| Order Block | `"OB"` | Candles from end (how many HTF candles ago the OB formed) |
| FVG | `"FVG"` | Candles from end (how many HTF candles ago the FVG formed) |
| OTE | `"OTE"` | Candles from end (how many HTF candles ago the swing point was) |
| EQH | `"EQH"` | Candles from end (how many HTF candles ago the equal highs formed) |
| EQL | `"EQL"` | Candles from end (how many HTF candles ago the equal lows formed) |
| SWING | `"SWING"` | Candles from end (how many HTF candles ago the swing zone formed) |

**Conversion**: The liquidation service converts absolute candle indices to "candles from end" using: `len(candles) - 1 - absoluteIndex`

This data is stored in Redis and consumed by the watchlist service to dynamically calculate how many LTF candles to fetch for CHOCH detection using the formula: `htf_candles_ago × htf_hours × 60 / choch_minutes`

### Zone Invalidation

All zone types include invalidation logic - if price closes beyond the zone after it was formed, the zone is invalidated and the next valid zone is searched:

| Zone Type | Invalidation Condition |
|-----------|------------------------|
| Order Block | Candle closes beyond the entire OB zone |
| FVG | Candle closes beyond the entire FVG zone |
| EQH (Equal Highs) | Candle closes above the zone (equal high + buffer) |
| EQL (Equal Lows) | Candle closes below the zone (equal low - buffer) |

---

## Order Block Zone Configuration

```yaml
# configs/service_liquidation.yaml
order_block_zones_enabled: true
order_block_min_candles: 3           # Minimum candles for valid OB
order_block_max_age_candles: 50      # Maximum age of OB in candles
order_block_min_strength: 0.3        # Minimum strength score
order_block_min_impulsive: 2         # Minimum impulsive candles in the move
order_block_max_lookback: 100        # Maximum candles to look back for OB
order_block_displacement_mult: 2.0   # Displacement must be >= this * OB body size
order_block_max_opposite_in_move: 2  # Max CONSECUTIVE opposite candles allowed within impulsive move
```

---

## Order Block Detection Algorithm

The Order Block detection algorithm identifies the **origin of an impulsive move** by finding where the move "breaks". This is a core SMC concept where institutional orders are placed.

### Algorithm Logic (Backward Scanning)

The algorithm scans **backwards** from the most recent candle to find the origin of impulsive moves:

```
1. Start from the most recent candle and scan backwards
2. Find an impulsive candle (matches the market direction - red for bearish, green for bullish)
3. Track the impulsive move backwards:
   a. Count impulsive candles in the move
   b. The move BREAKS (and OB is identified) when EITHER condition is met:
   
   CONDITION 1: Consecutive Opposite Threshold
      - More than `max_opposite_in_move` CONSECUTIVE opposite candles found
      - The FIRST opposite candle in that breaking streak is the Order Block
   
   CONDITION 2: Engulfing Candle
      - An opposite candle ENGULFS the previous impulsive candle
      - For bearish: green candle's body low (Open) < red candle's Close
      - For bullish: red candle's body high (Open) > green candle's Close
      - The engulfing candle itself is the Order Block

4. Validate the OB:
   a. Move must have at least `order_block_min_impulsive` impulsive candles
   b. Displacement must be >= OB body size × displacement_mult
5. Return the MOST RECENT valid OB (closest to current price)
```

### Break Condition 1: Consecutive Opposite Threshold

```
Scanning backwards ←←←←←←←←←←←←←←←←←←←←←←←←←←←←←←←←←←←←←←←

Candles (oldest to newest), max_opposite_in_move = 2:
  🟢 🟢 🟢 🔴 🔴 🟢 🔴 🔴 🔴 🔴 🔴 🔴 (current)
  ↑  ↑  ↑  ↑  ↑  ↑  ↑  ↑  ↑  ↑  ↑  ↑
  │  │  │  │  │  │  └──────────────┴── Impulsive move (6 red candles)
  │  │  │  │  │  └── 1 opposite (allowed, < 2 consecutive)
  │  │  │  │  └── Impulsive continues
  │  │  │  └── Impulsive continues
  │  │  └── 3rd consecutive opposite → BREAKS the move!
  │  └── 2nd consecutive opposite
  └── 1st consecutive opposite → THIS IS THE ORDER BLOCK
```

### Break Condition 2: Engulfing Candle

```
Scanning backwards ←←←←←←←←←←←←←←←←←←←←←←←←←←←←←←←←←←←←←←←

Bearish market example:
  🟢 🔴 🔴 🔴 🔴 🔴 (current)
  ↑  ↑  ↑  ↑  ↑  ↑
  │  └──────────┴── Impulsive move (5 red candles)
  └── Green candle with Open < previous red's Close → ENGULFS → ORDER BLOCK

The green candle's body extends below where the red candle closed,
indicating strong buying pressure that originated the bearish move.
```

### Displacement Calculation

The displacement measures the **directional movement** from the Order Block candle:

- **Bearish OB (bullish candle before bearish move)**:
  - Displacement = OB candle Low → Lowest point of impulsive move
  - Required: displacement >= OB body size × displacement_mult

- **Bullish OB (bearish candle before bullish move)**:
  - Displacement = OB candle High → Highest point of impulsive move
  - Required: displacement >= OB body size × displacement_mult

**Note**: The displacement is measured from the OB candle's **body** (not the full range including wicks), ensuring we capture actual directional movement rather than wick-inflated ranges.

### Consecutive vs Total Opposite Candles

The `order_block_max_opposite_in_move` parameter controls **CONSECUTIVE** opposite candles, not total:

```
Example with max_opposite_in_move = 2:

Valid impulsive sequence (bearish) - opposite candles are NOT consecutive:
  🟢 → 🔴 → 🔴 → 🟢 → 🔴 → 🔴 → 🟢 → 🔴 → 🔴
       ↑    ↑    ↑    ↑    ↑    ↑    ↑    ↑
       imp  imp  1opp imp  imp  1opp imp  imp
       (Total 3 opposite candles, but never more than 1 consecutive - VALID)

Invalid sequence - 3 CONSECUTIVE opposite candles:
  🟢 → 🟢 → 🟢 → 🔴 → 🔴 → 🔴 → 🔴
  ↑    ↑    ↑    ↑    ↑    ↑    ↑
  OB   2nd  3rd  └────────────────── Impulsive move
  │    │    └── 3rd consecutive opposite → BREAKS!
  │    └── 2nd consecutive opposite
  └── 1st consecutive opposite → ORDER BLOCK
```

### OB Selection: Most Recent

When multiple valid Order Blocks are found, the algorithm returns the **most recent** one (closest to current price). This ensures we're trading based on the nearest institutional level rather than older, potentially invalidated zones.

---

## FVG Zone Configuration

```yaml
fvg_zones_enabled: true
fvg_min_gap_atr_pct: 0.30         # Minimum gap size as % of ATR (30%)
```

---

## Liquidity Targets for TP Calculation

**Purpose**: Generate HTF swing points as take profit targets for the execution service.

The liquidation service identifies:
- **Sell-Side Liquidity**: Swing highs above current price (TP targets for long trades)
- **Buy-Side Liquidity**: Swing lows below current price (TP targets for short trades)

```
Liquidity Target Generation:
1. Extract swing highs/lows from direction data
2. Filter by position relative to current price
3. Sort by recency (most recent first)
4. Publish to Redis for execution service consumption
```

### Output Format

```json
{
  "symbol": "BTCUSDT",
  "direction": "bearish",
  "timeframe": "4h",
  "zones": [
    {
      "type": "resistance",
      "zone_type": "order_block",
      "high": 45000.0,
      "low": 44500.0,
      "strength": 0.75,
      "origin": "OB",
      "origin_candle_idx": 150,
      "candles_analyzed": 186
    }
  ],
  "liquidity_targets": {
    "sell_side_liquidity": [
      {"price": 46000.0, "distance_pct": 2.5, "type": "swing_high", "index": 45}
    ],
    "buy_side_liquidity": [
      {"price": 43000.0, "distance_pct": 3.2, "type": "swing_low", "index": 38}
    ]
  }
}
```

---

## Related Documentation

- [SMC Overview](./smc-overview.md)
- [Direction Service](./smc-direction-service.md)
- [Execution Service](./smc-execution-service.md)
