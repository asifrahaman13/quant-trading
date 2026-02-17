# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- Comprehensive test suite in `tests/` directory
- Docker development environment with hot-reload (Air)
- IST timezone support for development containers

### Fixed
- Air hot-reload configuration for Docker volumes
- VCS build errors in containerized development
- Go 1.24 compatibility for Air tool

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
