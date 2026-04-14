# Redis Data Samples

This document provides sample data structures stored in Redis by each service. Understanding these structures helps with debugging, monitoring, and building integrations.

---

## Key Naming Convention

All services use a consistent key pattern:
```
{prefix}:{exchange}:{data_type}:{identifier}
```

- **prefix**: `quant_go` (configurable in `shared.yaml`)
- **exchange**: `coindcx` (lowercase exchange name)
- **data_type**: Service-specific (e.g., `direction`, `liquidation`, `watchlist`, `trade`, `execution_vp`)
- **identifier**: Usually the symbol (e.g., `BTCUSDT`) or position ID

---

## 1. Direction Service

**Key Pattern:** `quant_go:coindcx:direction:{SYMBOL}`

**Example Key:** `quant_go:coindcx:direction:BTCUSDT`

**Sample Data:**
```json
{
  "symbol": "BTCUSDT",
  "direction": "bearish",
  "timestamp": "2026-04-12T08:30:00Z",
  "timeframe": "4h",
  "candles_analyzed": 186,
  "raw_highs": [
    {"index": 45, "price": 68500.00},
    {"index": 78, "price": 69200.00},
    {"index": 112, "price": 67800.00},
    {"index": 156, "price": 66500.00}
  ],
  "raw_lows": [
    {"index": 32, "price": 64200.00},
    {"index": 67, "price": 65100.00},
    {"index": 98, "price": 63800.00},
    {"index": 145, "price": 62500.00}
  ],
  "filtered_highs": [
    {"index": 78, "price": 69200.00},
    {"index": 156, "price": 66500.00}
  ],
  "filtered_lows": [
    {"index": 98, "price": 63800.00},
    {"index": 145, "price": 62500.00}
  ],
  "last_candle": {
    "open": 65800.00,
    "high": 66100.00,
    "low": 65500.00,
    "close": 65700.00,
    "timestamp": "2026-04-12T08:00:00Z"
  },
  "htf_choch_result": {
    "has_choch": true,
    "previous_direction": "bullish",
    "new_direction": "bearish",
    "extreme_swing_point": {"index": 78, "price": 69200.00},
    "previous_swing_point": {"index": 67, "price": 65100.00},
    "broken_swing_point": {"index": 67, "price": 65100.00},
    "break_candle_idx": 95,
    "break_price": 64900.00,
    "liquidation_origin": 69200.00
  }
}
```

**TTL:** Configurable via `redis.direction_ttl`

---

## 2. Liquidation Service

**Key Pattern:** `quant_go:coindcx:liquidation:{SYMBOL}`

**Example Key:** `quant_go:coindcx:liquidation:ETHUSDT`

**Sample Data:**
```json
{
  "symbol": "ETHUSDT",
  "direction": "bullish",
  "timestamp": "2026-04-12T08:35:00Z",
  "timeframe": "4h",
  "service_version": "v3.5",
  "current_price": 3450.50,
  "liquidation_zones": [
    {
      "type": "support",
      "origin": "htf_order_block",
      "low": 3280.00,
      "high": 3320.00,
      "strength": 0.82,
      "candle_idx": 142
    },
    {
      "type": "support",
      "origin": "htf_fvg",
      "low": 3350.00,
      "high": 3380.00,
      "gap_size_atr_pct": 0.45
    },
    {
      "type": "support",
      "origin": "ote_fib",
      "low": 3310.00,
      "high": 3360.00,
      "fibonacci_level": 0.618
    }
  ],
  "fvg_zones": [
    {
      "gap_top": 3380.00,
      "gap_bottom": 3350.00,
      "fvg_type": "bullish",
      "candle_idx": 158,
      "gap_size": 30.00,
      "atr": 65.50
    }
  ],
  "nearest_support": {
    "type": "support",
    "distance": 70.50,
    "distance_pct": 2.04,
    "zone_low": 3350.00,
    "zone_high": 3380.00
  },
  "nearest_resistance": {
    "type": "resistance",
    "distance": 149.50,
    "distance_pct": 4.33,
    "zone_low": 3580.00,
    "zone_high": 3620.00
  },
  "liquidity_targets": {
    "sell_side_liquidity": [
      {"price": 3580.00, "type": "swing_high", "index": 134},
      {"price": 3720.00, "type": "swing_high", "index": 98}
    ],
    "buy_side_liquidity": [
      {"price": 3280.00, "type": "swing_low", "index": 145},
      {"price": 3150.00, "type": "swing_low", "index": 112}
    ]
  },
  "locked": false,
  "manual_override": false
}
```

