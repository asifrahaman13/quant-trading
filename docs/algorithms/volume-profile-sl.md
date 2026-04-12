# Volume Profile Based Stop Loss

## Overview

This document describes the Volume Profile-based Stop Loss system that replaces zone-based SL with institutional volume-aware SL placement. Instead of placing SL at pattern zone edges, we identify the High Volume Node (HVN) closest to the entry and place SL beyond that HVN.

## Rationale

- **Zone-based SL** (legacy): Places SL at pattern boundaries (FVG edge, OB edge, etc.)
- **Volume Profile SL** (current): Places SL beyond the HVN where institutional volume accumulated

Volume Profile SL is superior because:
1. HVNs represent areas of significant institutional activity
2. Price is more likely to respect HVN boundaries than arbitrary pattern edges
3. Provides a more logical invalidation level based on actual market participation

## Algorithm

### Step 1: Build Volume Profile

For each entry signal, build a Volume Profile from:
- **Start**: The latest BOS timestamp from watchlist data
- **End**: The current/latest candle
- **Timeframe**: Execution timeframe (LTFTimeframe, e.g., "5m")
- **Granularity**: 500 price levels (configurable via `vp_sl_num_levels`)

```
Volume Profile Range:
┌─────────────────────────────────────┐
│  Latest Watchlist BOS ───────────── │ ← Start (from BOS chain)
│         │                           │
│         │  [Volume Profile Built]   │
│         │                           │
│         ▼                           │
│  Current Candle ─────────────────── │ ← End
└─────────────────────────────────────┘
```

### Step 2: Find HVN for SL Placement

The algorithm finds the appropriate HVN based on trade direction:

**For Short Entries:**
1. Find HVN above entry price
2. If no HVN above, use the highest HVN
3. SL = HVN.High + buffer

**For Long Entries:**
1. Find HVN below entry price
2. If no HVN below, use the lowest HVN
3. SL = HVN.Low - buffer

### Step 3: Calculate Stop Loss

| Direction | Stop Loss Placement |
|-----------|---------------------|
| **Long** | `HVN.Low - buffer` (below the HVN) |
| **Short** | `HVN.High + buffer` (above the HVN) |

**Buffer**: Configurable via `vp_sl_buffer_pct` (default: 0.1%)

### Step 4: No Fallback

If no suitable HVN is found, the trade is **rejected**. There is no fallback to zone-based SL. This ensures all trades have proper volume-based invalidation levels.

## Visual Example (Short Entry)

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
  │  │   Entry Price     │ ← Short entry
  │  └───────────────────┘
  │
  │  ┌─────────────────┐
  │  │   HVN 2         │
  │  │   (High Volume) │
  │  └─────────────────┘
  │
  │  ┌─────────────────┐
  │  │   HVN 1         │
  │  │   (High Volume) │
  │  └─────────────────┘
  │
  ▼
```

## Visual Example (Long Entry)

```
Price
  │
  │  ┌─────────────────┐
  │  │   HVN 3         │
  │  │   (High Volume) │
  │  └─────────────────┘
  │
  │  ┌─────────────────┐
  │  │   HVN 2         │
  │  │   (High Volume) │
  │  └─────────────────┘
  │
  │  ┌───────────────────┐
  │  │   Entry Price     │ ← Long entry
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

## Data Flow

```
┌─────────────────────────────────────────────────────────────────┐
│                     EXECUTION SERVICE                            │
├─────────────────────────────────────────────────────────────────┤
│                                                                  │
│  1. Receive entry signal (FVG/OB/VR/CHOCH/VP)                   │
│                    │                                             │
│                    ▼                                             │
│  2. Get watchlist data (includes BOS chain with timestamps)     │
│                    │                                             │
│                    ▼                                             │
│  3. Get latest BOS timestamp from watchlist                     │
│                    │                                             │
│                    ▼                                             │
│  4. Fetch LTF candles (from BOS timestamp to current)           │
│                    │                                             │
│                    ▼                                             │
│  5. Build Volume Profile (500 levels)                           │
│     - Calculate HVNs, POC, VAH, VAL                             │
│                    │                                             │
│                    ▼                                             │
│  6. Find HVN above/below entry price                            │
│                    │                                             │
│                    ▼                                             │
│  7. Calculate SL based on HVN boundary + buffer                 │
│                    │                                             │
│                    ▼                                             │
│  8. Save Volume Profile to Redis (for frontend display)         │
│     Key: execution_vp:{symbol}                                  │
│                    │                                             │
│                    ▼                                             │
│  9. Execute trade with VP-based SL                              │
│                                                                  │
└─────────────────────────────────────────────────────────────────┘
```

## Redis Data Structure

### Key: `quant_go:coindcx:execution_vp:{SYMBOL}`

