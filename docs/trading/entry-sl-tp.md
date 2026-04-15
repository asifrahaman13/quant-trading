# Entry, Stop Loss, and Take Profit

## Overview

The system uses **market orders** for immediate entry with **Volume Profile-based stop losses** placed at High Volume Node (HVN) boundaries and **take profits** at HTF liquidity targets. This ensures:

1. **Optimal Entry**: Enter based on LTF CHOCH confirmation or direct entry patterns
2. **Institutional Protection**: SL is behind HVN boundaries where real volume accumulated
3. **Tight Risk**: Uses the nearest HVN, not arbitrary pattern edges
4. **No Fallbacks**: If no valid HVN is found, the trade is rejected

---

## Entry Types

The system supports two entry types based on pattern configuration:

| Entry Type | Description | Patterns |
|------------|-------------|----------|
| `direct_entry` | Enter immediately without LTF confirmation | FVG, Volume Rejection, Liquidity Sweep |
| `price_reached` | Wait until current price enters watchlist POI zone, then enter immediately (no LTF confirmation) | CHOCH patterns + Volume Profile (when configured) |
| `entry_on_choch` | Wait for LTF CHOCH confirmation | Structure Break, Volume Profile |

### Entry Price Calculation

| Entry Type | Direction | Entry Method |
|------------|-----------|--------------|
| **Direct Entry** | Long/Short | Market order at current price |
| **CHOCH Entry** | Long/Short | Market order on LTF CHOCH confirmation |

---

## Stop Loss Placement

### Volume Profile-Based SL (Primary)

All entry types use **Volume Profile-based Stop Loss** calculated from the latest watchlist BOS:

1. **Build Volume Profile** from latest BOS timestamp to current candle
2. **Identify High Volume Nodes (HVNs)** - areas with concentrated volume
3. **Find the HVN** above (for shorts) or below (for longs) the entry price
4. **Set SL** at the HVN boundary + buffer

### SL Rules by Direction

| Direction | SL Location | Formula |
|-----------|-------------|---------|
| **Long** | Below nearest HVN | `HVN.Low × (1 - buffer)` |
| **Short** | Above nearest HVN | `HVN.High × (1 + buffer)` |

### SL Source Priority

| Source | Description |
|--------|-------------|
| `hvn_above` | SL set above the nearest HVN (for shorts) |
| `hvn_below` | SL set below the nearest HVN (for longs) |
| `vah` | SL set at Value Area High (fallback for shorts) |
| `val` | SL set at Value Area Low (fallback for longs) |

### Stop Loss Buffer

Two buffers are applied:

```yaml
# configs/service_execution.yaml
risk_management:
  vp_sl_buffer_pct: 0.001    # 0.1% buffer beyond HVN boundary
  sl_buffer_percent: 0.002   # 0.2% general SL buffer
```

**Final SL Calculation:**
- **Long**: `SL = HVN.Low × (1 - vp_sl_buffer_pct) × (1 - sl_buffer_percent)`
- **Short**: `SL = HVN.High × (1 + vp_sl_buffer_pct) × (1 + sl_buffer_percent)`

---

## Visual Examples

### Short Trade - VP-Based SL

```
Price
  │
  │  ┌─────────────────┐
  │  │   HVN 3         │ ← SL placed here (above entry)
  │  │   (High Volume) │   SL = HVN3.High + buffer
  │  └─────────────────┘
  │          ↑
  │          │
  │  ┌───────────────────┐
  │  │   Entry Price     │ ← Short entry on CHOCH
  │  └───────────────────┘
  │
  │  ┌─────────────────┐
  │  │   HVN 2         │
  │  │   (High Volume) │
  │  └─────────────────┘
  │
  │  ┌─────────────────┐
  │  │   HVN 1         │ ← TP target (buy-side liquidity)
  │  │   (High Volume) │
  │  └─────────────────┘
  │
  ▼
```

### Long Trade - VP-Based SL

```
Price
  │
  │  ┌─────────────────┐
  │  │   HVN 3         │ ← TP target (sell-side liquidity)
  │  │   (High Volume) │
  │  └─────────────────┘
  │
  │  ┌─────────────────┐
  │  │   HVN 2         │
  │  │   (High Volume) │
  │  └─────────────────┘
  │
  │  ┌───────────────────┐
  │  │   Entry Price     │ ← Long entry on CHOCH
  │  └───────────────────┘
  │          │
  │          ↓
  │  ┌─────────────────┐
  │  │   HVN 1         │ ← SL placed here (below entry)
  │  │   (High Volume) │   SL = HVN1.Low - buffer
  │  └─────────────────┘
  │
  ▼
```

---

## Trade Rejection

If no valid HVN is found for SL placement, the trade is **rejected** (no fallbacks):

