# Execution Service (LTF Timeframe)

**Purpose**: Execute precise entries using LTF CHOCH detection after HTF CHOCH confirmation, with Volume Profile-based Stop Loss calculation.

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
    → Calculate VP-based SL
    → Enter LONG
```

---

## Entry Types

The Execution Service supports different entry types based on watchlist pattern:

| Entry Type | Description | Patterns |
|------------|-------------|----------|
| `direct_entry` | Enter immediately without LTF confirmation | FVG, Volume Rejection, Liquidity Sweep |
| `price_reached` | Wait until current price enters watchlist POI zone, then enter immediately (no LTF confirmation) | CHOCH patterns + Volume Profile (when configured) |
| `entry_on_choch` | Wait for LTF CHOCH confirmation | Structure Break, Volume Profile |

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
7. Validate internal levels:
   - Retracement check: Must retrace 50% into previous BOS-to-Internal range
   - Structure check: Later internal breaking earlier invalidates the earlier
8. Find the LAST VALID internal level
9. Detect CHOCH when candle CLOSES beyond the valid internal level
10. Calculate VP-based SL
11. Enter trade on CHOCH confirmation
```

---

## Stop Loss Calculation

### Volume Profile-Based SL (Primary)

The Execution Service calculates Stop Loss using Volume Profile analysis:

1. **Build Volume Profile** from the latest watchlist BOS to current candle
2. **Identify High Volume Nodes (HVNs)** - areas with concentrated volume
3. **Find the HVN** that contains or is closest to the entry zone
4. **Set SL** above/below the HVN boundary

```text
For Short Entry:
- Find HVN above entry price
- SL = HVN High + buffer (0.1%)

For Long Entry:
- Find HVN below entry price
- SL = HVN Low - buffer (0.1%)
```

### SL Source Priority

| Source | Description |
|--------|-------------|
| `hvn_above` | SL set above the nearest HVN (for shorts) |
| `hvn_below` | SL set below the nearest HVN (for longs) |
| `vah` | SL set at Value Area High (fallback for shorts) |
| `val` | SL set at Value Area Low (fallback for longs) |

### Configuration

```yaml
risk_management:
  # VP-based SL settings
  vp_sl_enabled: true
  vp_sl_num_levels: 500        # Price levels for VP calculation
  vp_sl_hvn_min_volume_pct: 0.015  # Min volume % for HVN
  vp_sl_min_node_levels: 2     # Min consecutive levels for node
  vp_sl_buffer_pct: 0.001      # Buffer above/below HVN (0.1%)
  
  # General SL buffer
  sl_buffer_percent: 0.002     # 0.2% buffer on all SLs
```

### VP SL Data Published to Redis

The execution service publishes VP data for frontend visualization:

**Key:** `quant_go:coindcx:execution_vp:{SYMBOL}`

```json
{
  "symbol": "PENGUUSDT",
  "direction": "short",
  "entry_price": 0.006935,
  "stop_loss": 0.007012,
  "sl_source": "hvn_above",
  "poc": 0.006971,
  "vah": 0.007132,
  "val": 0.006601,
  "hvns": [
    {
      "price": 0.006649,
      "low": 0.006622,
      "high": 0.006676,
      "volume": 600914303.57,
      "volume_pct": 0.1719,
      "level_count": 36
    }
  ],
  "start_time": "2026-04-12T01:15:00+05:30",
  "end_time": "2026-04-12T09:50:00+05:30"
}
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

## Position Sizing

Position size is calculated based on risk management rules:

```text
1. Calculate SL distance percentage
2. If SL distance > max_risk_pct:
   - Scale down position to limit max loss to max_risk_pct
3. Apply max_position_pct cap
4. Calculate final quantity
```

### Configuration

```yaml
risk_management:
  max_risk_pct: 1.0           # Max 1% risk per trade
  max_position_pct: 0.95      # Max 95% of account per position