```json
{
  "symbol": "PENGUUSDT",
  "timeframe": "5m",
  "direction": "short",
  "entry_price": 0.006935,
  "stop_loss": 0.007012,
  "sl_source": "hvn_above",
  "start_idx": 396,
  "end_idx": 499,
  "start_time": "2026-04-12T01:15:00+05:30",
  "end_time": "2026-04-12T09:50:00+05:30",
  "bos_high": 0.007336,
  "bos_low": 0.006046,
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
    },
    {
      "price": 0.006977,
      "low": 0.006951,
      "high": 0.007004,
      "volume": 594121512.41,
      "volume_pct": 0.1699,
      "level_count": 35
    },
    {
      "price": 0.007129,
      "low": 0.007109,
      "high": 0.007149,
      "volume": 321123525.09,
      "volume_pct": 0.0918,
      "level_count": 27
    }
  ],
  "price_levels": [
    {
      "price": 0.006601,
      "volume": 3696004.09,
      "volume_pct": 0.000287
    }
  ],
  "updated_at": "2026-04-12T09:50:00+05:30"
}
```

### Key Fields

| Field | Description |
|-------|-------------|
| `sl_source` | How SL was determined: `hvn_above`, `hvn_below`, `vah`, `val` |
| `poc` | Point of Control (highest volume price level) |
| `vah` | Value Area High (70% of volume above this) |
| `val` | Value Area Low (70% of volume below this) |
| `hvns` | High Volume Nodes (clusters of high volume) |
| `bos_high/bos_low` | BOS range used for VP calculation |

## Frontend Display

The frontend displays the execution Volume Profile on the chart:

1. **Horizontal histogram** showing volume at each price level
2. **HVNs highlighted** with distinct color (blue)
3. **POC line** (highest volume level) in yellow
4. **VAH/VAL lines** (value area boundaries)
5. **SL level** highlighted

### Toggle Button

- **Button**: "VP SL" in the chart controls
- **URL**: `http://localhost:3000/chart?symbol=PENGUUSDT`

## Configuration

Config fields in `service_execution.yaml`:

```yaml
risk_management:
  # Volume Profile SL settings
  vp_sl_enabled: true              # Enable VP-based SL (default: true)
  vp_sl_num_levels: 500            # Number of price levels for VP calculation
  vp_sl_hvn_min_volume_pct: 0.015  # Min volume % for HVN detection (1.5%)
  vp_sl_min_node_levels: 2         # Min consecutive levels to form HVN
  vp_sl_buffer_pct: 0.001          # Buffer beyond HVN boundary (0.1%)
  
  # General SL buffer (applied after VP SL calculation)
  sl_buffer_percent: 0.002         # 0.2% buffer on all SLs
```

## Implementation Files

| File | Purpose |
|------|---------|
| `internal/services/execution/trade_sl_tp.go` | `calculateVolumeProfileSL()` function |
| `internal/services/execution/service.go` | `getBOSRangeFromWatchlist()` helper |
| `internal/core/volumeprofile.go` | `CalculateVPBasedSL()`, `FindHVNAbovePrice()`, `FindHVNBelowPrice()` |
| `internal/models/cache.go` | `ExecutionVolumeProfileData` struct |
| `internal/config/config.go` | VP SL config fields |
| `server/static/js/chart/overlays/executionvp.js` | Frontend overlay for VP display |

## HVN Selection Logic

### For Short Trades

```go
// 1. Try to find HVN above entry price
hvn := FindHVNAbovePrice(hvns, entryPrice)
if hvn != nil {
    sl = hvn.High * (1 + bufferPct)
    return sl, "hvn_above"
}

// 2. If no HVN above, use the highest HVN
highestHVN := findHighestHVN(hvns)
if highestHVN != nil {
    sl = highestHVN.High * (1 + bufferPct)
    return sl, "hvn_above"
}

// 3. Fallback to VAH
sl = vah * (1 + bufferPct)
return sl, "vah"
```

### For Long Trades

```go
// 1. Try to find HVN below entry price
hvn := FindHVNBelowPrice(hvns, entryPrice)
if hvn != nil {
    sl = hvn.Low * (1 - bufferPct)
    return sl, "hvn_below"
}

// 2. If no HVN below, use the lowest HVN
lowestHVN := findLowestHVN(hvns)
if lowestHVN != nil {
    sl = lowestHVN.Low * (1 - bufferPct)
    return sl, "hvn_below"
}

// 3. Fallback to VAL
sl = val * (1 - bufferPct)
return sl, "val"
```

## Edge Cases

1. **No HVNs found**: Trade is rejected (no fallback to zone-based SL)
2. **Entry price outside all HVNs**: Use the closest HVN in the correct direction
3. **Insufficient candles for VP**: Trade is rejected
4. **BOS data missing**: Trade is rejected

## Comparison: Before vs After

| Aspect | Zone-Based SL (Before) | VP-Based SL (After) |
|--------|------------------------|---------------------|
| SL Logic | Pattern edge (FVG bottom, OB edge) | HVN boundary |
| Basis | Technical pattern | Institutional volume |
| Adaptability | Fixed to pattern | Adapts to market structure |
| Invalidation | Pattern broken | Volume support/resistance broken |
| Risk | May be too tight | Based on actual S/R |
| Fallback | N/A | No fallback - trade rejected |

## Related Documentation

- [Volume Profile Algorithm](./volume-profile.md)
- [Execution Service](../services/execution.md)
- [Risk Management](../trading/risk-management.md)
- [Redis Data Samples](../guides/redis-data-samples.md)