**TTL:** Configurable via `redis.liquidation_ttl`

---

## 3. Watchlist Service

**Key Pattern:** `quant_go:coindcx:watchlist:{SYMBOL}`

**Example Key:** `quant_go:coindcx:watchlist:PENGUUSDT`

**Sample Data (with Volume Profile CHOCH):**
```json
{
  "symbol": "PENGUUSDT",
  "direction": "short",
  "market_structure": "bearish",
  "zone": {
    "low": 0.007342,
    "high": 0.007441,
    "type": "resistance",
    "zone_idx": 1
  },
  "choch": {
    "has_choch": true,
    "break_price": 0.0394,
    "swing_price": 0.04254,
    "swing_index": 235,
    "break_candle_idx": 1971,
    "timeframe": "5m",
    "candle_count": 2000,
    "internal_level": 0.0397,
    "internal_level_idx": 88,
    "poi_zone": {
      "high": 0.04289,
      "low": 0.0407,
      "start_idx": 266,
      "end_idx": 1995,
      "start_timestamp": "2026-04-06T09:05:00+05:30",
      "end_timestamp": "2026-04-12T09:10:00+05:30",
      "algorithm": "structure_break"
    },
    "bos_levels": [
      {
        "index": 46,
        "price": 0.04221,
        "bos_price": 0.04221,
        "timestamp": 1775380500,
        "is_valid": true,
        "invalidated_by": -1
      },
      {
        "index": 235,
        "price": 0.04236,
        "bos_price": 0.04237,
        "timestamp": 1775437200,
        "is_valid": true,
        "invalidated_by": -1
      }
    ],
    "internal_levels": [
      {
        "price": 0.006037,
        "index": 98,
        "timestamp": 1775396100,
        "from_bos": 0,
        "to_bos": 1,
        "is_valid": true,
        "retracement_pct": 1,
        "invalid_reason": "",
        "invalidated_by": -1
      },
      {
        "price": 0.006042,
        "index": 116,
        "timestamp": 1775401500,
        "from_bos": 1,
        "to_bos": 2,
        "is_valid": false,
        "retracement_pct": 0.923,
        "invalid_reason": "structure_broken",
        "invalidated_by": 194
      }
    ],
    "pattern_name": "structure_break",
    "pattern_priority": 3,
    "entry_type": "entry_on_choch",
    "max_age_candles": 400
  },
  "volume_profile": {
    "has_choch": true,
    "direction": "bearish",
    "break_price": 0.006725,
    "break_candle_idx": 1971,
    "break_candle_time": 1775958600,
    "poc": 0.006694,
    "vah": 0.006808576,
    "val": 0.006317536,
    "start_idx": 97,
    "end_idx": 1905,
    "start_time": 1775395800,
    "end_time": 1775938200,
    "total_candles": 2000,
    "hvns": [
      {
        "price": 0.006350272,
        "low": 0.006273888,
        "high": 0.006426656,
        "volume": 7844196038.28,
        "volume_pct": 0.2138,
        "level_count": 57
      },
      {
        "price": 0.006603976,
        "low": 0.006453936,
        "high": 0.006754016,
        "volume": 16528790406.43,
        "volume_pct": 0.4506,
        "level_count": 111
      },
      {
        "price": 0.006838584,
        "low": 0.006835856,
        "high": 0.006841312,
        "volume": 298459208.54,
        "volume_pct": 0.0081,
        "level_count": 3
      }
    ],
    "broken_hvn": {
      "price": 0.006838584,
      "low": 0.006835856,
      "high": 0.006841312,
      "volume": 298459208.54,
      "volume_pct": 0.0081,
      "level_count": 3
    },
    "poi_zone": {
      "high": 0.006841312,
      "low": 0.006835856,
      "start_idx": 0,
      "end_idx": 0,
      "start_timestamp": "2026-04-12T07:10:00+05:30",
      "end_timestamp": "",
      "algorithm": ""
    },
    "pattern_name": "volume_profile",
    "pattern_priority": 5,
    "entry_type": "entry_on_choch",
    "max_age_candles": 400
  },
  "fvgs": [
    {
      "gap_top": 0.5860,
      "gap_bottom": 0.5830,
      "fvg_candle_idx": 278,
      "fvg_type": "bullish",
      "entry_price": 0.5848,
      "stop_loss": 0.5670,
      "gap_size": 0.0030,
      "atr": 0.0085,
      "timestamp": "2026-04-12T08:35:00Z",
      "refined_top": 0.5860,
      "refined_bottom": 0.5835
    }
  ],
  "order_blocks": [
    {
      "high": 0.5850,
      "low": 0.5820,
      "open": 0.5845,
      "close": 0.5825,
      "candle_idx": 265,
      "ob_type": "bullish",
      "entry_price": 0.5835,
      "stop_loss": 0.5670,
      "displacement": 0.0120,
      "timestamp": "2026-04-12T08:20:00Z"
    }
  ],
  "volume_rejection": {
    "direction": "bearish",
    "rejection_candle_idx": 1850,
    "rejection_candle_time": 1775920500,
    "rejection_high": 0.007012,
    "rejection_low": 0.006890,
    "rejection_volume": 125000000,
    "rejection_wick_pct": 0.45,
    "confirmation_candle_idx": 1855,
    "confirmation_candle_time": 1775922000,
    "confirmation_high": 0.006950,
    "confirmation_low": 0.006820,
    "confirmation_volume": 180000000,
    "confirmation_body_pct": 0.72,
    "average_volume": 85000000,
    "entry_price": 0.006820,
    "stop_loss": 0.007012,
    "pattern_name": "volume_rejection",
    "pattern_priority": 1,
    "entry_type": "direct_entry",
    "max_age_candles": 20,
    "total_candles": 2000,
    "timeframe": "5m"
  },
  "liquidity_targets": {
    "sell_side_liquidity": [
      {"price": 0.6050, "type": "swing_high", "index": 134, "distance": 0.17, "distance_pct": 39.12}
    ],
    "buy_side_liquidity": [
      {"price": 0.5520, "type": "swing_low", "index": 156, "distance": 0.08, "distance_pct": 18.41}
    ]
  },
  "timestamp": "2026-04-12T09:35:36+05:30",
  "expires_at": "2026-04-13T01:35:36+05:30",
  "timeframe": "5m"
}
```

