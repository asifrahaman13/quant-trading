# Volume Profile Based Stop Loss

## Overview

This document describes the Volume Profile-based Stop Loss system that replaces zone-based SL with institutional volume-aware SL placement. Instead of placing SL at pattern zone edges, we identify the High Volume Node (HVN) that contains the entry zone and place SL beyond that HVN.

## Rationale

- **Zone-based SL** (current): Places SL at pattern boundaries (FVG edge, OB edge, etc.)
- **Volume Profile SL** (proposed): Places SL beyond the HVN where institutional volume accumulated

Volume Profile SL is superior because:
1. HVNs represent areas of significant institutional activity
2. Price is more likely to respect HVN boundaries than arbitrary pattern edges
3. Provides a more logical invalidation level based on actual market participation

## Algorithm

### Step 1: Build Volume Profile

For each entry signal, build a Volume Profile from:
- **Start**: The highest point of the latest BOS (from watchlist data)
- **End**: The current/latest candle
- **Timeframe**: Execution timeframe (LTFTimeframe, e.g., "1m")

```
Volume Profile Range:
┌─────────────────────────────────────┐
│  Latest BOS High ────────────────── │ ← Start
│         │                           │
│         │  [Volume Profile Built]   │
│         │                           │
│         ▼                           │
│  Current Candle ─────────────────── │ ← End
└─────────────────────────────────────┘
```

### Step 2: Find HVN Containing Entry Zone

For each pattern type, identify which HVN contains the entry zone:

| Pattern | Zone to Match | Match Logic |
|---------|---------------|-------------|
| **FVG** | `GapTop` | Find HVN where `HVN.Low <= GapTop <= HVN.High` |
| **Order Block** | `OB.High` (long) / `OB.Low` (short) | Find HVN containing the OB edge |
| **Volume Rejection** | `RejectionCandle.High/Low` | Find HVN containing rejection wick |
| **CHOCH** | `SwingPoint` | Find HVN containing the protected swing |
| **Volume Profile** | `BrokenHVN` | Already has HVN, use next HVN beyond |

### Step 3: Calculate Stop Loss

Once the containing HVN is identified:

| Direction | Stop Loss Placement |
|-----------|---------------------|
| **Long** | `ContainingHVN.Low - buffer` (below the HVN) |
| **Short** | `ContainingHVN.High + buffer` (above the HVN) |

If no HVN contains the entry zone, fall back to the nearest HVN:
- **Long**: Use the HVN with highest price below entry
- **Short**: Use the HVN with lowest price above entry

### Step 4: Fallback Logic

If no suitable HVN is found:
1. Use VAL (Value Area Low) for longs
2. Use VAH (Value Area High) for shorts
3. If still no valid level, fall back to original zone-based SL

## Visual Example (Short Entry)

```
Price
  │
  │  ┌─────────────────┐
  │  │   HVN 3         │ ← SL placed here (above HVN containing entry)
  │  │   (High Volume) │
  │  └─────────────────┘
  │          ↑
  │          │ SL = HVN3.High + buffer
  │          │
  │  ┌─────────────────┐
  │  │   HVN 2         │ ← Entry zone (FVG/OB) is within this HVN
  │  │   (High Volume) │
  │  │   ┌───────────┐ │
  │  │   │  FVG Zone │ │ ← Entry
  │  │   └───────────┘ │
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
  │  │   HVN 2         │ ← Entry zone (FVG/OB) is within this HVN
  │  │   (High Volume) │
  │  │   ┌───────────┐ │
  │  │   │  FVG Zone │ │ ← Entry
  │  │   └───────────┘ │
  │  └─────────────────┘
  │          │
  │          │ SL = HVN2.Low - buffer
  │          ↓
  │  ┌─────────────────┐
  │  │   HVN 1         │ ← SL placed here (below HVN containing entry)
  │  │   (High Volume) │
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
│  1. Receive entry signal (FVG/OB/VR/CHOCH)                      │
│                    │                                             │
│                    ▼                                             │
│  2. Get watchlist data (includes latest BOS)                    │
│                    │                                             │
│                    ▼                                             │
│  3. Fetch LTF candles (from BOS high to current)                │
│                    │                                             │
│                    ▼                                             │
│  4. Build Volume Profile                                         │
│     - Calculate HVNs, POC, VAH, VAL                             │
│                    │                                             │
│                    ▼                                             │
│  5. Find HVN containing entry zone                              │
│                    │                                             │
│                    ▼                                             │
│  6. Calculate SL based on HVN boundary                          │
│                    │                                             │
│                    ▼                                             │
│  7. Save Volume Profile to Redis (for frontend display)         │
│     Key: execution_vp:{symbol}                                  │
│                    │                                             │
│                    ▼                                             │
│  8. Execute trade with VP-based SL                              │
│                                                                  │
└─────────────────────────────────────────────────────────────────┘
```