```go
// VP-based SL calculation
vpSLResult := calculateVolumeProfileSL(input)
if vpSLResult.StopLoss == 0 {
    log.Warn().Msg("No valid HVN found for SL - rejecting trade")
    return  // Trade rejected
}
```

---

## Take Profit Placement

Take profit is set at **HTF liquidity targets** (swing highs/lows from 4H timeframe):

| Direction | TP Target | Description |
|-----------|-----------|-------------|
| **Long** | Nearest swing HIGH above entry | Sell-side liquidity |
| **Short** | Nearest swing LOW below entry | Buy-side liquidity |

### TP Calculation Flow

```
1. Liquidation Service generates liquidity targets from 4H swing points
2. For LONG trades: TP = nearest swing HIGH above entry (sell-side liquidity)
3. For SHORT trades: TP = nearest swing LOW below entry (buy-side liquidity)
4. Validate R:R meets minimum threshold (default: 3.0)
5. If no valid target found and allow_no_liquidity_target=true:
   → Use default R:R multiple (default_tp_risk_reward_multiple: 3.0)
6. Otherwise skip trade
```

### TP Configuration

```yaml
# configs/service_execution.yaml
risk_management:
  min_risk_reward_ratio: 3.0              # Minimum R:R required
  max_tp_multiplier: 5.5                  # Max TP = 5.5× SL distance
  max_tp_raw_pct: 5.5                     # Max TP = 5.5% (whichever is higher)
  allow_no_liquidity_target: true         # Allow trades without HTF target
  default_tp_risk_reward_multiple: 3.0    # Default R:R when no target found
```

---

## Risk:Reward Validation

Trades are only executed if R:R meets the minimum threshold:

```go
riskReward = tpDistance / slDistance

if riskReward < minRiskRewardRatio {
    return skip  // Trade rejected: R:R too low
}
```

---

## Position Sizing

Position size is calculated based on risk management rules:

```
1. Calculate SL distance percentage
2. If SL distance > max_risk_pct:
   - Scale down position to limit max loss to max_risk_pct
3. Apply max_position_pct cap
4. Calculate final quantity
```

### Formula

```
Scale Factor = min(1, MAX_RISK_PCT / SL_DISTANCE_PCT)
Position Size = Account Equity × Scale Factor × max_position_pct
```

### Example

```
Account: $1,000
Max Risk: 1%
SL Distance: 2%

Scale Factor = min(1, 1/2) = 0.5
Position Size = $1,000 × 0.5 = $500

If stopped out: $500 × 2% = $10 loss (exactly 1% of equity)
```

---

## Configuration Summary

```yaml
# configs/service_execution.yaml
strategy:
  watcher:
    # Entry Settings
    order_type: "market"
    leverage: 10
    
    # LTF CHOCH Settings
    ltf_timeframe: "5m"
    ltf_candles: 100
    choch_swing_lookback: 3
    choch_internal_retracement_pct: 0.5

risk_management:
    # VP-based SL Settings
    vp_sl_enabled: true
    vp_sl_num_levels: 500
    vp_sl_hvn_min_volume_pct: 0.015
    vp_sl_min_node_levels: 2
    vp_sl_buffer_pct: 0.001
    
    # General SL Settings
    sl_buffer_percent: 0.002
    max_sl_distance_pct: 7.0
    min_sl_distance_pct: 0.2
    
    # Position Sizing
    max_risk_pct: 1.0
    max_position_pct: 0.95
    
    # TP Settings
    min_risk_reward_ratio: 3.0
    max_tp_multiplier: 5.5
    max_tp_raw_pct: 5.5
    allow_no_liquidity_target: true
    default_tp_risk_reward_multiple: 3.0
```

---

## Order Lifecycle

```
1. Pattern Detection
   └── Watchlist publishes pattern → Execution receives signal

2. Entry Confirmation
   ├── Direct Entry: Enter immediately
   └── CHOCH Entry: Wait for LTF CHOCH confirmation

3. VP-Based SL Calculation
   ├── Build Volume Profile from latest BOS
   ├── Find HVN above/below entry
   └── Set SL at HVN boundary + buffer

4. Validation
   ├── Valid HVN found for SL
   ├── Liquidity target found for TP
   ├── R:R meets minimum threshold
   └── Position size within limits

5. Order Execution
   ├── Market order at current price
   ├── SL order at VP-based level
   └── TP order at liquidity target

6. Position Management
   ├── Trailing SL (if enabled)
   ├── Partial TP (if configured)
   └── CHOCH exit monitoring
```

---

## Related Documentation

- [Volume Profile SL Algorithm](../algorithms/volume-profile-sl.md)
- [Risk Management](./risk-management.md)
- [Execution Service](../services/execution.md)
- [Order Manager](../services/order-manager.md)
- [CHOCH Algorithm](../algorithms/choch.md)
