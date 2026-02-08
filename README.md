# Pure SMC Trading System v3.0

A Go-based **Pure Smart Money Concept (SMC)** trading system for CoinDCX futures, featuring CHOCH confirmation, Order Block detection, Fair Value Gap analysis, and precise 50% mitigation entries.

## 🚀 Pure SMC Strategy Overview

**Higher Timeframe Analysis (4H) + Lower Timeframe Execution (5M)**

```
Service A (4H Direction) → Service B (4H Liquidity Zones) → Service C (5M SMC Execution)
        ↓                           ↓                              ↓
   Market Structure            POI Zones                    Pattern Detection
   (Bullish/Bearish)          (Support/Resistance)         (CHOCH/OB/FVG)
```

### Core SMC Components

- **Service A**: 4H market direction using swing structure analysis
- **Service B**: 4H liquidity zone identification (Fibonacci-based POIs) 
- **Service C**: 5M SMC pattern execution with precise entries:
  - **CHOCH (Change of Character)**: Structure change confirmation
  - **Order Blocks**: 3-candle institutional formations (50% mitigation)
  - **Fair Value Gaps**: Gap-based entries (50% mitigation)
- **Next.js UI**: Real-time monitoring of directions, zones, patterns, and trades

---

## Key SMC Features

### ✅ **Pure SMC Implementation**
- **4H Context**: Higher timeframe bias and institutional liquidity zones
- **5M Precision**: Lower timeframe structure changes and precise entries  
- **50% Mitigation**: True SMC entries at Order Block and FVG midpoints
- **Adaptive TP**: Risk-adjusted take profits (1.5x - 3.0x based on SL distance)

### ✅ **Advanced Pattern Detection**
- **CHOCH Confirmation**: Structure change alignment with higher timeframe
- **Order Block Recognition**: 3+ candle formations with displacement validation
- **Fair Value Gap Analysis**: 3-candle gap structures with ATR validation
- **Zone Overlap Validation**: Patterns must intersect with 4H liquidity zones

### ✅ **Flexible Entry Modes**
- **CHOCH Direct Entry**: Use structure breaks for immediate market entries
- **CHOCH + SMC Entry**: Use CHOCH confirmation + Order Block/FVG limit entries
- **Market vs Limit Orders**: Configurable execution type (speed vs precision)

### ✅ **Institutional Risk Management**
- **Liquidity Zone SL**: Stops beyond entire 4H institutional zones
- **Pattern-Based SL**: Stops behind specific SMC structures (tighter)
- **Risk Capping**: Skip trades exceeding 3% SL distance percentage
- **Position Sizing**: Fixed $10 USDT per trade with leverage support

---

## Architecture

**Pure SMC Pipeline**: 4H Analysis → 5M Execution

```
Service A (4H Direction) ──→ Service B (4H POI Zones) ──→ Service C (5M SMC Patterns)
         │                              │                           │
   Swing Structure                Fib Retracements             CHOCH + OB + FVG
   Analysis (50 candles)          POI Zone Creation            Pattern Detection
         │                              │                           │
         └──────────────────────────────┼───────────────────────────┘
                                        │
                                      Redis
                                        │
Service C ──→ MongoDB (Signals & Trades) ──→ Next.js UI (Real-time Monitoring)
         │
         └──→ CoinDCX Exchange (Order Execution)

Optional: Service D (Order Manager) ──→ CoinDCX (Cleanup stale orders)
```

### Data Flow
1. **Service A**: Analyzes 4H swings → Publishes market direction to Redis
2. **Service B**: Creates 4H liquidity zones → Publishes POI zones to Redis  
3. **Service C**: Monitors zones + detects 5M SMC patterns → Executes trades → Stores in MongoDB
4. **UI**: Reads Redis + MongoDB → Displays real-time directions, zones, patterns, trades

---

## SMC Configuration

### Core Settings (`configs/service_c.yaml`)

```yaml
strategy:
  smart_money_execution:
    # Pattern Detection
    choch_enabled: true                    # Enable CHOCH confirmation  
    choch_as_direct_entry: false          # Use CHOCH for entry vs confirmation
    order_block_enabled: true             # Enable Order Block detection
    fvg_enabled: true                      # Enable Fair Value Gap detection
    
    # Execution
    execution_timeframe: "15m"             # SMC pattern timeframe
    order_type: "limit"                   # "limit" (precise) or "market" (fast)
    
    # Risk Management  
    sl_type: "liquidity_zone"             # "liquidity_zone" or "behind_candle"
    trade_amount_usdt: 10.0               # Fixed position size
    max_sl_distance_pct_cap: 3.0          # Risk cap (skip >3% SL distance)
```

