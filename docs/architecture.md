# Pure SMC Architecture v3.3

This document describes the **Pure Smart Money Concept (SMC)** architecture of the Go-based trading engine implementing institutional SMC principles with CHOCH confirmation and FVG-based precise entry patterns.

---

## Design Principles

### 1. **Pure SMC Implementation**
- **Higher Timeframe Context**: 4H market direction and liquidity zones (Services A & B)
- **Lower Timeframe Execution**: 15M SMC pattern detection and precise entries (Service C)
- **Institutional Risk Management**: SL placement beyond liquidity zones or SMC structures
- **60% Mitigation Entries**: True SMC entries at Fair Value Gap optimal levels

### 2. **Microservice Architecture**
- **Service Separation**: Each service has a single, focused responsibility
- **Redis Communication**: Asynchronous service communication via Redis pub/sub
- **MongoDB Persistence**: Trade signals and execution history for analytics
- **Config-Driven Behavior**: All SMC parameters controlled via YAML configuration

### 3. **Institutional Grade Quality**
- **Pattern Validation**: Rigorous SMC structure validation and zone overlap checking
- **Adaptive Risk Management**: TP multipliers based on actual SL distance percentage
- **Enhanced Observability**: Comprehensive logging with symbol-level traceability
- **Modular Pipeline Architecture**: FVG detection uses composable filter/selector/calculator components

---

## Pure SMC Pipeline Architecture

```
┌─────────────────┐    ┌─────────────────┐    ┌─────────────────┐
│   Service A     │───▶│   Service B     │───▶│   Service C     │
│ 4H Direction    │    │ 4H Liquidity    │    │ 15M SMC Patterns│
│ Analysis        │    │ Zone Detection  │    │ & Execution     │
└─────────────────┘    └─────────────────┘    └─────────────────┘
         │                       │                       │
   Swing Structure         Fibonacci POIs           CHOCH + FVG
   Classification          Support/Resistance       Pattern Detection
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

1. **Service A**: Analyzes 4H swing structure → Publishes market direction to Redis
2. **Service B**: Creates 4H liquidity zones from Fibonacci levels → Publishes POI zones to Redis  
3. **Service C**: Detects 15M SMC patterns (CHOCH + FVG) within zones → Executes trades → Stores signals in MongoDB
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

## Service C: SMC Pattern Execution (15M Analysis)

### Architecture
- **Entry Point**: `cmd/service_execution/main.go`  
- **Core Service**: `internal/services/execution/service.go`
- **Core Algorithms**:
  - **Pure SMC Patterns**: `internal/core/pattern_detection.go`
    - CHOCH (Change of Character) detection
    - Fair Value Gap analysis with modular pipeline
  - **FVG Detection Pipeline**: `internal/core/fvg_detection.go`
    - Modular filter/selector/calculator architecture
  - **Zone Validation**: Pattern overlap checking with 4H liquidity zones
  - **Risk Management**: Adaptive SL/TP calculation based on pattern type

### SMC Pattern Detection Flow

#### 1. CHOCH (Change of Character) - v3.1 COMPLETE REWRITE
**Purpose**: Confirm 15M structure change alignment with 4H direction using correct SMC principles

**Revolutionary Algorithm Change**:
```go
BEFORE (v3.0): Find extreme CANDLES → Multiple breaks allowed → Inconsistent validation
AFTER (v3.1):  Find extreme SWING POINTS → First break only → Age-based validation

New Implementation:
1. For BEARISH HTF: Find HIGHEST swing point in choch_analysis_candles
2. Find FIRST swing LOW prior to that highest swing point
3. Find FIRST candle after highest swing that breaks below the swing low  
4. Validate: First break must be within choch_max_age_candles
5. Result: If valid → CHOCH confirmed, else swing point invalid forever

