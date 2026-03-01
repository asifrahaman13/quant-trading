# Pure SMC Architecture v3.4

This document describes the **Pure Smart Money Concept (SMC)** architecture of the Go-based trading engine implementing institutional SMC principles with CHOCH confirmation, FVG-based precise entry patterns, and HTF liquidity-based take profit targeting.

---

## Design Principles

### 1. **Pure SMC Implementation**
- **Higher Timeframe Context**: 4H market direction, HTF CHOCH detection, and liquidity zones (Services A & B)
- **Lower Timeframe Execution**: 5M SMC pattern detection and precise entries (Service C)
- **Institutional Risk Management**: SL placement beyond liquidity zones or SMC structures
- **HTF Liquidity TP**: Take profit at previous swing highs/lows (liquidity targets)
- **Minimum R:R Enforcement**: Trades skipped if R:R < 3.0 (configurable)

### 2. **Microservice Architecture**
- **Service Separation**: Each service has a single, focused responsibility
- **Redis Communication**: Asynchronous service communication via Redis pub/sub
- **MongoDB Persistence**: Trade signals and execution history for analytics
- **Config-Driven Behavior**: All SMC parameters controlled via YAML configuration

### 3. **Institutional Grade Quality**
- **Pattern Validation**: Rigorous SMC structure validation and zone overlap checking
- **HTF Liquidity Targeting**: TP set to previous swing points (institutional targets)
- **Enhanced Observability**: Comprehensive logging with symbol-level traceability
- **Modular Pipeline Architecture**: FVG detection uses composable filter/selector/calculator components

---

## Pure SMC Pipeline Architecture

```
┌─────────────────┐    ┌─────────────────┐    ┌─────────────────┐
│   Service A     │───▶│   Service B     │───▶│   Service C     │
│ 4H Direction    │    │ 4H Liquidity    │    │ 5M SMC Patterns │
│ Analysis        │    │ Zone Detection  │    │ & Execution     │
└─────────────────┘    └─────────────────┘    └─────────────────┘
         │                       │                       │
   Swing Structure         OB/FVG Zones            CHOCH + FVG
   + HTF CHOCH            + Liquidity Targets      Pattern Detection
         │                       │                       │
         └───────────────────────┼───────────────────────┘
                                 │
                         ┌───────▼────────┐
                         │     Redis      │
                         │  (Pub/Sub +    │
                         │   Key/Value)   │
                         └───────┬────────┘
                                 │
         ┌───────────────────────┼───────────────────────┐
         │                       │                       │
         ▼                       ▼                       ▼
┌─────────────────┐    ┌─────────────────┐    ┌─────────────────┐
│    MongoDB      │    │  Exchange API   │    │ Service D (Opt) │
│ Signal & Trade  │    │ Order Execution │    │ Order Manager   │
│  Persistence    │    │                 │    │ + Trailing SL   │
└─────────────────┘    └─────────────────┘    └─────────────────┘
```

### Data Flow Summary

1. **Service A**: Analyzes 4H swing structure + HTF CHOCH → Publishes market direction to Redis
2. **Service B**: Creates 4H liquidity zones (OB/FVG) + Liquidity targets (swing highs/lows) → Publishes to Redis  
3. **Service C**: Detects 5M SMC patterns (CHOCH + FVG) → Uses HTF liquidity for TP → Executes trades → Stores in MongoDB
4. **Service D**: Order management with trailing stop loss functionality

---

## Service A: Market Direction (4H Analysis)

### Architecture
- **Entry Point**: `cmd/service_direction/main.go`
- **Core Service**: `internal/services/direction/service.go`
- **Core Algorithms**: 
  - Swing detection: `internal/core/swing_analysis.go`
  - Market structure classification: swing subsequence analysis (LIS/LDS)
  - Candle utilities: `internal/core/candle.go`

### SMC Responsibilities
- **4H Context Analysis**: Fetch 4H candles for swing structure analysis
- **Swing Point Detection**: Identify significant swing highs and lows (50-candle lookback)
- **Market Structure Classification**: 
  - **Bullish**: Higher Highs (HH) + Higher Lows (HL) pattern
  - **Bearish**: Lower Highs (LH) + Lower Lows (LL) pattern  
  - **Ranged**: Mixed or sideways movement
