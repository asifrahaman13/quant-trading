# Position Sizing & Risk Parameters

## HTF Liquidity-Based TP Calculation

**Purpose**: Set take profit at previous HTF swing points (liquidity targets) rather than fixed multipliers.

The system uses institutional SMC principles for TP targeting:

```
TP Calculation Flow:
1. Liquidation Service generates liquidity targets from 4H swing points
2. For LONG trades: TP = nearest swing HIGH above entry (sell-side liquidity)
3. For SHORT trades: TP = nearest swing LOW below entry (buy-side liquidity)
4. Validate R:R meets minimum threshold (default: 3.0)
5. Skip trade if no valid liquidity target found
```

### Visual Example: Long Trade TP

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

### Visual Example: Short Trade TP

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

## Minimum Risk:Reward Enforcement

**Critical Rule**: Trades are SKIPPED if the R:R ratio doesn't meet the minimum threshold.

```yaml
# configs/shared.yaml
risk_management:
  min_risk_reward_ratio: 3.0    # TP must be >= 3x SL distance
  max_sl_distance_pct: 7.0      # Skip trades with SL > 7% from entry
  min_sl_distance_pct: 0.2      # Skip noise trades with SL < 0.2%
  max_tp_distance_pct: 20.0     # Skip if no target within 20%
```

### Trade Skip Reasons

| Reason | Description |
|--------|-------------|
| `no_liquidity_target` | No valid swing high/low found for TP |
| `rr_below_minimum` | R:R ratio < min_risk_reward_ratio |
| `sl_exceeds_cap` | SL distance > max_sl_distance_pct |
| `sl_too_tight` | SL distance < min_sl_distance_pct |
| `tp_too_far` | TP distance > max_tp_distance_pct |

---

## Implementation Details

```go
// calculateSLTP in execution/service.go
func (s *Service) calculateSLTP(
    direction string,
    entryPrice float64,
    protectedSwing float64,
    liquidityTargets *repository.LiquidityTargets,
) (slPrice, tpPrice, riskReward float64, tpSource string, err error) {
    
    // 1. Calculate SL behind protected swing
    slPrice = calculateSL(direction, protectedSwing, slBuffer)
    slDistance := math.Abs(entryPrice - slPrice)
    
    // 2. Find TP from liquidity targets
    var tpTarget *repository.LiquidityTarget
    if direction == "long" {
        // Find nearest swing HIGH above entry
        for _, target := range liquidityTargets.SellSideLiquidity {
            if target.Price > entryPrice {
                tpTarget = &target
                break
            }
        }
    } else {
        // Find nearest swing LOW below entry
        for _, target := range liquidityTargets.BuySideLiquidity {
            if target.Price < entryPrice {
                tpTarget = &target
                break
            }
        }
    }
    
    // 3. Validate R:R
    if tpTarget == nil {
        return 0, 0, 0, "", errors.New("no_liquidity_target")
    }
    
    tpDistance := math.Abs(tpTarget.Price - entryPrice)
    riskReward = tpDistance / slDistance
    
    if riskReward < minRiskRewardRatio {
        return 0, 0, 0, "", fmt.Errorf("rr_below_minimum:%.1f<%.1f", riskReward, minRiskRewardRatio)
    }
    
    return slPrice, tpTarget.Price, riskReward, "liquidity_target", nil
}
```

---

## Trade Prioritization

When multiple valid trades are available, the system prioritizes by:

```yaml
# configs/service_execution.yaml
priority_type: "fill_rate"  # Options: "expectancy" or "fill_rate"
```

| Priority Type | Description |
|---------------|-------------|
| `fill_rate` | Entry price closest to current price (higher fill probability) |
| `expectancy` | Highest TP distance % (higher potential profit) |

---

## Algorithm Validation

### Real Trading Examples

#### Example 1: THETAUSDT (Rejected)

```
Market Direction: Bearish HTF
Extreme Swing (HIGHEST): 0.2158 @ Index 235 (16:30:00)
Target Swing (swing LOW): 0.2129 @ Index 228 (15:55:00)
First Break: 0.2063 @ Index 250 (12:50:00)
Age Check: 247 candles ago (> max_age: 7)
Result: REJECTED ❌ (too old)
```

#### Example 2: 1000000MOGUSDT (Rejected)

```
Market Direction: Bearish HTF
Extreme Swing (HIGHEST): 0.1717 @ Index 295 (21:45:00)
Target Swing (swing LOW): 0.1642 @ Index 255 (18:25:00)  
First Break: 0.1636 @ Index 296 (21:50:00)
Age Check: 202 candles ago (> max_age: 7)
Result: REJECTED ❌ (too old)
```

#### Example 3: Valid CHOCH (Hypothetical)

```
Market Direction: Bullish HTF  
Extreme Swing (LOWEST): 44500.0 @ Index 180 (14:30:00)
Target Swing (swing HIGH): 44800.0 @ Index 175 (14:05:00)
First Break: 44850.0 @ Index 195 (15:15:00)  
Age Check: 5 candles ago (< max_age: 7)
Result: CONFIRMED ✅

Trade Setup:
- Entry: 44850.0 (break price)
- SL: 44450.0 (behind LOWEST swing + buffer)  
- Direction: Long (bullish CHOCH)
```

---

## Related Documentation

- [SMC Overview](./smc-overview.md)
- [Entry, SL, TP](./smc-entry-sl-tp.md)
- [Configuration](./smc-configuration.md)
