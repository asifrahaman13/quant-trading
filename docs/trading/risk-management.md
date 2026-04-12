# Risk Management & Position Sizing

## Overview

This trading system uses **risk-based position sizing** that scales position size based on stop loss distance. The key principle:

- **If SL distance <= max risk %**: Use full account equity (capped by max_position_pct)
- **If SL distance > max risk %**: Scale down position proportionally

This ensures you never risk more than your configured maximum percentage per trade.

---

## Position Sizing Algorithm

### Formula

```
Scale Factor = min(1, MAX_RISK_PCT / SL_DISTANCE_PCT)
Position Size (USDT) = Account Equity × Scale Factor × max_position_pct
```

Where:
- `MAX_RISK_PCT` = Maximum risk per trade (default: 1%)
- `SL_DISTANCE_PCT` = Stop loss distance as percentage of entry price
- `max_position_pct` = Maximum position as percentage of equity (default: 95%)

### Scale Factor Examples

| SL Distance | Scale Factor (1% max risk) | Position Size |
|-------------|---------------------------|---------------|
| 0.5% | min(1, 1/0.5) = 1.0 | 95% of equity |
| 1.0% | min(1, 1/1.0) = 1.0 | 95% of equity |
| 2.0% | min(1, 1/2.0) = 0.5 | 47.5% of equity |
| 5.0% | min(1, 1/5.0) = 0.2 | 19% of equity |
| 10.0% | min(1, 1/10.0) = 0.1 | 9.5% of equity |

---

## Examples

### Example 1: Tight Stop (0.5% SL)

```
Account Setup:
├── Account Equity: $1,000
├── Max Risk Per Trade: 1%
├── Max Position Pct: 95%
└── SL Distance: 0.5%

Calculation:
├── Scale Factor = min(1, 1/0.5) = min(1, 2) = 1.0
├── Position Size = $1,000 × 1.0 × 0.95 = $950
└── If Stopped Out: $950 × 0.5% = $4.75 loss (0.475% of equity)
```

### Example 2: At Threshold (1% SL)

```
Account Setup:
├── Account Equity: $1,000
├── Max Risk Per Trade: 1%
├── Max Position Pct: 95%
└── SL Distance: 1%

Calculation:
├── Scale Factor = min(1, 1/1) = min(1, 1) = 1.0
├── Position Size = $1,000 × 1.0 × 0.95 = $950
└── If Stopped Out: $950 × 1% = $9.50 loss (0.95% of equity)
```

### Example 3: Wide Stop (2% SL)

```
Account Setup:
├── Account Equity: $1,000
├── Max Risk Per Trade: 1%
├── Max Position Pct: 95%
└── SL Distance: 2%

Calculation:
├── Scale Factor = min(1, 1/2) = min(1, 0.5) = 0.5
├── Position Size = $1,000 × 0.5 × 0.95 = $475
└── If Stopped Out: $475 × 2% = $9.50 loss (0.95% of equity)
```

### Example 4: Very Wide Stop (5% SL)

```
Account Setup:
├── Account Equity: $1,000
├── Max Risk Per Trade: 1%
├── Max Position Pct: 95%
└── SL Distance: 5%

Calculation:
├── Scale Factor = min(1, 1/5) = min(1, 0.2) = 0.2
├── Position Size = $1,000 × 0.2 × 0.95 = $190
└── If Stopped Out: $190 × 5% = $9.50 loss (0.95% of equity)
```

---

## Key Insight

| SL Distance | Scale Factor | Position Size | Max Loss |
|-------------|--------------|---------------|----------|
| 0.5% | 1.0 | $950 | $4.75 (0.475%) |
| 1.0% | 1.0 | $950 | $9.50 (0.95%) |
| 2.0% | 0.5 | $475 | $9.50 (0.95%) |
| 5.0% | 0.2 | $190 | $9.50 (0.95%) |

**When SL distance exceeds the max risk threshold, position size is reduced so the dollar loss stays capped at ~1% of equity.**

---

## Volume Profile-Based Stop Loss

The system uses **Volume Profile-based SL** instead of pattern-based SL:

### How It Works

1. **Build Volume Profile** from the latest watchlist BOS to current candle
2. **Identify High Volume Nodes (HVNs)** - areas with concentrated volume
3. **Find the HVN** above (for shorts) or below (for longs) the entry price
4. **Set SL** at the HVN boundary + buffer

### SL Source Priority

| Source | Description |
|--------|-------------|
| `hvn_above` | SL set above the nearest HVN (for shorts) |
| `hvn_below` | SL set below the nearest HVN (for longs) |
| `vah` | SL set at Value Area High (fallback for shorts) |
| `val` | SL set at Value Area Low (fallback for longs) |