For BULLISH HTF: Same logic but LOWEST swing → FIRST swing HIGH → break above
```

**Key Principles**:
- **First Break Only**: Once a swing is broken, subsequent breaks are ignored
- **Extreme Swing Reference**: SL placed behind highest/lowest swing (not target swing)
- **Age Validation**: Only recent breaks (within max_age) are valid
- **Swing Point Based**: Uses validated swing points (not raw candle extremes)

**Configuration**:
```yaml
choch_enabled: true                          # Enable CHOCH detection
choch_candles: 200                           # Candles to fetch for 15M analysis  
choch_analysis_candles: 200                  # Candles to analyze for extremes
choch_max_age_candles: 7                     # Maximum age of first break
choch_swing_lookback: 15                     # Swing point validation lookback
choch_as_direct_entry: false                 # Must be false for FVG entry
choch_require_liquidation_zone_touch: true   # Require break in zone
```

#### 2. Fair Value Gap (FVG) Detection - PRIMARY ENTRY (v3.3)
**Purpose**: Identify gap-based entry opportunities with modular pipeline architecture

**Pipeline Architecture**:
```go  
1. FVG Filters (applied in sequence)
   ├── TimingFilter: FVG must be within timing window (extreme swing → last closed candle)
   ├── DirectionFilter: FVG direction must match trade side
   └── ZoneOverlapFilter: FVG must overlap liquidation zone

2. FVG Selector
   ├── FirstFVGSelector: Select oldest valid FVG
   └── LastFVGSelector: Select newest valid FVG (default)

3. Entry Calculator
   └── DefaultEntryCalculator: 60% into FVG (configurable)

4. Entry Validator
   └── OptimalZoneEntryValidator: Entry must be within premium/discount zone
       - Long: entry <= zoneHigh (buying at discount)
       - Short: entry >= zoneLow (selling at premium)

5. Stop Loss Calculator
   └── CHOCHBasedStopLossCalculator: SL behind protected swing from CHOCH
```

**Configuration**:
```yaml
fvg_enabled: true                            # Enable Fair Value Gap detection
fvg_entry_level_pct: 0.60                    # 60% mitigation into FVG
fvg_selection_strategy: "last"               # "first" for oldest, "last" for newest
fvg_require_liquidation_zone_touch: true     # FVG must overlap zone
```

#### 3. Order Block Detection (SECONDARY)
**Purpose**: Detect 3-candle institutional formations for precise 50% mitigation entries

**Algorithm**:
```go
1. Pattern Scanning (50 candles, max age 50)
   - Scan for 3+ consecutive candles in same direction
   - Validate displacement: next candle breaks OB range by >0.1%

2. Order Block Creation
   - Range: Combined high/low of formation candles  
   - Strength: Volume and momentum validation
   - Age tracking: Candles since formation

3. Zone Overlap Validation
   - Order Block must overlap with 4H liquidity zone
   - Check: OB.Low ≤ Zone.High AND OB.High ≥ Zone.Low

4. SMC Entry Calculation
   - Entry: OB.Low + (OB.High - OB.Low) × 50%
   - SL: Behind Order Block or liquidity zone
```

**Configuration**:
```yaml
order_block_enabled: true           
order_block_min_candles: 3          # 3-candle minimum formation
order_block_max_age_candles: 50     # Maximum age for relevance
order_block_entry_level_pct: 0.50   # 50% mitigation entry
```

### Risk Management System

#### Stop Loss Placement
**Two institutional SL approaches**:

1. **Liquidity Zone SL** (`sl_type: "liquidity_zone"`)
   ```go
   // Safer institutional stops
   Long SL:  Zone.Low × (1 - 0.2%)
   Short SL: Zone.High × (1 + 0.2%)
   ```

2. **Pattern-Based SL** (`sl_type: "behind_candle"`)  
   ```go
   // Tighter structure-specific stops
   CHOCH SL:      Protected Swing ± 0.2%
   Order Block SL: Behind OB ± 5% of OB range + 0.2%  
   FVG SL:        Behind protected swing from CHOCH ± 0.2%
   ```

#### Take Profit Calculation
**Adaptive TP based on actual SL distance percentage**:

```yaml
# Pattern-Specific TP Multipliers
tp_multiplier_by_pattern:
  choch:
    - max_sl_distance_pct: 0.05    # Tight stops
      tp_multiplier: 3.0           # High R:R (3:1)
    - max_sl_distance_pct: 0.20    # Standard stops  
      tp_multiplier: 2.0           # Standard R:R (2:1)
      
  order_block:
    default_multiplier: 2.0        # 2:1 R:R
    
  fvg:  
    default_multiplier: 2.2        # 2.2:1 R:R