### TP Multipliers (`configs/shared.yaml`)

```yaml
tp_multiplier_by_pattern:
  choch:
    enabled: true
    brackets:
      - max_sl_distance_pct: 0.05         # Tight stops
        tp_multiplier: 3.0                 # High R:R (3:1)
      - max_sl_distance_pct: 0.20
        tp_multiplier: 2.0                 # Standard R:R (2:1)
        
  order_block:
    enabled: true  
    default_multiplier: 2.0               # 2:1 R:R for OB entries
    
  fvg:
    enabled: true
    default_multiplier: 2.2               # 2.2:1 R:R for FVG entries
```

---

## Technical Features

- **Pure SMC Implementation**: CHOCH + Order Block + FVG detection with 50% mitigation entries
- **Adaptive Risk Management**: TP multipliers based on actual SL distance percentage  
- **Dual Entry Modes**: CHOCH direct entry or CHOCH confirmation + SMC patterns
- **Split YAML Configuration**: Modular config system with deep-merge support
- **Real-time Pattern Detection**: 5M structure analysis within 4H liquidity context
- **Institutional SL Placement**: Beyond liquidity zones or behind SMC structures  
- **Next.js Dashboard**: Real-time monitoring of all components and trades
- **Validation CLI Tools**: Comprehensive testing and debugging utilities

---

## Repository Structure

```
go-scalping/
├── configs/                    # Split YAML configuration
│   ├── shared.yaml            # Common settings & TP multipliers
│   ├── service_a.yaml         # 4H direction analysis config  
│   ├── service_b.yaml         # 4H liquidity zone config
│   ├── service_c.yaml         # 5M SMC execution config
│   └── service_d.yaml         # Order management config
├── cmd/                       # Service entrypoints & CLI tools
│   ├── service_a/             # 4H direction service
│   ├── service_b/             # 4H liquidation service  
│   ├── service_c/             # 5M execution service
│   ├── service_d/             # Order manager service
│   ├── validate_step1_direction/     # Direction validation tool
│   ├── validate_step2_liquidation/   # Zone validation tool
│   ├── validate_step3_execution/     # Pattern validation tool
│   └── monitor_services/             # Service monitoring tool
├── internal/                  # Core business logic
│   ├── config/               # Configuration loading & merging
│   ├── core/                 # SMC algorithms (CHOCH, OB, FVG, swings)
│   │   ├── pattern_detection.go     # CHOCH + Order Block + FVG
│   │   ├── swing_analysis.go        # Market structure analysis
│   │   ├── fvg_analysis.go          # Fair Value Gap detection
│   │   └── liquidity_invalidation.go # Dynamic zone management
│   ├── exchange/             # CoinDCX API integration
│   ├── repository/           # Redis & MongoDB data access
│   └── services/             # Service implementations
│       ├── direction/        # Service A implementation
│       ├── liquidation/      # Service B implementation  
│       ├── execution/        # Service C implementation
│       └── order_manager/    # Service D implementation
├── src/ui/                   # Next.js dashboard (App Router)
│   ├── app/
│   │   ├── directions/       # Market direction monitoring
│   │   ├── liquidation/      # Liquidity zone visualization
│   │   ├── signals/          # SMC pattern signals
│   │   └── trades/           # Trade execution monitoring
│   └── components/           # Reusable UI components
├── docs/
│   ├── pure-smc-algorithm.md # Complete algorithm documentation
│   └── architecture.md       # System architecture details
├── static/
│   └── markets_details.json  # CoinDCX market specifications
├── Dockerfile.backend        # Backend services container
├── Dockerfile.frontend       # Next.js UI container
└── README.md                 # This file
```

---

## Prerequisites

- **Go**: `go 1.24.4` (see `go.mod`)
- **Node.js**: `v18+` (for Next.js UI)  
- **Redis**: For service communication
- **MongoDB**: For trade data persistence
- **CoinDCX Account**: With futures trading enabled

## Quick Start

### 1. Environment Setup

```bash
# Copy environment template
cp .env.example .env

# Configure CoinDCX API credentials
vim .env
```

### 2. Start Infrastructure

```bash
# Start Redis & MongoDB (Docker)
docker run -d --name redis -p 6379:6379 redis:alpine
docker run -d --name mongo -p 27017:27017 mongo:latest
```

### 3. Run Services