- **HTF CHOCH Detection**: Detect trend reversals when structure is broken
- **Direction Publication**: Publish market bias to Redis for downstream services

### HTF CHOCH Detection Algorithm

**Purpose**: Detect Change of Character (trend reversal) on the 4H timeframe.

**Bearish → Bullish CHOCH:**
```
1. Find the LOWEST swing low (extreme point of bearish move)
2. Find the FIRST swing high that formed BEFORE this lowest low
3. Check if ANY candle AFTER the extreme low closed above this swing high
4. If yes → CHOCH detected, direction = BULLISH
5. Liquidation origin = Lowest swing low price
```

**Bullish → Bearish CHOCH:**
```
1. Find the HIGHEST swing high (extreme point of bullish move)
2. Find the FIRST swing low that formed BEFORE this highest high
3. Check if ANY candle AFTER the extreme high closed below this swing low
4. If yes → CHOCH detected, direction = BEARISH
5. Liquidation origin = Highest swing high price
```

### Configuration (`configs/service_direction.yaml`)
```yaml
swing_detection:
  lookback_period: 50        # Candles for swing analysis
  min_swing_distance: 2      # Minimum distance between swings
analysis:
  timeframe: "h"           # Higher timeframe context
  symbols: ["BTCUSDT", ...] # Monitored cryptocurrency pairs
```

### Redis Output Format
```json
{
  "symbol": "BTCUSDT",
  "direction": "bearish",     # bullish/bearish/ranged
  "confidence": 0.85,
  "swing_count": 12,
  "last_swing_high": 45000.0,
  "last_swing_low": 42000.0,
  "timestamp": "2026-02-07T10:00:00Z"
}
```

---

## Service B: Liquidity Zone Detection (4H Analysis)

### Architecture
- **Entry Point**: `cmd/service_liquidation/main.go`
- **Core Service**: `internal/services/liquidation/service.go`
- **Zone Generators**: `internal/services/liquidation/zone_generators.go`
- **Interfaces**: `internal/interfaces/services.go` (ZoneGenerator interfaces)
- **Core Algorithms**:
  - POI zone creation: `internal/core/poi_zones.go`
  - Order Block detection: `internal/core/pattern_detection.go`
  - Fair Value Gap detection: `internal/core/fvg_analysis.go`

### SMC Responsibilities
- **4H Liquidity Context**: Read market direction from Service A
- **Institutional Zone Identification**: Create POI zones where institutions are likely to react
- **Multi-Type Zone Generation**: Support for OTE (Fib), Order Block, and FVG zones (each toggleable)
- **Zone Validation**: Ensure minimum zone width and maximum zone count per symbol
- **Dynamic Zone Management**: Optional invalidation of outdated zones (currently disabled)

### Zone Generator Architecture (v4.0)

The liquidation service uses a modular, interface-based zone generation system:

```
CompositeZoneGenerator
├── OTEZoneGenerator (Fibonacci retracement zones)
├── OrderBlockZoneGenerator (HTF Order Block zones)
└── FVGZoneGenerator (HTF Fair Value Gap zones)
```

**Interfaces** (`internal/interfaces/services.go`):
```go
type ZoneGenerator interface {
    GenerateZones(candles []models.Candle, direction string, cfg ZoneGeneratorConfig) []models.LiquidationZone
}

type CompositeZoneGenerator interface {
    AddGenerator(generator ZoneGenerator)
    GenerateAllZones(candles []models.Candle, direction string, cfg ZoneGeneratorConfig) []models.LiquidationZone
}
```

### Zone Types

#### 1. OTE Zones (Optimal Trade Entry - Fibonacci)
- **Purpose**: Premium/discount zones based on Fibonacci retracement
- **Levels**: 0.618 - 0.786 (configurable via `fib_low` and `fib_high`)
- **Toggle**: `ote_zones_enabled: true`