### Why VP-Based SL?

| Aspect | Pattern-Based SL | VP-Based SL |
|--------|------------------|-------------|
| SL Logic | Pattern edge (FVG bottom, OB edge) | HVN boundary |
| Basis | Technical pattern | Institutional volume |
| Adaptability | Fixed to pattern | Adapts to market structure |
| Invalidation | Pattern broken | Volume support/resistance broken |

### Configuration

```yaml
risk_management:
  vp_sl_enabled: true
  vp_sl_num_levels: 500
  vp_sl_hvn_min_volume_pct: 0.015
  vp_sl_min_node_levels: 2
  vp_sl_buffer_pct: 0.001
```

---

## Code Implementation

```go
// calculatePositionSize in execution/trade_sl_tp.go
func calculatePositionSize(input PositionSizeInput) PositionSizeResult {
    // 1. Calculate SL distance as percentage
    slDistancePct := math.Abs(input.EntryPrice-input.StopLossPrice) / input.EntryPrice * 100.0

    // 2. Calculate scale factor
    scaleFactor := 1.0
    if slDistancePct > input.MaxRiskPct {
        scaleFactor = input.MaxRiskPct / slDistancePct
    }

    // 3. Calculate position size with cap
    positionPct := scaleFactor * input.MaxPositionPct
    positionSizeUSDT := input.AccountEquity * positionPct

    // 4. Calculate max loss
    maxLossPct := slDistancePct * positionPct

    return PositionSizeResult{
        PositionSizeUSDT: positionSizeUSDT,
        PositionPct:      positionPct * 100,
        ScaleFactor:      scaleFactor,
        SLDistancePct:    slDistancePct,
        MaxLossPct:       maxLossPct,
    }
}
```

---

## Configuration

### Environment Variable

```bash
# .env
MAX_RISK_PER_TRADE_PCT=1.0  # Max 1% risk per trade
```

### Config File

```yaml
# configs/*/service_execution.yaml
risk_management:
  # Position Sizing
  max_risk_pct: 1.0           # Max 1% risk per trade
  max_position_pct: 0.95      # Max 95% of account per position
  
  # VP-based SL
  vp_sl_enabled: true
  vp_sl_num_levels: 500
  vp_sl_hvn_min_volume_pct: 0.015
  vp_sl_min_node_levels: 2
  vp_sl_buffer_pct: 0.001
  
  # General SL
  sl_buffer_percent: 0.002
  min_sl_distance_pct: 0.2
  max_sl_distance_pct: 7.0
  
  # TP Settings
  min_risk_reward_ratio: 3.0
  max_tp_multiplier: 5.5      # Max TP = 5.5× SL distance
  max_tp_raw_pct: 5.5         # Max TP = 5.5% (whichever is higher)
```

---

## Max TP Capping

Take profit is capped to prevent unrealistic targets:

```
Max TP Distance = max(max_tp_multiplier × SL distance, max_tp_raw_pct % of entry)
```

### Example

```
Entry: $100
SL: $99 (1% SL distance = $1)

Max TP from multiplier: 5.5 × $1 = $5.50
Max TP from raw %: 5.5% × $100 = $5.50
Max TP distance = max($5.50, $5.50) = $5.50

If liquidity target is at $110 (10% away):
→ TP will be capped to $105.50
```

### Configuration

```yaml
risk_management:
  max_tp_multiplier: 5.5    # Max TP as multiple of SL distance
  max_tp_raw_pct: 5.5       # Max TP as raw percentage
```

---

## HTF Liquidity-Based TP Calculation

**Purpose**: Set take profit at previous HTF swing points (liquidity targets) rather than fixed multipliers.

```
TP Calculation Flow:
1. Liquidation Service generates liquidity targets from 4H swing points
2. For LONG trades: TP = nearest swing HIGH above entry (sell-side liquidity)
3. For SHORT trades: TP = nearest swing LOW below entry (buy-side liquidity)
4. Validate R:R meets minimum threshold (default: 3.0)
5. If no valid target: Use default R:R multiple
```

### Visual Example: Long Trade

```
                    [Swing High] ← TP Target (Sell-Side Liquidity)
                         │
                         │  TP Distance
                         │
    Entry Price ─────────┼─────────────────
                         │
                         │  SL Distance
                         │
    [HVN Boundary] ←─────┘  SL (below HVN)

R:R = TP Distance / SL Distance
Trade taken only if R:R >= min_risk_reward_ratio (3.0)
```

### Visual Example: Short Trade