```bash
# Terminal 1: 4H Direction Analysis
go run ./cmd/service_a --config ./configs/service_a.yaml

# Terminal 2: 4H Liquidity Zones  
go run ./cmd/service_b --config ./configs/service_b.yaml

# Terminal 3: 5M SMC Execution
go run ./cmd/service_c --config ./configs/service_c.yaml

# Terminal 4: Next.js Dashboard
cd src/ui && bun install && bun run dev
```

### 4. Monitor Dashboard

- **Directions**: http://localhost:3000/directions
- **Liquidity Zones**: http://localhost:3000/liquidation  
- **SMC Patterns**: http://localhost:3000/signals
- **Live Trades**: http://localhost:3000/trades

---

## SMC Pattern Examples

### CHOCH Confirmation
```
4H Bearish + 5M Structure Change → CHOCH Confirmed
├── Entry: Break candle midpoint (if direct entry)
├── Or: Wait for Order Block/FVG (if confirmation mode)  
├── SL: Beyond liquidity zone or protected swing
└── TP: 2.5x - 3.0x based on SL distance
```

### Order Block Entry
```
CHOCH Confirmed + Order Block Detected → SMC Entry
├── Formation: 3+ consecutive candles + displacement  
├── Entry: 50% mitigation of Order Block range
├── SL: Behind Order Block or beyond liquidity zone
└── TP: 2.0x - 2.5x based on SL distance
```

### Fair Value Gap Entry  
```
CHOCH Confirmed + FVG Detected → SMC Entry
├── Formation: 3-candle gap structure  
├── Entry: 50% mitigation of gap range
├── SL: Beyond FVG or liquidity zone
└── TP: 2.2x - 2.7x based on SL distance
```

---

## Validation & Testing

### CLI Validation Tools

```bash
# Test 4H direction detection
go run ./cmd/validate_step1_direction --symbol BTCUSDT

# Test 4H liquidity zone creation  
go run ./cmd/validate_step2_liquidation --symbol BTCUSDT

# Test 5M SMC pattern detection
go run ./cmd/validate_step3_execution --symbol BTCUSDT

# Monitor all services
go run ./cmd/monitor_services
```

### Configuration Testing

```bash
# Validate configuration files
go run ./cmd/check_service_config --config ./configs/service_c.yaml

# Test market precision
go run ./cmd/market_precision --symbol BTCUSDT
```

---

## Performance Metrics

- **Scan Frequency**: Every 120 seconds (Service C)
- **Symbols Monitored**: 394 cryptocurrency pairs  
- **Pattern Detection**: 15-30 patterns per cycle
- **Trade Execution**: 1-5 trades per hour (market dependent)
- **Average SL Distance**: 0.5% - 2.0% (adaptive based on pattern)
- **Average TP Multiplier**: 2.0x - 3.0x (risk-adjusted)

---

## Recent Updates (v3.0)

### Major Algorithm Changes
- **Pure SMC Implementation**: Complete rewrite focusing on institutional SMC concepts
- **CHOCH Integration**: Added Change of Character confirmation with dual modes
- **50% Mitigation Entries**: Proper SMC entries at Order Block and FVG midpoints  
- **Adaptive TP System**: Risk-adjusted take profits based on actual SL distance
- **Fixed Direction Bug**: Resolved bearish trade execution issues
- **Corrected SL Distance**: Fixed TP calculations using actual entry-to-SL distance

### Configuration Updates
- Added `choch_as_direct_entry` for flexible CHOCH usage
- Enabled `fvg_enabled: true` with proper TP multiplier configuration
- Updated to `sl_type: "liquidity_zone"` for institutional stop placement
- Added comprehensive pattern-specific TP multiplier brackets

### Enhanced Monitoring
- Added symbol parameter to all debug logs for better traceability
- Enhanced pattern detection logging with structure details
- Improved zone validation and overlap checking
- Real-time performance monitoring in Next.js dashboard

---

## Documentation

- **📖 [Complete Algorithm Documentation](docs/pure-smc-algorithm.md)**: Detailed SMC implementation guide
- **🏗️ [Architecture Documentation](docs/architecture.md)**: System design and data flow
- **⚙️ [Configuration Reference](configs/)**: All configuration options explained
- **🔧 [Contributing Guide](CONTRIBUTING.md)**: Development setup and guidelines

---

## Support & Community

This Pure SMC Trading System implements institutional-grade Smart Money Concepts with precision entry techniques, adaptive risk management, and comprehensive monitoring capabilities.

For questions about SMC concepts, algorithm implementation, or system configuration, please refer to the detailed documentation or create an issue with specific details about your use case.