#### 2. Order Block Zones
- **Purpose**: Last opposing candle before a strong impulse move
- **Detection**: Uses `core.DetectOrderBlocks()` with configurable parameters
- **Toggle**: `order_block_zones_enabled: true`
- **Config**:
  - `order_block_min_candles: 3` (minimum candles for impulse)
  - `order_block_max_age_candles: 50` (maximum age)
  - `order_block_min_strength: 0.3` (minimum strength threshold)

#### 3. FVG Zones (Fair Value Gap)
- **Purpose**: Price imbalances where institutions may return
- **Detection**: Uses `core.FindFairValueGaps()` with ATR-based filtering
- **Toggle**: `fvg_zones_enabled: true`
- **Config**: `fvg_min_gap_atr_pct: 0.30` (30% of ATR minimum gap)

### Configuration (`configs/service_liquidation.yaml`)
```yaml
smart_money_liquidation:
  # Zone Type Toggles
  ote_zones_enabled: true
  order_block_zones_enabled: true
  fvg_zones_enabled: true
  
  # OTE (Fibonacci) Settings
  fib_low: 0.618
  fib_high: 0.786
  
  # Order Block Settings
  order_block_min_candles: 3
  order_block_max_age_candles: 50
  order_block_min_strength: 0.3
  
  # FVG Settings
  fvg_min_gap_atr_pct: 0.30

poi_zones:
  fibonacci_levels: [0.236, 0.382, 0.5, 0.618, 0.786]
  min_zone_width_pct: 0.5
  max_zones_per_symbol: 5
  zone_ttl_hours: 48
zone_invalidation:
  enabled: false
```

### Redis Output Format
```json
{
  "symbol": "BTCUSDT", 
  "direction": "bearish",
  "zones": [
    {
      "type": "resistance",
      "zone_type": "ote",
      "high": 45000.0,
      "low": 44500.0,
      "fibonacci_level": 61.8
    },
    {
      "type": "resistance",
      "zone_type": "order_block",
      "high": 44800.0,
      "low": 44600.0,
      "strength": 0.75
    },
    {
      "type": "resistance",
      "zone_type": "fvg",
      "high": 44700.0,
      "low": 44550.0,
      "gap_size_atr_pct": 0.45
    }
  ],
  "timestamp": "2026-02-07T10:00:00Z"
}
```

---

## Service C: SMC Pattern Execution (5M Analysis)

### Architecture
- **Entry Point**: `cmd/service_execution/main.go`  
- **Core Service**: `internal/services/execution/service.go`
- **Core Algorithms**:
  - **Pure SMC Patterns**: `internal/core/pattern_detection.go`
    - CHOCH (Change of Character) detection with Lower High/Higher Low confirmation
    - Fair Value Gap analysis with modular pipeline
  - **Order Block Detection**: `internal/core/orderblock.go`
    - Impulsive move tracking with displacement validation
  - **FVG Detection Pipeline**: `internal/core/fvg_detection.go`
    - Modular filter/selector/calculator architecture
  - **Candlestick Patterns**: `internal/core/candlestick_patterns.go`
    - LTF confirmation patterns (Engulfing, Morning/Evening Star, Tweezer, Three Soldiers/Crows)
  - **Zone Validation**: Pattern overlap checking with 4H liquidity zones
  - **Risk Management**: HTF liquidity-based TP with minimum R:R enforcement

### SMC Pattern Detection Flow

#### 1. CHOCH (Change of Character) - v3.4 with Confirmation
**Purpose**: Confirm 5M structure change alignment with 4H direction using correct SMC principles

**Algorithm**:
```go
1. For BEARISH HTF: Find HIGHEST swing point in choch_analysis_candles (480 candles)
2. Find FIRST swing LOW prior to that highest swing point
3. Find FIRST candle after highest swing that breaks below the swing low  
4. Validate: First break must be within choch_max_age_candles (150 candles = 12.5hrs)
5. Confirmation: Look for LOWER HIGH after break (buyers losing power)
6. Result: If valid + confirmed → CHOCH confirmed, else rejected

For BULLISH HTF: Same logic but LOWEST swing → FIRST swing HIGH → break above → HIGHER LOW confirmation
```

