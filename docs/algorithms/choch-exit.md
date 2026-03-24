# CHOCH Exit Strategy (Market Structure-based Trade Management)

## Overview

The CHOCH Exit strategy replaces arbitrary swing-based trailing stop loss with market structure logic. Instead of trailing SL based on swing points with arbitrary lookback periods, this strategy exits trades when the market structure actually changes (Change of Character).

## Why CHOCH Exit is Better

| Aspect | Swing-based Trailing | CHOCH Exit |
|--------|---------------------|------------|
| Logic | Arbitrary lookback periods | Actual market structure |
| Exit Trigger | Swing point proximity | Structure change (CHOCH) |
| Consistency | Different from entry logic | Same logic as entry detection |
| False Signals | Many (swing noise) | Fewer (structure-based) |

## Algorithm

### For SHORT Positions

```text
1. Entry candle = first BOS (B1)
2. Find subsequent BOS (B2, B3, ...) - candles that CLOSE below previous BOS low
3. For each BOS, extend to the lowest low (same as watchlist CHOCH)
4. Take the last two BOS (prior BOS and last BOS)
5. Find internal HIGH between them (excluding BOS candles)
6. If any candle AFTER last BOS CLOSES ABOVE internal high → CHOCH → EXIT

Visual:
                    Internal HIGH
                         ↓
    Entry (B1)          ┌─┐
        │              /│ │\
        ▼             / │ │ \
       ┌─┐           /  │ │  \
      /│ │\         /   │ │   \
     / │ │ \       /    │ │    \
    /  │ │  \     /     │ │     \
   /   │ │   \   /      │ │      \
  ▼    │ │    ▼ ▼       │ │       ▼
 B2    │ │    B3        │ │      CHOCH!
       │ │              │ │      (close > internal high)
       └─┘              └─┘
```

### For LONG Positions

```text
1. Entry candle = first BOS (B1)
2. Find subsequent BOS (B2, B3, ...) - candles that CLOSE above previous BOS high
3. For each BOS, extend to the highest high (same as watchlist CHOCH)
4. Take the last two BOS (prior BOS and last BOS)
5. Find internal LOW between them (excluding BOS candles)
6. If any candle AFTER last BOS CLOSES BELOW internal low → CHOCH → EXIT

Visual:
  ▲    │ │    ▲ ▲       │ │       ▲
 B2    │ │    B3        │ │      CHOCH!
       │ │              │ │      (close < internal low)
   \   │ │   /   \      │ │      /
    \  │ │  /     \     │ │     /
     \ │ │ /       \    │ │    /
      \│ │/         \   │ │   /
       └─┘           \  │ │  /
        ▲             \ │ │ /
        │              \│ │/
    Entry (B1)          └─┘
                         ↑
                    Internal LOW
```

## Configuration

```yaml
trailing_sl:
  choch_exit:
    # Enable/disable CHOCH exit strategy
    enabled: true
    
    # Timeframe for candle analysis
    timeframe: "5m"
    
    # Number of candles to fetch for BOS chain analysis
    candle_lookback: 250
    
    # Minimum profit multiple before CHOCH exit is active
    # 0 = always active (exit on any CHOCH)
    # 1.0 = only active after 1x SL distance profit
    min_profit_multiple: 0
```

### Configuration Parameters

| Parameter | Description | Default |
|-----------|-------------|---------|
| `enabled` | Enable/disable CHOCH exit | true |
| `timeframe` | Candle timeframe for analysis | "5m" |
| `candle_lookback` | Number of candles to fetch | 250 |
| `min_profit_multiple` | Minimum profit before CHOCH exit activates | 0 |

## Integration with Other Features

The CHOCH exit strategy is the primary exit mechanism, integrated with:

1. **Partial Profit** - Checked first, takes partial profits at configured levels
2. **Max TP Payout** - Closes position at maximum profit threshold
3. **Breakeven** - Moves SL to entry at configured profit level
4. **CHOCH Exit** - Primary exit strategy based on structure change

### Priority Order

```text
1. Partial Profit (if enabled and conditions met)
2. Max TP Payout (close position at max profit)
3. Breakeven (move SL to entry)
4. CHOCH Exit (if enabled and CHOCH detected)
```

Note: Swing-based trailing SL has been removed. CHOCH exit is now the primary exit strategy.

## How Entry Candle is Determined

The algorithm needs to know where the trade started to build the BOS chain:

1. **Primary**: Fetch trade entry info from Redis (stored when trade was placed)
   - Uses `trade.CreatedAt` as entry time
   - Uses `trade.Entry` as entry price

2. **Fallback**: If Redis data not available
   - Uses position's average price as entry price
   - Estimates entry time as 50 candles back

## BOS Chain Building

The BOS chain is built using the same logic as the watchlist CHOCH detection:

1. Start from entry candle (first BOS)
2. Find candles that CLOSE beyond the current BOS extreme
3. Extend each BOS to its extreme (highest high for bullish, lowest low for bearish)
4. Continue until current candle

### BOS Extension Logic

```text
For SHORT (bearish BOS chain):
- BOS = candle CLOSES below current BOS low
- Extend: keep going while candles CLOSE below extended low
- Track the lowest low reached

For LONG (bullish BOS chain):
- BOS = candle CLOSES above current BOS high
- Extend: keep going while candles CLOSE above extended high
- Track the highest high reached
```

## Exit Conditions

### CHOCH Exit Triggered When:

1. At least 2 BOS exist in the chain
2. At least 2 candles exist between the last two BOS (to find internal level)
3. A candle AFTER the last BOS CLOSES beyond the internal level:
   - SHORT: close > internal high
   - LONG: close < internal low

### CHOCH Exit NOT Triggered When:

1. Less than 2 BOS in the chain (structure not established)
2. No candles between BOS (cannot determine internal level)
3. No candle has closed beyond the internal level
4. Position profit is below `min_profit_multiple` (if configured)

## Logging

The CHOCH exit calculator provides detailed logging:

```text
DEBUG: Starting CHOCH exit check
DEBUG: Found BOS pair for CHOCH check
DEBUG: Found internal HIGH/LOW between BOS
INFO:  🚨 CHOCH EXIT SIGNAL: [side] position - candle closed [above/below] internal [high/low]
INFO:  ✅ Position closed due to CHOCH - structure changed
```

## Related Documentation

- [CHOCH Algorithm (Watchlist)](./choch.md) - Entry detection using same market structure logic
- [Order Manager](../services/order-manager.md) - Full order management documentation