**Key Fields:**

| Field | Description |
|-------|-------------|
| `direction` | Trade direction: `long` or `short` |
| `zone` | HTF liquidation zone for entry |
| `choch` | CHOCH detection result (structure_break or liquidity_sweep) |
| `volume_profile` | Volume Profile CHOCH detection result |
| `volume_rejection` | Volume Rejection pattern detection result |
| `fvgs` | Fair Value Gaps detected |
| `order_blocks` | Order Blocks detected |
| `poi_zone` | Point of Interest zone for LTF confirmation |
| `pattern_name` | Pattern type: `structure_break`, `liquidity_sweep`, `volume_profile`, `fvg`, etc. |
| `entry_type` | `direct_entry`, `price_reached`, or `entry_on_choch` |
| `max_age_candles` | Maximum age of pattern for validity |
| `total_candles` | Total candles analyzed (for age calculation) |

**TTL:** Based on `expires_at` field (configurable via `watchlist_ttl_seconds`)

---

## 4. Execution Service - Trade Data

**Key Pattern:** `quant_go:coindcx:trade:{PAIR}`

**Example Key:** `quant_go:coindcx:trade:B-VELODROME_USDT`

**Sample Data:**
```json
{
  "pair": "B-VELODROME_USDT",
  "symbol": "VELODROMEUSDT",
  "exchange": "coindcx",
  "order_id": "08ddfdee-43aa-4468-9dd7-2ecb030dff6f",
  "side": "short",
  "direction": "short",
  "entry": 0.016726,
  "quantity": 5739.312863535812,
  "original_sl": 0.016769332579999997,
  "original_tp": 0.01177,
  "original_sl_distance_pct": 0.25907317948102376,
  "entry_zone_type": "ltf_choch",
  "confirmation_type": "watchlist_fvg",
  "created_at": "2026-04-11T20:02:46.910104605Z"
}
```