```
    [HVN Boundary] ←─────┐  SL (above HVN)
                         │
                         │  SL Distance
                         │
    Entry Price ─────────┼─────────────────
                         │
                         │  TP Distance
                         │
                    [Swing Low] ← TP Target (Buy-Side Liquidity)
```

---

## Trade Validation

Trades are validated against these criteria before execution:

| Check | Condition | Action |
|-------|-----------|--------|
| Valid HVN | HVN found for SL placement | Reject if not found |
| Min R:R | `R:R >= min_risk_reward_ratio` | Skip if below |
| Min SL | `SL Distance >= min_sl_distance_pct` | Skip if too tight |
| Max SL | `SL Distance <= max_sl_distance_pct` | Skip if too wide |
| Max TP | `TP Distance <= max_tp_distance_pct` | Cap TP if exceeded |
| Valid TP/SL | TP above entry (long) / below entry (short) | Skip if invalid |

### Trade Skip Reasons

| Reason | Description |
|--------|-------------|
| `no_valid_hvn` | No HVN found for SL placement |
| `no_liquidity_target` | No valid swing high/low found for TP |
| `rr_below_minimum` | R:R ratio < min_risk_reward_ratio |
| `sl_too_tight` | SL distance < min_sl_distance_pct |
| `sl_too_wide` | SL distance > max_sl_distance_pct |

---

## Benefits of This Approach

1. **Capped Risk** - Never risk more than configured percentage per trade
2. **Full Utilization** - Use full equity when SL is tight
3. **Automatic Scaling** - Position size adjusts based on market structure
4. **Institutional SL** - SL based on volume, not arbitrary pattern edges
5. **No Trade Rejection for Wide SL** - Wide stops are allowed (just smaller position)
6. **Simple Formula** - Easy to understand and verify

---

## Partial Profit Taking

The Order Manager can automatically close portions of profitable positions at different profit levels to lock in gains while letting the rest run.

### How It Works

1. Each tier defines conditions: minimum R:R multiple AND minimum profit percentage
2. **Both conditions must be met** to trigger the tier
3. When triggered, closes the specified percentage of the **remaining** position
4. Each tier can only trigger **once per position** (tracked in Redis)
5. Tiers are evaluated in order - lower tiers trigger first

### Configuration

```yaml
# configs/*/service_order_manager.yaml
partial_profit:
  enabled: true
  tiers:
    # Tier 1: First partial at 2R AND 3% profit
    - min_rr_multiple: 2.0      # Minimum 2× risk-reward
      min_profit_pct: 3.0       # Minimum 3% price move from entry
      close_percent: 0.3        # Close 30% of position
    
    # Tier 2: Second partial at 2R AND 4% profit
    - min_rr_multiple: 2.0      # Minimum 2× risk-reward
      min_profit_pct: 4.0       # Minimum 4% price move from entry
      close_percent: 0.3        # Close 30% of remaining position
```

### Example Flow

**Setup:**
- Entry: 100 units
- Original SL distance: 1.5%
- Tier 1: 2R AND 3% → close 30%
- Tier 2: 2R AND 4% → close 30%

**Iteration 1** (profit = 3.1%, R:R = 2.07):
```
State: TiersExecuted = []
├── Tier 1 check: 3.1% >= 3% ✓ AND 2.07 >= 2.0 ✓
├── Execute: Close 30% of 100 = 30 units
├── Remaining: 70 units
└── State saved: TiersExecuted = [0], TotalClosed = 30
```

**Iteration 2** (profit = 4.2%, R:R = 2.8):
```
State: TiersExecuted = [0]
├── Tier 1 check: Already executed → SKIP
├── Tier 2 check: 4.2% >= 4% ✓ AND 2.8 >= 2.0 ✓
├── Execute: Close 30% of 70 = 21 units
├── Remaining: 49 units
└── State saved: TiersExecuted = [0, 1], TotalClosed = 51
```

**Final Result:**
- 51 units closed via partial profit (30 + 21)
- 49 units remain to ride to TP/SL or CHOCH exit

### R:R Calculation

R:R multiple uses the **original SL distance** (from trade entry), not the current trailed SL:

```
R:R Multiple = Current Profit % / Original SL Distance %

Example:
├── Original SL Distance: 1.5%
├── Current Profit: 4.5%
└── R:R Multiple = 4.5 / 1.5 = 3.0
```

This ensures consistent tier evaluation even after SL has been moved to breakeven.

---

## Related Documentation

- [Entry, SL, TP](./entry-sl-tp.md)
- [Volume Profile SL Algorithm](../algorithms/volume-profile-sl.md)
- [Trailing Stop](./trailing-stop.md)
- [Order Manager](../services/order-manager.md)
- [Trading Profiles](../guides/trading-profiles.md)