```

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
    choch_swing_lookback: 3              # Swing lookback for BOS validation
    choch_internal_retracement_pct: 0.5  # Min retracement % for valid internal (50%)
    choch_max_age_candles: 50            # Max age of CHOCH to be valid
    
    # Order execution
    order_type: "market"
    leverage: 10
    
    # SL/TP
    sl_buffer_percent: 0.002             # 0.2% buffer
    use_watchlist_tp: true
    default_tp_risk_reward_multiple: 3.0
    
    # VP-based SL
    vp_sl_enabled: true
    vp_sl_num_levels: 500
    vp_sl_hvn_min_volume_pct: 0.015
    vp_sl_min_node_levels: 2
    vp_sl_buffer_pct: 0.001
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
3. **TP Distance**: Capped at `max(max_tp_multiplier × SL, max_tp_raw_pct)`
4. **Position Limits**: Must not exceed `MAX_OPEN_POSITIONS`
5. **VP-based SL**: Must find valid HVN for SL placement (no fallback)

### Trade Cooldown

Optional cooldown between trades on the same symbol:

```yaml
trade_cooldown_enabled: true
trade_cooldown_minutes: 5
```

---

## Redis Data

The Execution Service publishes CHOCH data to Redis for frontend visualization:

### Key: `quant_go:coindcx:execution:{SYMBOL}`

```json
{
  "symbol": "BTCUSDT",
  "htf_direction": "bullish",
  "has_choch": true,
  "choch_direction": "bullish",
  "bos_levels": [
    {
      "index": 45,
      "price": 65000,
      "bos_price": 64800,
      "timestamp": 1710000000,
      "is_valid": true,
      "invalidated_by": -1
    }
  ],
  "internal_levels": [
    {
      "price": 64900,
      "index": 48,
      "timestamp": 1710001800,
      "from_bos": 0,
      "to_bos": 1,
      "is_valid": true,
      "retracement_pct": 0.65,
      "invalid_reason": "",
      "invalidated_by": -1
    }
  ],
  "protected_swing": 64500,
  "choch_break_price": 64950,
  "choch_break_idx": 58,
  "updated_at": "2026-04-12T12:00:00Z"
}
```

### Trade Data: `quant_go:coindcx:trade:{PAIR}`

```json
{
  "pair": "B-PENGU_USDT",
  "symbol": "PENGUUSDT",
  "exchange": "coindcx",
  "order_id": "04fc2aae-a25c-4c9a-a8a8-6e0f29bd6baf",
  "side": "short",
  "direction": "short",
  "entry": 0.0069356,
  "quantity": 14067.487163235503,
  "original_sl": 0.007012025019999999,
  "original_tp": 0.005711,
  "original_sl_distance_pct": 1.1019236980217835,
  "entry_zone_type": "ltf_choch",
  "confirmation_type": "watchlist_fvg",
  "created_at": "2026-04-12T01:47:46.854037567Z"
}
```

---

## Frontend Visualization

The Execution Service data can be visualized on the chart page:

- **URL**: `http://localhost:3000/chart?symbol=BTCUSDT`
- **Buttons**: 
  - "Execution" toggle - Shows LTF CHOCH data
  - "VP SL" toggle - Shows Volume Profile used for SL calculation

### Displays

- BOS levels (B1, B2, B3, ...) - valid in amber, invalid in gray
- Internal levels (I1, I2, ...) - valid in pink, invalid in gray
- CHOCH entry point
- Protected swing (SL level)
- Volume Profile histogram with HVNs highlighted

### Color Coding

| Element | Valid | Invalid |
|---------|-------|---------|
| BOS | Amber (#f59e0b) | Gray (#6b7280) |
| Internal | Pink (#ec4899) | Gray (#6b7280) |
| HVN | Blue (#3b82f6) | - |
| POC | Yellow (#eab308) | - |

---

## Related Documentation

- [CHOCH Algorithm](../algorithms/choch.md)
- [BOS Algorithm](../algorithms/bos.md)
- [Volume Profile SL Algorithm](../algorithms/volume-profile-sl.md)
- [Watchlist Service](./watchlist.md)
- [Entry, SL, TP](../trading/entry-sl-tp.md)
- [Risk Management](../trading/risk-management.md)
- [Redis Data Samples](../guides/redis-data-samples.md)
