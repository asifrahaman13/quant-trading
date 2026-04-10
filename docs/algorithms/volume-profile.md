# Volume Profile CHOCH Algorithm

**Note**: This algorithm is used by the **Watchlist Service** to detect Change of Character (CHOCH) based on High Volume Node (HVN) breakouts within the BOS structure.

---

## Overview

Volume Profile CHOCH detects when price breaks through a significant High Volume Node (HVN) cluster, indicating a potential change in market structure. The algorithm calculates a Volume Profile from the BOS (Break of Structure) range and identifies HVN clusters where significant trading activity occurred.

**Priority**: Volume Profile has priority 6 (configurable), making it a supplementary confirmation pattern.

---

## Algorithm Logic

### Step 1: Calculate Volume Profile

```text
1. Define the range: From BOS start (HTF swing point) to last BOS
2. Divide the price range into N levels (default: 500 for high granularity)
3. For each candle in the range:
   - Distribute volume across price levels touched by the candle
   - Use OHLC to determine which levels received volume
4. Calculate:
   - POC (Point of Control): Price level with highest volume
   - VAH (Value Area High): Upper boundary of 70% volume concentration
   - VAL (Value Area Low): Lower boundary of 70% volume concentration
```

### Step 2: Identify High Volume Nodes (HVNs)

```text
1. Find consecutive price levels with volume >= hvn_min_volume_pct (default: 1.5%)
2. Require at least min_node_levels consecutive levels (default: 2)
3. Group these into HVN clusters with:
   - Price: Center price of the cluster
   - Low: Lower boundary of the cluster
   - High: Upper boundary of the cluster
   - Volume: Total volume in the cluster
   - VolumePct: Percentage of total volume
```

### Step 3: Select Target HVN

```text
1. Find the HVN closest to the last BOS price
2. This is the HVN that price needs to break for CHOCH confirmation
3. No fallbacks - if no suitable HVN found, no CHOCH detected
```

### Step 4: Detect CHOCH Breakout

**For Bullish CHOCH:**
```text
After the last BOS, find a candle where:
  Close > HVN.High * (1 + breakout_pct)

Where breakout_pct = 0.001 (0.1%) by default
```

**For Bearish CHOCH:**
```text
After the last BOS, find a candle where:
  Close < HVN.Low * (1 - breakout_pct)

Where breakout_pct = 0.001 (0.1%) by default
```

---

## Validation Requirements

### Last BOS Must Penetrate HTF Zone

Before running the Volume Profile algorithm, the service validates:

```text
The last BOS price must be within the HTF liquidation zone:
  zone.Low <= lastBOS.Price <= zone.High

If the last BOS doesn't penetrate the zone, Volume Profile is skipped.
```

### Max Age Check

```text
The CHOCH break candle must be within max_age_candles from the current candle.
If the break is too old, HasCHOCH is set to false.

Example: max_age_candles = 200 on 5m timeframe = ~16.7 hours
```

---

## Stop Loss Calculation

| Direction | Entry Price | Stop Loss |
|-----------|-------------|-----------|
| **Long (Bullish)** | `BrokenHVN.High` | `BrokenHVN.Low` |
| **Short (Bearish)** | `BrokenHVN.Low` | `BrokenHVN.High` |

The SL is placed at the opposite edge of the broken HVN zone.

---

## Configuration

```yaml
patterns:
  volume_profile:
    name: "Volume Profile"
    priority: 6
    aggressive_entry: false
    
    # Max age of the CHOCH break candle from the current candle
    # If the HVN breakout occurred more than this many candles ago, it's stale
    max_age_candles: 200
    
    enabled: true
    
    # Number of price levels for VP calculation (higher = more granular)
    num_levels: 500
    
    # Minimum volume percentage for HVN detection (0.015 = 1.5% of total volume)
    hvn_min_volume_pct: 0.015
    
    # Minimum consecutive levels to form a node (2 = more sensitive)
    min_node_levels: 2
    
    # Minimum HVNs required for CHOCH detection
    min_hvns: 1
    
    # Percentage above/below HVN to confirm breakout (0.001 = 0.1%)
    hvn_breakout_pct: 0.001
```

---

## Visual Representation

The Volume Profile is displayed on the chart with:

### Always Visible (when VP CHOCH detected):
- **Histogram bars**: Volume distribution across price levels
- **POC line** (yellow): Point of Control - highest volume level
- **VAH line** (purple dashed): Value Area High
- **VAL line** (purple dashed): Value Area Low
- **Direction label**: Shows bullish/bearish and HVN count

### Toggleable (HVN Zones button):
- **HVN zones** (orange boxes): High Volume Node clusters with labels (HVN1, HVN2, etc.)
- **Broken HVN** (green/red border): The HVN that was broken for CHOCH, with "BROKEN" label

---

## Data Flow

```text
┌─────────────────────────────────────────────────────────────────┐
│                    Watchlist Service                             │
├─────────────────────────────────────────────────────────────────┤
│                                                                  │
│  1. Fetch CHOCH candles (closedCandlesForBOS)                   │
│                                                                  │
│  2. Calculate raw BOS result (from HTF swing to last BOS)       │
│                                                                  │
│  3. Validate: Last BOS must penetrate HTF zone                  │
│     └─ If not, skip Volume Profile                              │
│                                                                  │
│  4. Call detectVolumeProfileCHOCH()                             │
│     ├─ Calculate Volume Profile (POC, VAH, VAL)                 │
│     ├─ Find HVN clusters                                        │
│     ├─ Select target HVN (closest to last BOS)                  │
│     ├─ Check for breakout after last BOS                        │
│     └─ Enforce max_age_candles                                  │
│                                                                  │
│  5. If HasCHOCH = true:                                         │
│     ├─ Create PatternResult with entry/SL from broken HVN       │
│     └─ Add to limitOrderTrades                                  │
│                                                                  │
│  6. Publish to Redis with full VP data (price_levels, HVNs)     │
│                                                                  │
└─────────────────────────────────────────────────────────────────┘
```

---

## Redis Cache Structure

```json
{
  "volume_profile": {
    "has_choch": true,
    "direction": "bullish",
    "break_price": 0.02042,
    "break_candle_idx": 1450,
    "break_candle_time": 1775671800,
    "poc": 0.0205876,
    "vah": 0.021134,
    "val": 0.018877,
    "start_idx": 413,
    "end_idx": 1420,
    "start_time": 1775369700,
    "end_time": 1775671800,
    "total_volume": 1234567.89,
    "hvns": [
      {
        "price": 0.0206,
        "low": 0.0204,
        "high": 0.0208,
        "volume": 45678.9,
        "volume_pct": 3.7,
        "level_count": 5
      }
    ],
    "broken_hvn": {
      "price": 0.0206,
      "low": 0.0204,
      "high": 0.0208,
      "volume": 45678.9,
      "volume_pct": 3.7,
      "level_count": 5
    },
    "price_levels": [
      {"price": 0.018, "volume": 1234.5, "volume_pct": 0.1, "is_poc": false, "in_va": false},
      {"price": 0.0206, "volume": 9876.5, "volume_pct": 0.8, "is_poc": true, "in_va": true}
    ],
    "pattern_name": "Volume Profile",
    "pattern_priority": 6,
    "timeframe": "5m"
  }
}
```

---

## Comparison with Other CHOCH Algorithms

| Algorithm | Trigger | HVN Required | Zone Touch Required |
|-----------|---------|--------------|---------------------|
| **Structure Break** | Internal level break | No | Yes (extreme swing) |
| **Liquidity Sweep** | Sweep + internal break | No | Yes (sweep candle) |
| **Volume Profile** | HVN breakout | Yes | Yes (last BOS) |

Volume Profile CHOCH provides an additional confirmation layer by requiring price to break through a significant volume cluster, indicating stronger conviction in the move.

---

## Files

| File | Description |
|------|-------------|
| `internal/core/volumeprofile.go` | Core VP calculation and CHOCH detection |
| `internal/services/watchlist/volumeprofile_detection.go` | Watchlist integration and validation |
| `internal/models/cache.go` | `WatchlistVolumeProfileData`, `WatchlistHVNData` structs |
| `internal/models/pattern.go` | `VolumeProfilePatternEntry` config struct |
| `server/static/js/chart.js` | Frontend visualization (histogram, HVN zones) |
| `configs/*/service_watchlist.yaml` | Configuration for each trading profile |
