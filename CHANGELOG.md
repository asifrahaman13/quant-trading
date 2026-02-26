# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- Comprehensive test suite in `tests/` directory
- Docker development environment with hot-reload (Air)
- IST timezone support for development containers
- **Order Block opposite candle tolerance**: New `order_block_max_opposite_in_move` config parameter allows N opposite candles within an impulsive move sequence (default: 1)

### Changed
- **Stop Loss placement algorithm (BREAKING)**: SL is now placed at the latest **valid** swing point before the entry pattern, not the extreme swing point
  - For Long trades: SL at latest swing LOW that is BELOW entry price
  - For Short trades: SL at latest swing HIGH that is ABOVE entry price
  - Applies to all entry types: FVG and Order Block
  - Patterns are rejected if no valid swing point exists (no fallbacks)
- **Removed CHOCH Direct Entry**: CHOCH is now only used for confirmation, not as a direct entry method
- **CHOCH Confirmation algorithm**: Made more lenient - confirming swing (LH/HL) can now be before OR after the CHOCH break, not just after
- **Order Block displacement calculation**: Now measures directional movement from OB candle body (not full range) to the extreme point of the impulsive move
  - Bearish OB: Displacement = OB Low → Lowest point of impulsive sequence
  - Bullish OB: Displacement = OB High → Highest point of impulsive sequence
  - This prevents wick-inflated ranges from causing false positives
- **Order Block impulsive sequence detection**: Rewritten to allow configurable opposite candles within the move, making detection more robust for real market conditions
- Standardized candle color handling with `CandleColorBullish` and `CandleColorBearish` constants
- Removed all hardcoded default values from code - all config values must be explicitly set in YAML files

### Fixed
- Air hot-reload configuration for Docker volumes
- VCS build errors in containerized development
- Go 1.24 compatibility for Air tool

### Documentation
- Added comprehensive "Stop Loss and Take Profit Placement" section to `docs/algorithm.md`
- Updated Table of Contents with new SL/TP section

## [3.0.0] - 2026-02-17

### Added
- **Pure SMC Strategy**: Complete Smart Money Concept implementation
  - CHOCH (Change of Character) detection and confirmation
  - Order Block recognition with 3-candle formations
  - Fair Value Gap (FVG) analysis with ATR validation
  - 50% mitigation entries for precise positioning
- **Multi-Exchange Architecture**: Support for multiple exchanges in parallel
  - Exchange-specific Redis key isolation
  - Modular exchange adapter pattern
  - CoinDCX futures integration
- **Four-Service Architecture**:
  - Direction Service: 4H market structure analysis
  - Liquidation Service: 4H liquidity zone identification
  - Execution Service: 5M pattern detection and trade execution
  - Order Manager Service: Stale order cleanup
- **Docker Support**:
  - Production Docker Compose configuration
  - Development environment with hot-reload
  - Multi-stage Dockerfile builds
- **Configuration System**:
  - Split YAML configuration files
  - Environment variable overrides
  - Per-exchange settings support
- **Risk Management**:
  - Configurable TP multipliers by pattern type
  - Liquidity zone-based stop losses
  - Position size limits and caps

### Changed
- Migrated from Python to Go for performance
- Restructured codebase with clean architecture
- Separated concerns into distinct services

### Security
- API key isolation per exchange
- Redis authentication support
- MongoDB connection security

## [2.0.0] - 2025-12-01

### Added
- Initial Go implementation
- Basic SMC pattern detection
- Single exchange support

### Deprecated
- Python-based trading engine

## [1.0.0] - 2025-06-01

### Added
- Original Python implementation
- Basic swing analysis
- Manual trade execution

---

## Version History Summary

| Version | Date       | Highlights                          |
|---------|------------|-------------------------------------|
| 3.0.0   | 2026-02-17 | Pure SMC, Multi-exchange, Docker    |
| 2.0.0   | 2025-12-01 | Go migration, Basic patterns        |
| 1.0.0   | 2025-06-01 | Initial Python release              |
