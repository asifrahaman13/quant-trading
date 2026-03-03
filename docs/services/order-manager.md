# Order Manager Service

The Order Manager Service handles position management, including trailing stop-loss updates, take-profit adjustments, and position monitoring.

## Overview

The Order Manager runs independently to manage open positions:

1. **Monitors** open positions from the exchange
2. **Updates** trailing stop-loss based on price movement
3. **Manages** partial take-profits at predefined levels
4. **Tracks** position performance and risk metrics

## Configuration

```yaml
service:
  name: order_manager
  log_level: info

order_manager:
  poll_interval: 5s
  
  trailing_stop:
    enabled: true
    activation_percent: 0.5    # Activate after 0.5% profit
    trail_percent: 0.3         # Trail by 0.3%
    
  partial_tp:
    enabled: true
    levels:
      - percent: 50            # Close 50% at first target
        target_rr: 1.0         # At 1:1 risk-reward
      - percent: 30            # Close 30% at second target
        target_rr: 2.0         # At 2:1 risk-reward
```

## Trailing Stop-Loss

The trailing stop mechanism:

1. **Activation**: TSL activates when position reaches `activation_percent` profit
2. **Trailing**: Stop-loss trails price by `trail_percent`
3. **Lock-in**: Never moves stop-loss backwards (only in profit direction)

### Example

For a LONG position:
- Entry: $100
- Initial SL: $98
- Activation at 0.5%: $100.50
- When price hits $101, TSL moves to $100.70 (trailing by 0.3%)

## Partial Take-Profits

Scales out of positions at predefined levels:

```
Position: 1.0 BTC LONG @ $100
Initial SL: $98 (2% risk = $2)

Level 1 (1:1 RR at $102):
  - Close 50% (0.5 BTC)
  - Lock profit: $1

Level 2 (2:1 RR at $104):
  - Close 30% (0.3 BTC)
  - Lock profit: $1.20

Remaining 20% runs with trailing stop
```

## Redis Integration

Stores active trade data:

```json
{
  "position_id": "abc123",
  "symbol": "BTCUSDT",
  "side": "long",
  "entry_price": 65000,
  "current_sl": 64500,
  "tsl_active": true,
  "partial_closes": [
    {"level": 1, "price": 65650, "qty": 0.5}
  ]
}
```

## Running the Service

```bash
make order-manager
# or
go run ./cmd/service_order_manager --config ./configs/service_order_manager.yaml
```

## Position Lifecycle

```
Entry → Monitor → TSL Activation → Partial TP → Trail → Exit
  │                    │               │          │       │
  └─ Initial SL        └─ Move SL      └─ Scale   └─ Lock └─ Final
                          to BE           out        profit   close
```

## Safety Features

- **Max Slippage**: Rejects orders with excessive slippage
- **Position Limits**: Enforces maximum position size per symbol
- **Rate Limiting**: Prevents excessive API calls to exchange
- **Error Recovery**: Automatic retry with exponential backoff
