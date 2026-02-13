# Pure SMC Trading Algorithm v3.0

A microservices-based cryptocurrency trading system implementing **Pure Smart Money Concepts** with CHOCH confirmation and precise SMC entry patterns.

---

## Table of Contents

1. [Algorithm Overview](#algorithm-overview)
2. [Service A: Market Direction (4H Timeframe)](#service-a-market-direction-4h-timeframe)
3. [Service B: Liquidity Zone Detection (4H Timeframe)](#service-b-liquidity-zone-detection-4h-timeframe)
4. [Service C: SMC Pattern Execution (5M Timeframe)](#service-c-smc-pattern-execution-5m-timeframe)
5. [Pure SMC Pattern Detection](#pure-smc-pattern-detection)
6. [Risk Management & Position Sizing](#risk-management--position-sizing)
7. [Configuration Reference](#configuration-reference)
8. [Trade Execution Flow](#trade-execution-flow)

---

## Algorithm Overview

**Pure SMC Strategy**: Higher Timeframe Context (4H) + Lower Timeframe Execution (5M)

```
4H Analysis (Service A + B):        5M Execution (Service C):
├── Market Direction Detection  →   ├── CHOCH Confirmation (Optional)
├── Liquidity Zone Identification → ├── Order Block Detection (50% Entry)
└── Zone Validation             →   ├── Fair Value Gap Detection (50% Entry)
                                   └── Precise Limit Order Execution
```

### Core SMC Principles
- **4H Context**: Market direction and institutional liquidity zones
- **5M Precision**: Structure change confirmation and precise entries
- **SMC Entries**: 50% mitigation of Order Blocks and Fair Value Gaps
- **Institutional SL**: Beyond liquidity zones or behind structure breaks
- **Adaptive TP**: Based on actual risk taken (SL distance percentage)

---

## Service A: Market Direction (4H Timeframe)

**Purpose**: Determine the higher timeframe bias using swing structure analysis.

### Swing Point Detection Algorithm

**Input**: 4H candlestick data
**Output**: Market direction (`"bullish"`, `"bearish"`, `"ranged"`)

```go
Algorithm:
1. Identify Swing Points (50-candle lookback)
   - Swing High: candle.High > adjacent 2 candles on each side
   - Swing Low: candle.Low < adjacent 2 candles on each side

2. Structure Analysis (Last 3 swings)
   - Bullish: Higher Highs (HH) + Higher Lows (HL) 
   - Bearish: Lower Highs (LH) + Lower Lows (LL)
   - Ranged: Mixed or sideways movement

3. Direction Classification
   - Clear trend: 2+ consecutive swing confirmations
   - Ranged market: Conflicting or weak signals
```

**Configuration**:
```yaml
# configs/service_a.yaml
swing_detection:
  lookback_period: 50      # Candles for swing detection
  min_swing_distance: 2    # Minimum candles between swings
```

---

## Service B: Liquidity Zone Detection (4H Timeframe)

**Purpose**: Identify institutional liquidity zones where price is likely to react.

### POI (Point of Interest) Zone Algorithm

**Based on**: Fibonacci retracement levels and swing structure analysis

```go
Algorithm:
1. Swing Range Analysis
   - Identify significant swing moves (>1% range)
   - Calculate Fibonacci retracement levels: 23.6%, 38.2%, 50%, 61.8%, 78.6%

2. Zone Creation (Trending Markets)
   - Bullish: Support zones at Fib retracements from recent low to high
   - Bearish: Resistance zones at Fib retracements from recent high to low
   
3. Zone Validation
   - Minimum zone width: 0.5%
   - Maximum zones per symbol: 5
   - Zone age limit: 48 hours (configurable)

4. Zone Types
   - Support/Demand: Expected bounce zones (bullish bias)
   - Resistance/Supply: Expected rejection zones (bearish bias)
```

**Zone Invalidation** (Optional - Currently Disabled):
- **Swing Retracement**: 50%+ retracement beyond rejection swing
- **Close Beyond**: Price closes through the zone significantly

**Output Format**:
```json
{
  "symbol": "BTCUSDT",
  "zones": [
    {
      "type": "resistance",
      "high": 45000.0,
      "low": 44500.0,
      "fibonacci_level": 61.8,
      "created_at": "2026-02-07T10:00:00Z"
    }
  ],
  "direction": "bearish"
}
```

---

## Service C: SMC Pattern Execution (5M Timeframe)

**Purpose**: Execute precise SMC entries within 4H liquidity zones using 5M structure analysis.

### Pattern Detection Hierarchy

**1. CHOCH (Change of Character) - Confirmation**
- **Purpose**: Confirms structure change alignment with 4H direction
- **Two Modes**:
  - **Confirmation Mode** (`choch_as_direct_entry: false`): Use CHOCH to confirm, then look for OB/FVG
  - **Direct Entry Mode** (`choch_as_direct_entry: true`): Use CHOCH break candle for immediate entry

**2. Order Block - Precision Entry**
- **Formation**: 3+ consecutive candles in same direction + displacement
- **Entry**: 50% mitigation of the Order Block range
- **Validation**: Must overlap with 4H liquidity zone

**3. Fair Value Gap (FVG) - Alternative Entry**
- **Formation**: 3-candle gap structure (C1.high < C3.low or C1.low > C3.high)
- **Entry**: 50% mitigation of the gap range
- **Validation**: Must overlap with 4H liquidity zone

---

## Pure SMC Pattern Detection

### CHOCH (Change of Character)

**Algorithm**:
```go
1. Market Structure Analysis (5M)
   - Analyze recent 50 candles for swing structure
   - Identify current direction (bullish/bearish/ranged)
   - Locate protected swing levels

2. Normal Alignment Check
   - If 5M structure already matches 4H direction → Direct signal
   - Entry: Latest candle body midpoint
   - Validation: Latest candle must touch liquidity zone

3. Structure Change Detection (25-minute lookback)
   - Monitor for breaks of protected swing levels
   - Confirm HTF alignment (break direction = 4H direction)
   - Validate break candle within liquidity zone (if enabled)

4. CHOCH Entry Calculation
   - Entry Price: Break candle body midpoint
   - SL Price: Protected swing level ± buffer
   - Structure Bounds: Break candle high/low
```

**Configuration**:
```yaml
choch_enabled: true                          # Enable/disable CHOCH detection
choch_as_direct_entry: false                # Use CHOCH for direct entry vs confirmation
choch_require_liquidation_zone_touch: true  # Require break candle in zone
```

### Order Block Detection

**Algorithm**:
```go
1. Pattern Scanning (Last 50 candles, max age 50 candles)
   - Look for 3+ consecutive candles in same direction
   - Validate displacement: next candle breaks OB range by >0.1%

2. Order Block Creation
   - Range: Combined high/low of all formation candles
   - Direction: "bullish" (green candles) or "bearish" (red candles)
   - Strength: Volume and momentum analysis

3. Zone Overlap Validation
   - Order Block must have ANY overlap with liquidity zone
   - Check: OB.Low ≤ Zone.High AND OB.High ≥ Zone.Low

4. Entry Calculation
   - Entry Price: OB.Low + (OB.High - OB.Low) × 50%
   - SL Price: Behind Order Block ± buffer
   - Structure Bounds: Order Block high/low
```

**Configuration**:
```yaml
order_block_enabled: true           # Enable Order Block detection
order_block_min_candles: 3          # Minimum candles for valid OB
order_block_max_age_candles: 50     # Maximum age in candles
order_block_validation_required: true # Enable strength validation
order_block_min_strength: 0.3       # Minimum strength score
order_block_entry_level_pct: 0.50   # 50% mitigation entry
```

### Fair Value Gap (FVG) Detection

**Algorithm**:
```go
1. Gap Identification (3-candle pattern)
   - Bullish FVG: C1.high < C3.low (upward gap)
   - Bearish FVG: C1.low > C3.high (downward gap)
   - Middle candle must be impulse (strong directional move)

2. Gap Validation
   - Minimum gap size: ATR-based threshold
   - Direction alignment: FVG type matches market bias
   - Age validation: Recent formation within scan range

3. Zone Overlap Check
   - FVG midpoint must be within liquidity zone
   - Ensures FVG relevance to institutional levels

4. Entry Calculation
   - Entry Price: Gap.Bottom + (Gap.Top - Gap.Bottom) × 50%
   - SL Price: Beyond FVG range ± buffer
   - Structure Bounds: FVG gap top/bottom
```

**Configuration**:
```yaml
fvg_enabled: true                   # Enable Fair Value Gap detection
```

---

## Risk Management & Position Sizing

### Stop Loss Placement

**Two SL Types**:

1. **Behind Candle** (`sl_type: "behind_candle"`)
   - **CHOCH**: Protected swing level ± 0.2% buffer
   - **Order Block**: Behind OB structure ± 5% of OB range + 0.2% buffer
   - **FVG**: Beyond FVG range ± 10% of gap size + 0.2% buffer

2. **Liquidity Zone** (`sl_type: "liquidity_zone"`)
   - **Long**: Zone.Low × (1 - 0.2%)
   - **Short**: Zone.High × (1 + 0.2%)
   - **Safer but wider stops**

### Take Profit Calculation

**Adaptive TP Multipliers** based on SL distance percentage:

```yaml
# CHOCH Pattern TP Multipliers
choch:
  - 0-0.05% SL distance: 3.0x multiplier (tight stops = high R:R)
  - 0.05-0.10%: 2.5x multiplier
  - 0.10-0.20%: 2.0x multiplier
  - 0.20-0.30%: 1.8x multiplier
  - 0.30-0.50%: 1.5x multiplier
  - Default: 2.5x multiplier

# Order Block Pattern TP Multipliers  
order_block:
  - 0-0.05% SL distance: 2.5x multiplier
  - 0.05-0.10%: 2.2x multiplier
  - Default: 2.0x multiplier

# FVG Pattern TP Multipliers
fvg:
  - 0-0.05% SL distance: 2.7x multiplier
  - 0.05-0.10%: 2.4x multiplier
  - Default: 2.2x multiplier
```

**TP Calculation**:
```go
SL Distance = |Entry Price - SL Price|
SL Distance % = (SL Distance / Entry Price) × 100
TP Multiplier = Bracket lookup based on SL Distance %
TP Price = Entry Price ± (SL Distance × TP Multiplier)
```

### Position Sizing

**Fixed Position Size**: $10 USDT per trade
```yaml
trade_amount_usdt: 10.0             # Fixed position size
leverage: 10                        # Exchange leverage (if supported)
```

**Risk Cap**: Maximum 3% SL distance from entry
```yaml
max_sl_distance_pct_cap: 3.0        # Skip trades with >3% SL distance
skip_if_sl_exceeds_cap: true        # Enable risk cap
min_sl_distance_pct: 0.2            # Minimum 0.2% SL distance
```

---

## Configuration Reference

### Core SMC Settings (`configs/service_c.yaml`)

```yaml
strategy:
  smart_money_execution:
    enabled: true
    
    # Pattern Detection
    choch_enabled: true
    choch_as_direct_entry: false
    choch_require_liquidation_zone_touch: true
    
    order_block_enabled: true
    order_block_min_candles: 3
    order_block_max_age_candles: 50
    order_block_entry_level_pct: 0.50
    
    fvg_enabled: true
    
    # Execution Settings
    execution_timeframe: "15m"
    order_type: "limit"              # "limit" or "market"
    
    # Risk Management
    sl_type: "liquidity_zone"        # "liquidity_zone" or "behind_candle"
    sl_buffer_percent: 0.002         # 0.2% SL buffer
    trade_amount_usdt: 10.0
    
    # Zone Invalidation (Currently Disabled)
    liquidity_invalidation_enabled: false
```

### TP Multiplier Settings (`configs/shared.yaml`)

```yaml
adaptive_tp_multiplier:
  enabled: true
  max_sl_distance_pct_cap: 3.0
  skip_if_sl_exceeds_cap: true
  min_sl_distance_pct: 0.2
  default_multiplier: 2.0

tp_multiplier_by_pattern:
  choch:
    enabled: true
    default_multiplier: 2.5
    brackets: [...]
    
  order_block:
    enabled: true  
    default_multiplier: 2.0
    brackets: [...]
    
  fvg:
    enabled: true
    default_multiplier: 2.2
    brackets: [...]
```

---

## Trade Execution Flow

### Complete Trade Flow

```
1. Service A (4H Analysis)
   └── Determine market direction → "bullish", "bearish", "ranged"

2. Service B (4H Liquidity Zones)  
   └── Identify POI zones → Support/Resistance levels

3. Service C (5M Execution)
   ├── For each liquidity zone:
   │   ├── CHOCH Confirmation (if enabled)
   │   │   ├── Normal Alignment → Immediate signal
   │   │   └── Structure Change → Break confirmation
   │   ├── If CHOCH Direct Entry → Execute at break candle
   │   ├── Else: Order Block Detection → 50% mitigation entry
   │   └── Else: Fair Value Gap Detection → 50% gap entry
   │   
   ├── SL/TP Calculation
   │   ├── SL: Zone-based or pattern-based
   │   ├── SL Distance: |Entry - SL|
   │   ├── TP Multiplier: Adaptive based on SL %
   │   └── TP: Entry ± (SL Distance × Multiplier)
   │   
   └── Order Execution
       ├── Limit Order: Pattern-calculated precise entry
       ├── Market Order: Immediate execution at current price  
       ├── SL Order: Protective stop loss
       └── TP Order: Profit target
```

### Entry Type Behavior

**Limit Orders** (`order_type: "limit"`):
- **CHOCH**: Entry at break candle body midpoint
- **Order Block**: Entry at 50% of OB range
- **FVG**: Entry at 50% of gap range
- **Pros**: Precise SMC entries, better R:R
- **Cons**: May not fill if price doesn't retrace

**Market Orders** (`order_type: "market"`):
- **Entry**: Immediate execution at current market price
- **SL/TP**: Still calculated based on patterns
- **Pros**: Guaranteed fill, faster execution
- **Cons**: Slippage, less precise entries

### Signal Storage

**MongoDB Document Structure**:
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
  "structure_high": 44800.0,    // Pattern-specific structure
  "structure_low": 44700.0,     // Pattern-specific structure  
  "structure_range": 100.0,     // Pattern range width
  "market_structure": "bearish",
  "timestamp": "2026-02-07T15:30:00Z"
}
```

---

## Performance & Monitoring

### Key Metrics
- **Scan Frequency**: Every 120 seconds (Service C)
- **Symbols Monitored**: 394 cryptocurrency pairs
- **Pattern Detection Rate**: ~15-30 patterns per cycle
- **Trade Execution Rate**: 1-5 trades per hour (depending on market conditions)

### Logging & Debug
- **Real-time logs**: Pattern detection, CHOCH analysis, zone validation
- **Performance metrics**: Cycle duration, pattern counts, execution success rate
- **Debug mode**: Detailed swing analysis, zone overlap validation, SL/TP calculations

---

## CHOCH Algorithm Complete Rewrite (v3.1)

### 🔥 Major CHOCH Algorithm Transformation

**Revolutionary Change**: Complete rewrite of the Change of Character (CHOCH) detection algorithm to implement correct Smart Money Concepts trading logic.

#### **BEFORE** (v3.0 - Incorrect Implementation):
- Found extreme **candles** (highest/lowest price candles) ❌
- Used complex HTF/LTF alignment logic ❌
- Allowed multiple breaks of the same swing point ❌
- Break validation was inconsistent ❌

#### **AFTER** (v3.1 - Correct SMC Implementation):
- Finds extreme **swing points** (validated swings with lookback) ✅
- Pure trend reversal logic based on swing point breaks ✅
- **First break only** - once a swing is broken, it's invalid forever ✅
- Consistent age-based validation ✅

### 🎯 New CHOCH Algorithm Logic

#### **For BEARISH Market (HTF):**
1. **Find HIGHEST swing point** among configured `choch_analysis_candles`
2. **Find first swing LOW** prior to that highest swing point  
3. **Find first break** after highest swing that breaks below the swing low
4. **Validate timing**: First break must be within `choch_max_age_candles` from current
5. **Result**: If valid → CHOCH confirmed, if not → swing point invalid forever

#### **For BULLISH Market (HTF):**
1. **Find LOWEST swing point** among configured `choch_analysis_candles`
2. **Find first swing HIGH** prior to that lowest swing point
3. **Find first break** after lowest swing that breaks above the swing high
4. **Validate timing**: First break must be within `choch_max_age_candles` from current  
5. **Result**: If valid → CHOCH confirmed, if not → swing point invalid forever

### ⚡ First Break Only Principle
```
KEY RULE: Only the FIRST break of a swing point matters
```

**Implementation:**
- Algorithm scans candles after extreme swing point
- **Stops at first break** - no further scanning
- Age validation applied only to the **first break**
- Subsequent breaks of same swing point are **completely ignored**

**Example:**
```
Symbol: 1000000MOGUSDT
Extreme Swing (highest): Price 0.1717 @ Index 295 (21:45:00)
Target Swing (lowest):   Price 0.1642 @ Index 255 (18:25:00)  
First Break:             Price 0.1636 @ Index 296 (202 candles ago)
Result: REJECTED (too old, max_age=7)
Later breaks at index 400, 450, etc. → IGNORED (swing already broken)
```

### 🚀 Performance Optimizations

#### **Eliminated Redundant API Calls**
- **BEFORE**: 2 API calls per symbol (792 total per cycle)
- **AFTER**: 1 API call per symbol (396 total per cycle)  
- **Performance gain**: **50% reduction** in API calls

#### **Configuration Cleanup**
```yaml
# REMOVED redundant configs:
# candles_required: 100      ❌ (Eliminated)
# analysis_candles: 100      ❌ (Eliminated)

# ALIGNED essential configs:
choch_candles: 350           ✅ (Fetched candles)
choch_analysis_candles: 350  ✅ (Required candles) 
choch_max_age_candles: 7     ✅ (Age validation)
```

#### **Concurrency Optimization**
```yaml
# Performance improvements:
max_workers: 300 → 50                    # 83% reduction in goroutines
execution_interval_seconds: 120 → 180    # 33% increase in cycle time
```

### 🎯 Stop Loss Logic Fix

#### **BEFORE** (Incorrect):
- SL placed behind random or incorrect swing points ❌
- Inconsistent with SMC principles ❌

#### **AFTER** (Correct SMC):
- **For BEARISH CHOCH (short trades)**: SL behind **HIGHEST swing point** ✅
- **For BULLISH CHOCH (long trades)**: SL behind **LOWEST swing point** ✅

```go
// Correct SL placement implementation
result.ProtectedSwing = extremeSwingPoint.Price  // SL reference point
result.SwingIndex = extremeSwingPoint.Index      // Extreme swing location
result.SwingType = func() string {
    if htfDirection == "bullish" {
        return "swing_low"   // SL below lowest swing for long trades
    }
    return "swing_high"      // SL above highest swing for short trades  
}()
```

### 🔧 Implementation Details

#### **New Helper Functions Added:**
- `findLowestSwingPoint()` - Finds lowest swing within range ✅
- `findHighestSwingPoint()` - Finds highest swing within range ✅  
- `findFirstSwingHighPriorTo()` - Finds first swing high before index ✅
- `findFirstSwingLowPriorTo()` - Finds first swing low before index ✅

#### **Dead Code Removed:**
- `findLowestCandle()` - Found candles, not swings ❌
- `findHighestCandle()` - Found candles, not swings ❌
- `findSwingHighPriorTo()` - Found highest swing, not first ❌
- `findSwingLowPriorTo()` - Found lowest swing, not first ❌

### 📊 Enhanced Logging System

#### **Added Detailed Debug Logs:**
```
✅ Bearish HTF: Found HIGHEST swing point
✅ Found LOW swing PRIOR to highest swing point  
📍 FIRST BREAK found after extreme swing
🎯 FIRST BREAK is recent - CHOCH VALID
⏰ FIRST BREAK is too old - swing point invalid
🔥 CHOCH CONFIRMED
❌ No breaks found after extreme swing point
```

#### **Fixed Symbol Logging:**
- Pattern detection logs now include correct symbol names ✅
- Fixed empty `symbol=` fields in debug output ✅
- Added swing point details for break rejections ✅

### 🧪 Algorithm Validation Results

**Example Validation (THETAUSDT):**
```
✅ Market: Bearish HTF
✅ Highest swing: 0.2158 @ index 235 (16:30:00)
✅ Target swing: 0.2129 @ index 228 (15:55:00)
✅ First break: 0.2063 @ index 250 (247 candles ago)
❌ Result: REJECTED (break too old, max_age=7)
```

### 📈 Impact Summary

#### **Algorithm Accuracy:** ✅ FIXED
- Implements correct SMC CHOCH logic
- Finds proper extreme swing points (not just candles)
- Uses first-break-only principle  
- Validates timing correctly with configurable age limits

#### **Performance:** ✅ OPTIMIZED  
- **50% reduction** in API calls (792 → 396 per cycle)
- **83% reduction** in worker goroutines (300 → 50)
- **33% increase** in execution interval (120s → 180s)
- Eliminated redundant candle fetching completely

#### **Code Quality:** ✅ IMPROVED
- Removed all dead code and unused functions
- Fixed linter warnings and compilation errors
- Added comprehensive debug logging with swing details
- Aligned configuration values to prevent waste

#### **Trading Logic:** ✅ CORRECTED
- Correct SL placement behind extreme swings (not target swings)
- Proper swing point identification using lookback validation  
- Age-based trade timing validation prevents stale entries
- First-break-only prevents duplicate CHOCH signals

---

## Recent Algorithm Changes (v3.0)

### Major Updates
1. **Fixed Direction Mapping Bug**: Properly convert `"bearish"`/`"bullish"` to `"short"`/`"long"` for exchange compatibility
2. **Corrected SL Distance**: Use actual `|Entry - SL|` instead of zone width for TP calculations
3. **CHOCH Direct Entry**: Added option to use CHOCH break for immediate entry vs confirmation-only mode  
4. **Enhanced FVG Detection**: Full Fair Value Gap implementation with 50% mitigation entries
5. **Zone Invalidation**: Added (but disabled) dynamic zone management based on subsequent price action
6. **Improved Logging**: Added symbol parameter to all debug calls for better traceability

### Configuration Changes
- Added `choch_as_direct_entry` option
- Fixed `fvg_enabled: true` with proper TP multiplier configuration
- Updated SL type to `"liquidity_zone"` for safer institutional stops
- Set `liquidity_invalidation_enabled: false` for static zone management

---

## Files Modified in v3.1 CHOCH Rewrite

1. **`internal/core/pattern_detection.go`** - Complete CHOCH algorithm rewrite with first-break-only logic
2. **`internal/services/execution/service.go`** - Removed redundant candle fetching, fixed debug logging
3. **`internal/config/config.go`** - Removed unused config fields (`CandlesRequired`, `AnalysisCandles`)
4. **`configs/service_c.yaml`** - Aligned CHOCH candle values, increased execution intervals
5. **`configs/shared.yaml`** - Reduced max_workers for better performance (300→50)
6. **`cmd/check_service_config/main.go`** - Updated config display to remove obsolete fields

## Algorithm Version History
- **v3.0**: `OLD_COMPLEX_CHOCH` (incorrect candle-based algorithm)
- **v3.1**: `CORRECTED_CHOCH_FIRST_BREAK_ONLY` (correct SMC swing-based algorithm)

This Pure SMC v3.1 implementation provides institutional-grade precision with the correct CHOCH detection algorithm, significant performance improvements, and comprehensive risk management.