```

**TP Formula**:
```go
SL Distance = |Entry Price - SL Price|
SL Distance % = (SL Distance / Entry Price) × 100  
TP Multiplier = Pattern bracket lookup based on SL Distance %
TP Price = Entry Price ± (SL Distance × TP Multiplier)
```

### Execution Modes

#### Zone Entry Validation (Premium/Discount)

Before executing any trade, the system validates that the entry price is within the correct zone:

| Direction | Requirement | Rationale |
|-----------|-------------|-----------|
| **Long (Bullish)** | Entry price ≤ Zone High | Buy at discount - within or below the zone |
| **Short (Bearish)** | Entry price ≥ Zone Low | Sell at premium - within or above the zone |

```go
// Long: Entry must be <= zoneHigh (buying at discount)
if direction == "long" && entryPrice > zoneHigh {
    return false  // Entry is above zone - not in discount area
}
// Short: Entry must be >= zoneLow (selling at premium)
if direction == "short" && entryPrice < zoneLow {
    return false  // Entry is below zone - not in premium area
}
```

#### Entry Types
1. **Limit Orders** (`order_type: "limit"`)
   - **Entry**: Pattern-calculated price (60% FVG mitigation)
   - **Pros**: Precise SMC entries, better fills
   - **Cons**: May not fill if no retracement

2. **Market Orders** (`order_type: "market"`)
   - **Entry**: Current market price (immediate)  
   - **Pros**: Guaranteed execution, faster
   - **Cons**: Slippage, less precision

#### Entry Mode
**FVG Confirmation Mode** (`choch_as_direct_entry: false` - RECOMMENDED)
```
CHOCH Confirmed → FVG Detection Pipeline → Precise Entry at 60% FVG mitigation
```

The system uses CHOCH as confirmation and then looks for FVG patterns within the timing window (extreme swing to last closed candle). Entry is placed at 60% into the FVG, validated against the optimal zone (premium/discount).

### Configuration (`configs/service_execution.yaml`)
```yaml
strategy:
  smart_money_execution:
    # Pattern Detection
    choch_enabled: true
    choch_as_direct_entry: false    # Must be false for FVG entry
    fvg_enabled: true
    order_block_enabled: true       # Secondary entry pattern
    
    # FVG Configuration
    fvg_entry_level_pct: 0.60       # 60% mitigation into FVG
    fvg_selection_strategy: "last"  # "first" or "last"
    fvg_require_liquidation_zone_touch: true
    
    # Execution Settings
    execution_timeframe: "15m"
    order_type: "limit"
    
    # Risk Management
    sl_type: "behind_candle"        # SL behind protected swing
    sl_buffer_percent: 0.002
    trade_amount_usdt: 10.0
    max_sl_distance_pct_cap: 3.0    # Skip trades >3% SL distance
    skip_if_sl_exceeds_cap: true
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

This Pure SMC v3.3 architecture implements institutional-grade Smart Money Concepts with precision entry techniques, comprehensive risk management, and scalable microservices infrastructure.

### Recent Updates (v3.3)
- **FVG as Primary Entry**: Switched from CHOCH direct entry to FVG confirmation entry
- **FVG Detection Pipeline**: Modular architecture with filters, selectors, calculators, and validators
- **FVG Timing Window**: Extended from CHOCH break to last closed candle (ignoring developing candle)
- **FVG Entry Validation**: Entry price must be within optimal zone (premium/discount)
- **60% FVG Mitigation**: Entry at 60% into FVG (configurable via `fvg_entry_level_pct`)
- **15M Execution Timeframe**: Changed from 5M to 15M for CHOCH/FVG analysis
- **Code Organization**: FVG interfaces in `internal/interfaces/services.go`, models in `internal/models/fvg.go`
- **Trailing Stop Loss**: Order manager now supports dynamic SL adjustment using tightest swing points

### Previous Updates (v3.2)
- **HTF CHOCH Algorithm Fix**: Now uses FIRST swing before extreme (not most recent) and checks ANY candle after extreme (not just current candle)
- **Zone Entry Validation**: Added premium/discount validation - Long entries must be ≤ zone high, Short entries must be ≥ zone low
- **Latest Swing Point for Entry/SL**: CHOCH direct entry now uses the latest swing point before break candle for tighter risk management