**Key Fields:**

| Field | Description |
|-------|-------------|
| `entry_zone_type` | Entry zone type: `ltf_choch`, `fvg`, `order_block`, `volume_rejection` |
| `confirmation_type` | Confirmation pattern: `watchlist_fvg`, `watchlist_choch`, `watchlist_vp` |
| `original_sl_distance_pct` | Original SL distance as percentage |

**TTL:** None (persists until trade is closed)

---

## 5. Execution Service - Volume Profile SL Data

**Key Pattern:** `quant_go:coindcx:execution_vp:{SYMBOL}`

**Example Key:** `quant_go:coindcx:execution_vp:PUMPUSDT`

**Sample Data:**
```json
{
  "symbol": "PUMPUSDT",
  "timeframe": "5m",
  "direction": "short",
  "entry_price": 0.001892,
  "stop_loss": 0.001969,
  "sl_source": "hvn_above",
  "start_idx": 396,
  "end_idx": 499,
  "start_time": "2026-04-12T01:15:00+05:30",
  "end_time": "2026-04-12T09:50:00+05:30",
  "bos_high": 0.001892,
  "bos_low": 0.001637,
  "poc": 0.001928302,
  "vah": 0.001969,
  "val": 0.001830832,
  "hvns": [
    {
      "price": 0.0018065499999999999,
      "low": 0.001806208,
      "high": 0.0018068919999999998,
      "volume": 110139881.68137436,
      "volume_pct": 0.008563954267949139,
      "level_count": 3
    },
    {
      "price": 0.00181852,
      "low": 0.00180826,
      "high": 0.00182878,
      "volume": 2939390689.7128224,
      "volume_pct": 0.22855306414037158,
      "level_count": 61
    },
    {
      "price": 0.0018999159999999998,
      "low": 0.0018951279999999998,
      "high": 0.001904704,
      "volume": 1435969247.8442204,
      "volume_pct": 0.1116541508941793,
      "level_count": 29
    },
    {
      "price": 0.0019264209999999998,
      "low": 0.0019180419999999998,
      "high": 0.0019347999999999998,
      "volume": 2616357630.511779,
      "volume_pct": 0.20343554718101503,
      "level_count": 50
    }
  ],
  "price_levels": [
    {
      "price": 0.001798,
      "volume": 3696004.09,
      "volume_pct": 0.000287
    }
  ],
  "updated_at": "2026-04-12T09:50:00+05:30"
}
```

**Key Fields:**

| Field | Description |
|-------|-------------|
| `sl_source` | How SL was determined: `hvn_above`, `hvn_below`, `vah`, `val` |
| `poc` | Point of Control (highest volume price) |
| `vah` | Value Area High (70% of volume above this) |
| `val` | Value Area Low (70% of volume below this) |
| `hvns` | High Volume Nodes (clusters of high volume) |
| `bos_high/bos_low` | BOS range used for VP calculation |

**TTL:** Configurable via `execution_vp_ttl`

---

## 6. Execution Service - Cooldown

**Key Pattern:** `quant_go:coindcx:watcher_cooldown:{SYMBOL}`

**Example Key:** `quant_go:coindcx:watcher_cooldown:XRPUSDT`

**Sample Data:**
```
"2026-04-12T08:42:15Z"
```

**TTL:** Configurable cooldown duration (e.g., 4 hours)

---

## 7. Order Manager - Partial Profit State

**Key Pattern:** `quant_go:coindcx:partial_profit:{POSITION_ID}`

**Example Key:** `quant_go:coindcx:partial_profit:pos_789xyz`

**Sample Data:**
```json
{
  "position_id": "pos_789xyz",
  "symbol": "XRPUSDT",
  "tiers_executed": [0, 1],
  "total_closed": 75.0,
  "original_qty": 150.0,
  "last_update_time": "2026-04-12T10:15:30Z"
}
```

**TTL:** 7 days

---

## 8. Server - Trade History Cache

**Key Pattern:** `quant_go:cache:trade_history`