**Key Principles**:
- **First Break Only**: Once a swing is broken, subsequent breaks are ignored
- **Extreme Swing Reference**: SL placed behind highest/lowest swing (not target swing)
- **Age Validation**: Only recent breaks (within max_age) are valid
- **Lower High/Higher Low Confirmation**: Validates reversal momentum

**Configuration**:
```yaml
choch_enabled: true                          # Enable CHOCH detection
choch_candles: 500                           # Candles to fetch for 5M analysis  
choch_analysis_candles: 480                  # Candles to analyze for extremes
choch_max_age_candles: 150                   # Maximum age of first break (12.5hrs on 5M)
choch_swing_lookback: 5                      # Swing point validation lookback
choch_confirmation_enabled: true             # Enable Lower High/Higher Low confirmation
choch_require_liquidation_zone_touch: true   # Require break in zone
```

#### 2. Fair Value Gap (FVG) Detection - PRIMARY ENTRY
**Purpose**: Identify gap-based entry opportunities with modular pipeline architecture

**Pipeline Architecture**:
```go  
1. FVG Filters (applied in sequence)
   ├── TimingFilter: FVG must be within timing window (extreme swing → last closed candle)
   ├── DirectionFilter: FVG direction must match trade side
   └── ZoneOverlapFilter: FVG must overlap liquidation zone (when enabled)

2. Entry Calculator
   └── DefaultEntryCalculator: 60% into FVG (configurable)

3. Entry Validator
   └── OptimalZoneEntryValidator: Entry must be within premium/discount zone
       - Long: entry <= zoneHigh (buying at discount)
       - Short: entry >= zoneLow (selling at premium)

4. Stop Loss Calculator
   └── SwingBasedStopLossCalculator: SL behind protected swing

5. Output: ALL valid FVGs with entry/SL (multi-zone strategy)
```

**Configuration**:
```yaml
fvg_enabled: true                            # Enable Fair Value Gap detection
fvg_entry_level_pct: 0.60                    # 60% mitigation into FVG
fvg_min_gap_atr_pct: 0.70                    # Minimum gap size (70% of ATR)
fvg_require_liquidation_zone_touch: false    # Zone overlap not required
```

**Note**: ALL valid FVGs are published to Redis. The execution service monitors all zones and enters when price reacts to any of them.

#### 3. Order Block Detection (SECONDARY - Currently Disabled)
**Purpose**: Detect 3-candle institutional formations for precise 50% mitigation entries

**Configuration**:
```yaml
order_block_enabled: false          # Currently disabled
order_block_min_candles: 3          # 3-candle minimum formation
order_block_max_age_candles: 100    # Maximum age for relevance
order_block_entry_level_pct: 0.50   # 50% mitigation entry
```

### Risk Management System

#### Stop Loss Placement
**Two institutional SL approaches**:

1. **Pattern-Based SL** (`sl_type: "behind_candle"`) - DEFAULT
   ```go
   // Tighter structure-specific stops
   CHOCH SL:      Protected Swing ± 0.2%
   FVG SL:        Behind protected swing from CHOCH ± 0.2%
   ```

2. **Liquidity Zone SL** (`sl_type: "liquidity_zone"`)
   ```go
   // Safer institutional stops
   Long SL:  Zone.Low × (1 - 0.2%)
   Short SL: Zone.High × (1 + 0.2%)
   ```

#### Take Profit Calculation - HTF Liquidity Targets
**TP is set to previous HTF swing points (liquidity targets), NOT fixed multipliers**:

```go
// For LONG trades: TP = nearest swing HIGH above entry (sell-side liquidity)
// For SHORT trades: TP = nearest swing LOW below entry (buy-side liquidity)

func calculateTP(direction string, entryPrice float64, liquidityTargets *LiquidityTargets) float64 {
    if direction == "long" {
        // Find nearest swing high above entry
        for _, target := range liquidityTargets.SellSideLiquidity {
            if target.Price > entryPrice {
                return target.Price
            }
        }
    } else {
        // Find nearest swing low below entry
        for _, target := range liquidityTargets.BuySideLiquidity {
            if target.Price < entryPrice {
                return target.Price
            }
        }
    }
    return 0 // No valid target
}
```

