# Execution Service (LTF Timeframe)

**Purpose**: Execute precise SMC entries using LTF CHOCH detection after HTF CHOCH confirmation.

---

## Entry Logic: CHOCH-Based Entry

The Execution Service uses a **CHOCH-based entry strategy**:

1. **Wait for HTF CHOCH**: Watchlist Service detects CHOCH on HTF (e.g., 5m)
2. **Start from HTF CHOCH break**: Use the CHOCH break candle timestamp as starting point
3. **Detect LTF CHOCH**: Build BOS chain on LTF in the **opposite direction** of HTF bias
4. **Enter on LTF CHOCH**: When LTF CHOCH confirms, enter in the direction of HTF bias

### Flow

```text
HTF Watchlist CHOCH (Bullish) 
    → Execution starts from CHOCH break candle
    → Build BEARISH BOS chain on LTF (lower lows)
    → Detect BULLISH CHOCH on LTF (break above internal high)
    → Enter LONG
```

---

## CHOCH Detection Algorithm

The Execution Service uses the same **Structure Break algorithm** as the Watchlist Service, but with different parameters optimized for LTF.

### Algorithm Steps

```text
1. Get HTF CHOCH break timestamp from Watchlist data (POIZone.EndTimestamp)
2. Fetch LTF candles (default: 100 candles)
3. Find the LTF candle at/after the HTF CHOCH break timestamp
4. From that candle, find the EXTREME point:
   - For Bullish HTF: Find HIGHEST point → start bearish BOS chain
   - For Bearish HTF: Find LOWEST point → start bullish BOS chain
5. Build BOS chain:
   - Find candles that CLOSE beyond the current level
   - Extend while making new extremes
   - Validate each BOS is a valid swing (using choch_swing_lookback)
6. Calculate internal levels between consecutive BOS pairs
7. Detect CHOCH when candle CLOSES beyond internal level
8. Enter trade on CHOCH confirmation
```

### BOS Chain Building

```text
For Bullish HTF (looking for Bullish CHOCH on LTF):
- B1 = Highest point (the HIGH)
- Find candles that CLOSE below B1's HIGH → B2
- Extend B2 while making lower lows
- Validate B2 is a valid swing low (lookback = 3)
- Continue building chain: B2 → B3 → ...
- Internal HIGH = highest point between last two BOS
- CHOCH = candle CLOSES above internal HIGH

For Bearish HTF (looking for Bearish CHOCH on LTF):
- B1 = Lowest point (the LOW)
- Find candles that CLOSE above B1's LOW → B2
- Extend B2 while making higher highs
- Validate B2 is a valid swing high (lookback = 3)
- Continue building chain: B2 → B3 → ...
- Internal LOW = lowest point between last two BOS
- CHOCH = candle CLOSES below internal LOW
```

---

## Stop Loss Calculation

Stop Loss is placed at the **protected swing** - the extreme of the last BOS candle:

```text
For Long Entry (Bullish CHOCH):
- SL = Low of the last BOS candle (the swing low that was broken)
- SL with buffer = SL × (1 - sl_buffer_percent)

For Short Entry (Bearish CHOCH):
- SL = High of the last BOS candle (the swing high that was broken)
- SL with buffer = SL × (1 + sl_buffer_percent)
```

---

## Take Profit Calculation

Take Profit uses a priority system:

1. **HTF Liquidation Zone** (if `use_watchlist_tp: true`):
   - Long: Use `liquidity_swing_high` from watchlist
   - Short: Use `liquidity_swing_low` from watchlist

2. **Default R:R Multiple** (fallback):
   - TP = Entry ± (SL distance × `default_tp_risk_reward_multiple`)
   - Default multiple: 3.0

---

## Configuration

### service_execution.yaml

```yaml
strategy:
  watcher:
    enabled: true
    execution_enabled: true  # Set to false for dry run
    
    # LTF settings for CHOCH detection
    ltf_timeframe: "5m"
    ltf_candles: 100
    
    # CHOCH detection settings
    choch_swing_lookback: 3      # Swing lookback for BOS validation
    choch_max_age_candles: 50    # Max age of CHOCH to be valid
    
    # Order execution
    order_type: "market"
    leverage: 10
    
    # SL/TP
    sl_buffer_percent: 0.1
    use_watchlist_tp: true
    default_tp_risk_reward_multiple: 3.0
```

### Environment Variables

```bash
# .env
TRADE_AMOUNT_USDT=90
TRADE_AMOUNT_PERCENT=98
MAX_OPEN_POSITIONS=1
```

---

## Risk Management

### Position Limits

- `MAX_OPEN_POSITIONS`: Maximum concurrent positions (from .env)
- Checked before each trade execution

### Trade Validation

Before executing a trade, the service validates:

1. **Risk/Reward Ratio**: Must meet `min_risk_reward_ratio`
2. **SL Distance**: Must be within `min_sl_distance_pct` and `max_sl_distance_pct`
3. **TP Distance**: Must be within `max_tp_distance_pct`
4. **Position Limits**: Must not exceed `MAX_OPEN_POSITIONS`

### Trade Cooldown

Optional cooldown between trades on the same symbol:

```yaml
trade_cooldown_enabled: true
trade_cooldown_minutes: 5
```

---

## Redis Data

The Execution Service publishes CHOCH data to Redis for frontend visualization:

### Key: `execution:{symbol}`

```json
{
  "symbol": "BTCUSDT",
  "htf_direction": "bullish",
  "has_choch": true,
  "choch_direction": "bullish",
  "bos_levels": [
    {"index": 45, "price": 65000, "bos_price": 64800, "timestamp": 1710000000},
    {"index": 52, "price": 64800, "bos_price": 64500, "timestamp": 1710003600}
  ],
  "internal_levels": [
    {"price": 64900, "index": 48, "timestamp": 1710001800, "from_bos": 0, "to_bos": 1}
  ],
  "protected_swing": 64500,
  "choch_break_price": 64950,
  "choch_break_idx": 58,
  "updated_at": "2024-03-14T12:00:00Z"
}
```

---

## Order Execution

### Market Order

```go
// Convert direction to side
side := "buy"
if direction == "short" || direction == "bearish" {
    side = "sell"
}

// For market orders, price is 0
orderResp, err := s.api.PlaceOrder(ctx, symbol, 0, side, orderType, quantity, sl, tp, leverage)
```

### Limit Order

```go
// For limit orders, use entry price
orderResp, err := s.api.PlaceOrder(ctx, symbol, entry, side, orderType, quantity, sl, tp, leverage)
```

---

## Frontend Visualization

The Execution Service data can be visualized on the chart page:

- **URL**: `http://localhost:3000/chart?symbol=BTCUSDT`
- **Button**: "Execution" toggle
- **Displays**:
  - BOS levels (B1, B2, B3, ...)
  - Internal levels
  - CHOCH entry point
  - Protected swing (SL level)

---

## Related Documentation

- [CHOCH Algorithm](../algorithms/choch.md)
- [BOS Algorithm](../algorithms/bos.md)
- [Watchlist Service](./watchlist.md)
- [Entry, SL, TP](../trading/entry-sl-tp.md)
- [Risk Management](../trading/risk-management.md)