**Sample Data:**
```json
{
  "trades": [
    {
      "pair": "B-XRP_USDT",
      "symbol": "XRPUSDT",
      "side": "LONG",
      "entry_price": 0.5848,
      "exit_price": 0.6020,
      "quantity": 150.0,
      "entry_value": 87.72,
      "exit_value": 90.30,
      "pnl": 2.58,
      "pnl_percent": 2.94,
      "fees": 0.18,
      "net_pnl": 2.40,
      "result": "WIN",
      "exit_reason": "Take Profit",
      "entry_time": 1710495735000,
      "exit_time": 1710502935000,
      "duration": "2h",
      "is_partial": false
    }
  ],
  "positions": [
    {
      "pair": "B-XRP_USDT",
      "symbol": "XRPUSDT",
      "side": "LONG",
      "entry_price": 0.5848,
      "entry_time": 1710495735000,
      "exit_time": 1710502935000,
      "total_pnl": 2.58,
      "total_fees": 0.18,
      "net_pnl": 2.40,
      "result": "WIN",
      "trade_count": 1,
      "duration": "2h",
      "exit_reason": "Take Profit"
    }
  ],
  "stats": {
    "total_trades": 45,
    "total_positions": 38,
    "partial_count": 7,
    "wins": 24,
    "losses": 14,
    "win_rate": 63.16,
    "total_pnl": 125.50,
    "total_fees": 8.75,
    "net_pnl": 116.75
  }
}
```

**TTL:** 60 seconds

---

## Data Flow Summary

```
Direction Service                Liquidation Service              Watchlist Service
      │                                │                                │
      ▼                                ▼                                ▼
┌─────────────┐              ┌─────────────────┐              ┌─────────────────┐
│ direction:  │─────────────▶│ liquidation:    │─────────────▶│ watchlist:      │
│ {SYMBOL}    │   reads      │ {SYMBOL}        │   reads      │ {SYMBOL}        │
└─────────────┘              └─────────────────┘              └─────────────────┘
                                                                       │
                                                                       ▼
                                                              ┌─────────────────┐
                                                              │ Execution       │
                                                              │ Service         │
                                                              └────────┬────────┘
                                                                       │
                              ┌────────────────────────────────────────┼────────────────┐
                              │                                        │                │
                              ▼                                        ▼                ▼
                    ┌─────────────────┐                    ┌─────────────────┐  ┌──────────────┐
                    │ trade:          │                    │ execution_vp:   │  │ Exchange     │
                    │ {PAIR}          │                    │ {SYMBOL}        │  │ API          │
                    └────────┬────────┘                    └─────────────────┘  │ (Orders)     │
                             │                                                  └──────────────┘
                             │ reads
                             ▼
                    ┌─────────────────┐
                    │ Order Manager   │
                    │ Service         │
                    └────────┬────────┘
                             │
                             ▼
                    ┌─────────────────┐
                    │ partial_profit: │
                    │ {POSITION_ID}   │
                    └─────────────────┘
```

---

## Useful Redis Commands

```bash
# List all keys for a service
redis-cli KEYS "quant_go:coindcx:direction:*"
redis-cli KEYS "quant_go:coindcx:liquidation:*"
redis-cli KEYS "quant_go:coindcx:watchlist:*"
redis-cli KEYS "quant_go:coindcx:trade:*"
redis-cli KEYS "quant_go:coindcx:execution_vp:*"

# Get data for a specific symbol
redis-cli GET "quant_go:coindcx:direction:BTCUSDT" | jq .
redis-cli GET "quant_go:coindcx:liquidation:ETHUSDT" | jq .
redis-cli GET "quant_go:coindcx:watchlist:PENGUUSDT" | jq .
redis-cli GET "quant_go:coindcx:execution_vp:PENGUUSDT" | jq .

# Get specific fields from watchlist
redis-cli GET "quant_go:coindcx:watchlist:PENGUUSDT" | jq '{direction, zone, choch: {has_choch, pattern_name}, volume_profile: {has_choch, poc, hvns}}'

# Check TTL
redis-cli TTL "quant_go:coindcx:direction:BTCUSDT"

# Count keys per service
redis-cli KEYS "quant_go:coindcx:direction:*" | wc -l
redis-cli KEYS "quant_go:coindcx:watchlist:*" | wc -l
redis-cli KEYS "quant_go:coindcx:execution_vp:*" | wc -l

# Delete all keys for a service (use with caution)
redis-cli KEYS "quant_go:coindcx:watchlist:*" | xargs redis-cli DEL
```