**Minimum R:R Enforcement**:
```yaml
risk_management:
  min_risk_reward_ratio: 3.0    # TP must be >= 3x SL distance
  max_sl_distance_pct: 7.0      # Skip trades with SL > 7%
  min_sl_distance_pct: 0.2      # Skip noise trades with SL < 0.2%
  max_tp_distance_pct: 20.0     # Skip if no target within 20%
```

**Trade Skip Reasons**:
- `no_liquidity_target`: No valid swing high/low found for TP
- `rr_below_minimum`: R:R ratio < min_risk_reward_ratio
- `sl_exceeds_cap`: SL distance > max_sl_distance_pct
- `sl_too_tight`: SL distance < min_sl_distance_pct

### Trade Prioritization

```yaml
priority_type: "fill_rate"  # Options: "expectancy" or "fill_rate"
```

| Priority Type | Description |
|---------------|-------------|
| `fill_rate` | Entry price closest to current price (higher fill probability) |
| `expectancy` | Highest TP distance % (higher potential profit) |

### Configuration (`configs/service_execution.yaml`)
```yaml
strategy:
  smart_money_execution:
    # Pattern Detection
    choch_enabled: true
    fvg_enabled: true
    order_block_enabled: false      # Currently disabled
    
    # FVG Configuration
    fvg_entry_level_pct: 0.60       # 60% mitigation into FVG
    fvg_min_gap_atr_pct: 0.70       # 70% of ATR minimum
    fvg_require_liquidation_zone_touch: false
    
    # Execution Settings
    execution_timeframe: "5m"
    order_type: "limit"
    priority_type: "fill_rate"
    
    # Risk Management
    sl_type: "behind_candle"        # SL behind protected swing
    sl_buffer_percent: 0.002        # 0.2% buffer
    trade_amount_usdt: 90.0
```

### MongoDB Signal Storage
```json
{
  "symbol": "BTCUSDT",
  "direction": "short",  
  "pattern": "order_block",
  "entry_price": 44750.0,
  "stop_loss": 45100.0,
  "take_profit": 44050.0,
  "zone_type": "resistance",
  "zone_low": 44500.0,
  "zone_high": 45000.0,
  "structure_high": 44800.0,    # Pattern-specific bounds
  "structure_low": 44700.0,     # Pattern-specific bounds
  "structure_range": 100.0,     # Pattern width
  "market_structure": "bearish",
  "timestamp": "2026-02-07T15:30:00Z"
}
```

---

## Service D: Order Manager

### Architecture
- **Entry Point**: `cmd/service_order_manager/main.go`
- **Core Service**: `internal/services/order_manager/service.go`
- **Integration**: CoinDCX authenticated orders API

### Responsibilities  
- **Stale Order Cleanup**: Cancel open limit orders older than configured threshold
- **Trailing Stop Loss**: Dynamically adjust SL as trade moves in profit
- **Safety Net**: Prevent accumulation of unfilled orders on exchange
- **Configurable Intervals**: Default 5-minute cleanup cycles

### Trailing Stop Loss Algorithm

The order manager implements trailing stop loss for active positions:

**For Bullish (Long) Positions:**
```
1. Activation: Price must move at least 30% of distance to TP in favor
2. Trigger: When price breaks a higher high
3. New SL: Placed below the HIGHEST swing low (tightest possible)
4. Validation: New SL must be better than current SL (higher for longs)
```

**For Bearish (Short) Positions:**
```
1. Activation: Price must move at least 30% of distance to TP in favor
2. Trigger: When price breaks a lower low
3. New SL: Placed above the LOWEST swing high (tightest possible)
4. Validation: New SL must be better than current SL (lower for shorts)
```

