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

---

## Order Block Zone Configuration

```yaml
# configs/service_liquidation.yaml
order_block_zones_enabled: true
order_block_min_candles: 3           # Minimum candles for valid OB
order_block_max_age_candles: 50      # Maximum age of OB in candles
order_block_min_strength: 0.3        # Minimum strength score
order_block_min_impulsive: 2         # Minimum impulsive candles in the move
order_block_max_lookback: 30         # Maximum candles to look back for OB
order_block_displacement_mult: 2.0   # Displacement must be >= this * OB body size
order_block_max_opposite_in_move: 1  # Max opposite candles allowed within impulsive move
```

---

## Order Block Detection Algorithm

The Order Block detection algorithm identifies the **last opposite candle before a violent (impulsive) move**. This is a core SMC concept where institutional orders are placed.

### Algorithm Logic

```
1. Scan backwards from current candle looking for impulsive sequences
2. An impulsive sequence consists of:
   - At least `order_block_min_impulsive` candles of the same direction (bullish/bearish)
   - Up to `order_block_max_opposite_in_move` opposite candles are tolerated within the sequence
3. The Order Block is the opposite-colored candle immediately before the impulsive sequence
4. Validate displacement: The move from OB body to extreme point must be >= OB body * displacement_mult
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

### Opposite Candle Tolerance

The `order_block_max_opposite_in_move` parameter allows for imperfect impulsive moves. In real markets, an impulsive move may contain 1-2 opposite candles without invalidating the overall momentum:

```
Example with max_opposite_in_move = 1:

Valid impulsive sequence (bearish):
  🟢 (OB) → 🔴 → 🔴 → 🟢 → 🔴 → 🔴
            ↑    ↑    ↑    ↑    ↑
         impulsive  opposite  impulsive (still valid - only 1 opposite)

Invalid sequence:
  🟢 (OB) → 🔴 → 🟢 → 🟢 → 🔴
            ↑    ↑    ↑
         impulsive  2 opposite candles (exceeds limit - sequence ends)
```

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
  "zones": [
    {
      "type": "resistance",
      "zone_type": "order_block",
      "high": 45000.0,
      "low": 44500.0,
      "strength": 0.75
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