## Redis Data Structure

### New Key: `execution_vp:{symbol}`

```json
{
  "symbol": "BTCUSDT",
  "timeframe": "1m",
  "start_idx": 0,
  "end_idx": 150,
  "start_time": "2024-04-11T10:00:00Z",
  "end_time": "2024-04-11T12:30:00Z",
  "poc": 65432.50,
  "vah": 65890.00,
  "val": 64980.00,
  "hvns": [
    {
      "price": 65200.00,
      "low": 65100.00,
      "high": 65300.00,
      "volume": 1250000,
      "volume_pct": 0.15,
      "level_count": 4
    },
    {
      "price": 65600.00,
      "low": 65500.00,
      "high": 65700.00,
      "volume": 980000,
      "volume_pct": 0.12,
      "level_count": 3
    }
  ],
  "price_levels": [...],
  "total_volume": 8500000,
  "bos_high": 65890.00,
  "entry_hvn_idx": 1,
  "sl_hvn_idx": 0,
  "calculated_sl": 65100.00,
  "original_sl": 65250.00,
  "sl_source": "hvn_boundary",
  "timestamp": "2024-04-11T12:30:00Z"
}
```

## Frontend Display

The frontend will display this execution Volume Profile on the chart:
1. Horizontal histogram showing volume at each price level
2. HVNs highlighted with distinct color
3. POC line (highest volume level)
4. VAH/VAL lines (value area boundaries)
5. Entry HVN highlighted
6. SL HVN highlighted with SL line

## Configuration

New config fields in `service_execution.yaml`:

```yaml
execution:
  # Volume Profile SL settings
  vp_sl_enabled: true              # Enable VP-based SL (default: true)
  vp_sl_num_levels: 50             # Number of price levels for VP calculation
  vp_sl_hvn_min_volume_pct: 0.02   # Min volume % for HVN detection (2%)
  vp_sl_min_node_levels: 2         # Min consecutive levels to form HVN
  vp_sl_buffer_pct: 0.001          # Buffer beyond HVN boundary (0.1%)
  vp_sl_fallback_to_zone: true     # Fall back to zone SL if no HVN found
```

## Implementation Files

| File | Changes |
|------|---------|
| `internal/services/execution/service.go` | Add VP calculation before trade execution |
| `internal/services/execution/trade_sl_tp.go` | New `calculateVolumeProfileSL()` function |
| `internal/core/volumeprofile.go` | Add `FindHVNContainingPrice()` helper |
| `internal/models/cache.go` | Add `ExecutionVolumeProfileData` struct |
| `internal/config/config.go` | Add VP SL config fields |
| `server/static/js/chart/overlays/executionvp.js` | New overlay for execution VP display |

## Edge Cases

1. **No HVNs found**: Fall back to VAL/VAH, then to zone-based SL
2. **Entry zone spans multiple HVNs**: Use the HVN with highest volume
3. **Entry zone outside all HVNs**: Use nearest HVN in the correct direction
4. **Insufficient candles for VP**: Fall back to zone-based SL
5. **BOS data missing**: Cannot build VP, fall back to zone-based SL

## Comparison: Before vs After

| Aspect | Zone-Based SL (Before) | VP-Based SL (After) |
|--------|------------------------|---------------------|
| SL Logic | Pattern edge (FVG bottom, OB edge) | HVN boundary |
| Basis | Technical pattern | Institutional volume |
| Adaptability | Fixed to pattern | Adapts to market structure |
| Invalidation | Pattern broken | Volume support/resistance broken |
| Risk | May be too tight | Based on actual S/R |