**Configuration** (`configs/service_order_manager.yaml`):
```yaml
trailing_sl:
  enabled: true
  activation_pct: 0.30              # 30% of TP distance
  swing_lookback: 5                 # Candles for swing detection
  dry_run: false                    # Set true to log without API calls
```

---

## Configuration System

### Deep-Merge Architecture
- **Base Configuration**: `configs/shared.yaml` (TP multipliers, common settings)
- **Service-Specific**: `configs/service_{direction,liquidation,execution,order_manager}.yaml` (service-specific overrides)
- **Merge Behavior**: Service configs deep-merge with shared config at runtime

### Example Merge
```yaml
# configs/shared.yaml (base)
tp_multiplier_by_pattern:
  choch:
    enabled: true
    default_multiplier: 2.5

# configs/service_execution.yaml (override)  
strategy:
  smart_money_execution:
    choch_enabled: true        # Service-specific setting

# Runtime Result (merged)
# Execution Service gets both TP multipliers AND execution settings
```

---

## Data Storage & Communication

### Redis Architecture
**Key-Value Storage + Pub/Sub**:
- **Direction Data**: `smc:direction:{symbol}` (Service A → Service B)
- **Liquidation Zones**: `smc:liquidation:{symbol}` (Service B → Service C)  
- **Execution Payloads**: `smc:execution:{symbol}` (Service C output)
- **TTL Management**: Auto-expiring keys prevent stale data consumption

### MongoDB Collections
- **Signals**: SMC pattern detections with entry/exit levels
- **Trades**: Executed trade records with exchange order details
- **Analytics**: Performance metrics and trade statistics

---

## CLI Validation Tools

### SMC Validation Suite (`cmd/`)
- **`validate_step1_direction`**: Test 4H direction detection on single symbol
- **`validate_step2_liquidation`**: Test 4H liquidity zone creation  
- **`validate_step3_execution`**: Test 15M SMC pattern detection (safe mode)
- **`monitor_services`**: Real-time monitoring of all service health
- **`check_service_config`**: Configuration validation and testing

### Development Tools  
- **`fetch_market_details`**: Fetch and update market instrument details from CoinDCX
- **`market_precision`**: Generate CoinDCX market specifications
- **`parity_check`**: Compare outputs between different implementations
- **`backtest_simple`**: Historical pattern detection backtesting

---

## Performance & Scalability

### Execution Metrics (v3.1 Optimized)
- **Scan Frequency**: 180-second cycles (increased from 120s for better performance)
- **Symbol Coverage**: 396 cryptocurrency pairs monitored
- **API Call Optimization**: 396 calls per cycle (50% reduction from 792 calls)
- **Concurrency**: 50 worker goroutines (83% reduction from 300)
- **Pattern Detection Rate**: 15-30 SMC patterns detected per cycle
- **Trade Execution Rate**: 1-5 trades per hour (market-dependent)

### Resource Optimization
- **Unified Candle Fetching**: Single API call per symbol (eliminated redundant CHOCH + general candle calls)
- **Worker Pool Management**: Reduced from 300 to 50 concurrent workers for better stability
- **Memory Efficiency**: Reuse CHOCH candles for all pattern detection (Order Block, FVG)
- **Configuration Cleanup**: Removed unused `candles_required` and `analysis_candles` settings
- **API Rate Limiting**: Built-in rate limiting for CoinDCX API calls

### CHOCH Algorithm Performance Impact
- **First Break Logic**: Eliminates redundant swing point processing after initial break
- **Swing Point Caching**: Efficient swing point detection with configurable lookback
- **Age Validation**: Early exit when breaks are too old (prevents unnecessary processing)
- **Debug Logging**: Structured logging with symbol context for better troubleshooting

### Observability  
- **Structured Logging**: JSON-formatted logs with symbol-level tracing
- **Performance Monitoring**: Cycle duration and pattern detection metrics
- **Error Tracking**: Comprehensive error logging with context preservation
- **Debug Mode**: Detailed pattern detection analysis for troubleshooting

---

## Docker & Deployment

### Container Architecture
- **Multi-stage Dockerfiles**: Optimized builds for each service in `cmd/*/Dockerfile`
- **Development Mode**: Air hot-reload for rapid development

