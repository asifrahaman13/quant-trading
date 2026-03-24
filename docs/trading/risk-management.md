# Risk Management & Position Sizing

## Overview

This trading system uses **risk-based position sizing** that scales position size based on stop loss distance. The key principle:

- **If SL distance <= max risk %**: Use full account equity
- **If SL distance > max risk %**: Scale down position proportionally

This ensures you never risk more than your configured maximum percentage per trade.

---

## Position Sizing Algorithm

### Formula

```
Position Size (USDT) = Account Equity × min(1, MAX_RISK_PCT / SL_DISTANCE_PCT)
```

Where:
- `MAX_RISK_PCT` = Maximum risk per trade (default: 1%)
- `SL_DISTANCE_PCT` = Stop loss distance as percentage of entry price

### Scale Factor

```
Scale Factor = min(1, MAX_RISK_PCT / SL_DISTANCE_PCT)
```

| SL Distance | Scale Factor (1% max risk) | Position Size |
|-------------|---------------------------|---------------|
| 0.5% | min(1, 1/0.5) = 1.0 | 100% of equity |
| 1.0% | min(1, 1/1.0) = 1.0 | 100% of equity |
| 2.0% | min(1, 1/2.0) = 0.5 | 50% of equity |
| 5.0% | min(1, 1/5.0) = 0.2 | 20% of equity |
| 10.0% | min(1, 1/10.0) = 0.1 | 10% of equity |

---

## Examples

### Example 1: Tight Stop (0.5% SL)

```
Account Setup:
├── Account Equity: $1,000
├── Max Risk Per Trade: 1%
└── SL Distance: 0.5%

Calculation:
├── Scale Factor = min(1, 1/0.5) = min(1, 2) = 1.0
├── Position Size = $1,000 × 1.0 = $1,000 (100% of equity)
└── If Stopped Out: $1,000 × 0.5% = $5 loss (0.5% of equity)
```

### Example 2: At Threshold (1% SL)

```
Account Setup:
├── Account Equity: $1,000
├── Max Risk Per Trade: 1%
└── SL Distance: 1%

Calculation:
├── Scale Factor = min(1, 1/1) = min(1, 1) = 1.0
├── Position Size = $1,000 × 1.0 = $1,000 (100% of equity)
└── If Stopped Out: $1,000 × 1% = $10 loss (exactly 1% of equity)
```

### Example 3: Wide Stop (2% SL)

```
Account Setup:
├── Account Equity: $1,000
├── Max Risk Per Trade: 1%
└── SL Distance: 2%

Calculation:
├── Scale Factor = min(1, 1/2) = min(1, 0.5) = 0.5
├── Position Size = $1,000 × 0.5 = $500 (50% of equity)
└── If Stopped Out: $500 × 2% = $10 loss (exactly 1% of equity)
```

### Example 4: Very Wide Stop (5% SL)

```
Account Setup:
├── Account Equity: $1,000
├── Max Risk Per Trade: 1%
└── SL Distance: 5%

Calculation:
├── Scale Factor = min(1, 1/5) = min(1, 0.2) = 0.2
├── Position Size = $1,000 × 0.2 = $200 (20% of equity)
└── If Stopped Out: $200 × 5% = $10 loss (exactly 1% of equity)
```

---

## Key Insight

| SL Distance | Scale Factor | Position Size | Max Loss |
|-------------|--------------|---------------|----------|
| 0.5% | 1.0 | $1,000 | $5 (0.5%) |
| 1.0% | 1.0 | $1,000 | $10 (1%) |
| 2.0% | 0.5 | $500 | $10 (1%) |
| 5.0% | 0.2 | $200 | $10 (1%) |

**When SL distance exceeds the max risk threshold, position size is reduced so the dollar loss stays capped at 1% of equity.**

---

## Code Implementation

```go
// calculatePositionSize in execution/service.go
func (s *Service) calculatePositionSize(ctx context.Context, entry, slDistance float64, log *logger.Logger) (float64, error) {
    // 1. Get account equity from exchange
    accountDetails, err := s.api.GetCrossMarginDetails(ctx)
    accountEquity := accountDetails["total_account_equity"].(float64)

    // 2. Calculate SL distance as percentage
    slDistancePct := (slDistance / entry) * 100.0

    // 3. Calculate scale factor
    // If SL <= maxRiskPct: scaleFactor = 1 (use full equity)
    // If SL > maxRiskPct: scaleFactor = maxRiskPct / slDistancePct
    scaleFactor := 1.0
    if slDistancePct > s.config.MaxRiskPerTradePct {
        scaleFactor = s.config.MaxRiskPerTradePct / slDistancePct
    }

    // 4. Calculate position size
    positionSizeUSDT := accountEquity * scaleFactor
    positionSizeBase := positionSizeUSDT / entry

    return positionSizeBase, nil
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
  # Maximum risk per trade as percentage
  # Position size scales down when SL distance exceeds this
  max_risk_per_trade_pct: 1.0
  
  # Minimum R:R ratio required to take a trade
  min_risk_reward_ratio: 3.0
  
  # Minimum SL distance (prevents noise trades)
  min_sl_distance_pct: 0.02
  
  # Maximum TP distance (prevents unrealistic targets)
  max_tp_distance_pct: 15.0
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
5. Skip trade if no valid liquidity target found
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
    [Extreme Swing Low] ←┘  SL (behind protected swing)

R:R = TP Distance / SL Distance
Trade taken only if R:R >= min_risk_reward_ratio (3.0)
```

### Visual Example: Short Trade

```
    [Extreme Swing High] ←┐  SL (behind protected swing)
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
| Min R:R | `R:R >= min_risk_reward_ratio` | Skip if below |
| Min SL | `SL Distance >= min_sl_distance_pct` | Skip if too tight |
| Max TP | `TP Distance <= max_tp_distance_pct` | Cap TP if exceeded |
| Valid TP/SL | TP above entry (long) / below entry (short) | Skip if invalid |

### Trade Skip Reasons

| Reason | Description |
|--------|-------------|
| `no_liquidity_target` | No valid swing high/low found for TP |
| `rr_below_minimum` | R:R ratio < min_risk_reward_ratio |
| `sl_too_tight` | SL distance < min_sl_distance_pct |

---

## Benefits of This Approach

1. **Capped Risk** - Never risk more than configured percentage per trade
2. **Full Utilization** - Use full equity when SL is tight
3. **Automatic Scaling** - Position size adjusts based on market structure
4. **No Trade Rejection** - Wide stops are allowed (just smaller position)
5. **Simple Formula** - Easy to understand and verify

---

## Related Documentation

- [Entry, SL, TP](./entry-sl-tp.md)
- [Trailing Stop](./trailing-stop.md)
- [Trading Profiles](../guides/trading-profiles.md)
