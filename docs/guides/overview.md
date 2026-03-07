# SMC Trading System Overview

**Complete SMC trading system with microservices architecture, implementing institutional-grade CHOCH detection, Fair Value Gap analysis, and HTF liquidity-based take profit targeting.**

---

## Documentation Index

| Document | Description |
|----------|-------------|
| [Overview](./smc-overview.md) | System architecture and core SMC principles (this file) |
| [Direction Service](./smc-direction-service.md) | Market direction detection (4H timeframe) |
| [Liquidation Service](./smc-liquidation-service.md) | Liquidity zone detection and targets (4H timeframe) |
| [Execution Service](./smc-execution-service.md) | Pattern execution and trade entry (5M timeframe) |
| [CHOCH Algorithm](./smc-choch-algorithm.md) | Change of Character detection logic |
| [FVG Algorithm](./smc-fvg-algorithm.md) | Fair Value Gap detection and selection |
| [Order Block Algorithm](./smc-orderblock-algorithm.md) | Order Block detection, invalidation, and impulsive move tracking |
| [Candlestick Patterns](./smc-candlestick-patterns.md) | LTF confirmation patterns (Engulfing, Star, Tweezer, Soldiers/Crows) |
| [Entry, SL, TP](./smc-entry-sl-tp.md) | Entry price, stop loss, and take profit calculation |
| [Risk Management](./smc-risk-management.md) | R:R validation and trade filtering |
| [Configuration](./smc-configuration.md) | Complete configuration reference |

---

## System Architecture

**Pure SMC Strategy**: Higher Timeframe Context (4H) + Lower Timeframe Execution (5M)

```
4H Analysis (Service A + B):        5M Execution (Service C):
├── Market Direction Detection  →   ├── CHOCH Confirmation (Required)
├── HTF CHOCH Detection         →   ├── FVG Detection (60% Entry) 
├── Liquidity Zone Identification → ├── Order Block Detection (50% Entry)
├── Liquidity Targets (TP)      →   └── Precise Limit Order Execution
└── Zone Validation             →   
```

### Core SMC Principles

- **4H Context**: Market direction, HTF CHOCH detection, and institutional liquidity zones
- **5M Precision**: Structure change confirmation and precise entries  
- **SMC Entries**: 60% FVG mitigation, 50% Order Block mitigation
- **Institutional SL**: Behind extreme swing points (CHOCH reference)
- **HTF Liquidity TP**: Take profit at previous HTF swing highs/lows (liquidity targets)
- **Minimum R:R Enforcement**: Trades skipped if R:R < 3.0 (configurable)

---

## Service Overview

### Service A: Direction Service (4H)

Determines market bias using swing point analysis and market structure detection.

- Swing point detection with manipulation filtering
- LIS/LDS (Longest Increasing/Decreasing Subsequence) analysis
- Cascade detection for trend confirmation
- HTF CHOCH detection for structure changes

**See**: [Direction Service Documentation](./smc-direction-service.md)

### Service B: Liquidation Service (4H)

Identifies institutional liquidity zones and targets.

- Order Block zone detection
- FVG zone detection
- Liquidity targets for take profit calculation
- Zone validation and filtering

**See**: [Liquidation Service Documentation](./smc-liquidation-service.md)

### Service C: Execution Service (5M)

Executes trades based on SMC patterns within HTF context.

- CHOCH confirmation on lower timeframe
- FVG entry detection (60% mitigation)
- Order Block entry detection (50% mitigation)
- Precise limit order placement

**See**: [Execution Service Documentation](./smc-execution-service.md)

---

## Complete SMC Integration Flow

```
1. Market Analysis (Service A) → Direction: Bearish/Bullish
2. Liquidation Zone Detection (Service B) → Zones: Support/Resistance
3. CHOCH Detection (Service C):
   ├─ Find Extreme Swing Point (highest SH / lowest SL)
   ├─ Find Previous Same-Type Swing (SH before SH / SL before SL)
   ├─ Find External Level (lowest between SHs / highest between SLs)
   ├─ Detect First Break (candle CLOSE beyond external level)
   └─ Validate Timing (max age check)
4. FVG Analysis (if CHOCH confirmed):
   ├─ Find all FVGs in candle history
   ├─ Apply FVG Filters (timing, direction, zone overlap)
   ├─ Select Best FVG (first or last based on strategy)
   ├─ Calculate Entry Price (60% mitigation)
   ├─ Validate Entry vs Zone (premium/discount)
   └─ Calculate Stop Loss (behind protected swing)
5. Order Execution:
   ├─ Place Limit Order at Entry Price
   ├─ Set Stop Loss behind Extreme Swing Point
   └─ Monitor for Fill and Management
```

---

## Technical Implementation Files

### Core Pattern Detection

| File | Description |
|------|-------------|
| `internal/core/pattern_detection.go` | CHOCH + FVG + OB integration orchestrator |
| `internal/core/orderblock.go` | Order Block detection with impulsive move tracking |
| `internal/core/fvg_analysis.go` | Core FVG detection and gap testing |
| `internal/core/fvg_detection.go` | FVG detection pipeline with modular components |
| `internal/core/candlestick_patterns.go` | LTF confirmation patterns (Engulfing, Star, Tweezer, Soldiers/Crows) |
| `internal/core/swing_analysis.go` | Swing point detection algorithms |

### Interfaces

| File | Description |
|------|-------------|
| `internal/interfaces/services.go` | Service, pattern detector, and FVG interfaces |
| `internal/interfaces/exchange.go` | Exchange API interfaces |
| `internal/interfaces/repository.go` | Repository interfaces |

### Models

| File | Description |
|------|-------------|
| `internal/models/fvg.go` | FVG data structures |
| `internal/models/pattern.go` | Pattern result structures |
| `internal/models/liquidation.go` | Liquidation zone and liquidity target models |
| `internal/models/order_manager.go` | Order manager data structures |

### Services

| File | Description |
|------|-------------|
| `internal/services/direction/service.go` | Direction detection with HTF CHOCH |
| `internal/services/liquidation/service.go` | Liquidation zone and liquidity target generation |
| `internal/services/liquidation/zone_generators.go` | Modular zone generators (OTE, OB, FVG) |
| `internal/services/execution/service.go` | Trade execution with LTF confirmation |
| `internal/services/order_manager/service.go` | Order management and trailing SL |

### Repository

| File | Description |
|------|-------------|
| `internal/repository/redis.go` | Redis data structures including LiquidityTargets |

### Configuration Files

| File | Description |
|------|-------------|
| `configs/service_execution.yaml` | Execution service configuration |
| `configs/service_liquidation.yaml` | Liquidation service configuration |
| `configs/shared.yaml` | Shared configuration (risk management, direction cascade, symbols) |

---

## Related Documentation

- [Architecture Overview](./architecture.md) - System architecture and service communication
- [Multi-Exchange Support](./multi-exchange.md) - Exchange integration details