### Environment Configuration
```dockerfile
# Backend Services
ENV COINDCX_API_KEY=...
ENV COINDCX_SECRET_KEY=...
ENV REDIS_URL=redis://redis:6379
ENV MONGODB_URL=mongodb://mongo:27017
```

### Service Dependencies
```yaml
# Docker Compose Example
services:
  redis:        # Required for service communication
  mongodb:      # Required for trade persistence  
  direction:    # 4H direction analysis
  liquidation:  # 4H liquidation zones
  execution:    # 15M SMC execution
  order_manager: # Order management + trailing SL
```

---

## Security & Risk Management

### Exchange Integration Security
- **API Key Management**: Environment-based credential storage
- **Request Signing**: HMAC-SHA256 signature verification for CoinDCX
- **Rate Limiting**: Built-in protection against API rate limits
- **Order Validation**: Multiple validation layers before order placement

### Financial Risk Controls
- **Position Sizing**: Fixed $10 USDT per trade
- **Risk Capping**: Automatic skip of trades exceeding 3% SL distance
- **SL/TP Validation**: Exchange-compatible SL/TP placement validation
- **Order Cleanup**: Automatic cancellation of stale limit orders
- **Trailing Stop Loss**: Dynamic SL adjustment for profitable positions

### Operational Security
- **Configuration Validation**: Runtime validation of all YAML configurations
- **Pattern Validation**: Rigorous SMC structure validation before trade execution
- **Logging**: Comprehensive audit trail of all decisions and executions
- **Monitoring**: Real-time alerting for system health and trade execution

---

This Pure SMC v3.4 architecture implements institutional-grade Smart Money Concepts with precision entry techniques, HTF liquidity-based take profit targeting, and scalable microservices infrastructure.

### Recent Updates (v3.5)
- **Multi-Zone Entry Strategy**: ALL valid FVGs and Order Blocks are now published to Redis
- **Removed FVG Selection**: No more `fvg_selection_strategy` - all zones are monitored
- **Execution Service**: Monitors all published zones and enters when price reacts to any
- **Higher Fill Rate**: Multiple entry opportunities across all valid imbalances

### Previous Updates (v3.4)
- **HTF Liquidity-Based TP**: TP now set to previous swing highs/lows (liquidity targets) instead of fixed multipliers
- **Minimum R:R Enforcement**: Trades skipped if R:R < 3.0 (configurable via `min_risk_reward_ratio`)
- **5M Execution Timeframe**: Changed from 15M to 5M for faster CHOCH/FVG detection
- **CHOCH Confirmation**: Added Lower High/Higher Low validation after break
- **FVG Zone Overlap**: Made optional via `fvg_require_liquidation_zone_touch: false`
- **Order Block**: Disabled by default (`order_block_enabled: false`)
- **Trade Prioritization**: Added `priority_type` setting ("fill_rate" or "expectancy")

### Previous Updates (v3.3)
- **FVG as Primary Entry**: FVG and Order Block are the primary entry methods
- **FVG Detection Pipeline**: Modular architecture with filters, calculators, and validators
- **FVG Timing Window**: Extended from CHOCH break to last closed candle (ignoring developing candle)
- **FVG Entry Validation**: Entry price must be within optimal zone (premium/discount)
- **60% FVG Mitigation**: Entry at 60% into FVG (configurable via `fvg_entry_level_pct`)
- **Code Organization**: FVG interfaces in `internal/interfaces/services.go`, models in `internal/models/fvg.go`
- **Trailing Stop Loss**: Order manager now supports dynamic SL adjustment using tightest swing points

### Previous Updates (v3.2)
- **HTF CHOCH Algorithm Fix**: Now uses FIRST swing before extreme (not most recent) and checks ANY candle after extreme (not just current candle)
- **Zone Entry Validation**: Added premium/discount validation - Long entries must be ≤ zone high, Short entries must be ≥ zone low
- **Latest Swing Point for SL**: Entry patterns now use the latest swing point before pattern candle for tighter risk management
