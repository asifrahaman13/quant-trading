# Go Scalping Trading System Makefile
# Makes development and running services much easier!

.PHONY: help build test clean run-* stop kill logs

# Default target
help: ## Show this help message
	@echo "🚀 Go Scalping Trading System"
	@echo ""
	@echo "Available commands:"
	@awk 'BEGIN {FS = ":.*##"} /^[a-zA-Z_-]+:.*##/ { printf "  \033[36m%-15s\033[0m %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

# ============================================================================
# 🏃 MAIN SERVICES (Most commonly used)
# ============================================================================

service-c: ## 🎯 Run Service C (SMC Trading) - Your main service
	@echo "🎯 Starting Service C (SMC Trading)..."
	go run ./cmd/service_c --config ./configs/service_c.yaml

service-a: ## 📊 Run Service A (Market Analysis)
	@echo "📊 Starting Service A (Market Analysis)..."
	go run ./cmd/service_a --config ./configs/service_a.yaml

service-b: ## 🔄 Run Service B (Alternative Strategy)
	@echo "🔄 Starting Service B..."
	go run ./cmd/service_b --config ./configs/service_b.yaml

service-d: ## 🎲 Run Service D (Experimental)
	@echo "🎲 Starting Service D..."
	go run ./cmd/service_d --config ./configs/service_d.yaml

# ============================================================================
# 🛠️ DEVELOPMENT TOOLS
# ============================================================================

build: ## 🔨 Build all services
	@echo "🔨 Building all services..."
	@for service in service_a service_b service_c service_d; do \
		echo "Building $$service..."; \
		go build -o bin/$$service ./cmd/$$service; \
	done
	@echo "✅ All services built successfully!"

test: ## 🧪 Run all tests
	@echo "🧪 Running tests..."
	go test ./...

test-verbose: ## 🧪 Run tests with verbose output
	@echo "🧪 Running tests (verbose)..."
	go test -v ./...

clean: ## 🧹 Clean build artifacts
	@echo "🧹 Cleaning build artifacts..."
	rm -rf bin/
	go clean

# ============================================================================
# 🔧 UTILITIES & TOOLS
# ============================================================================

check-config: ## ⚙️ Validate service configurations
	@echo "⚙️ Checking service configurations..."
	go run ./cmd/check_service_config

monitor: ## 📺 Monitor running services
	@echo "📺 Starting service monitor..."
	go run ./cmd/monitor_services

chart-server: ## 📈 Start chart visualization server
	@echo "📈 Starting chart server..."
	go run ./cmd/chart_server

control-server: ## 🎛️ Start service control server
	@echo "🎛️ Starting service control server..."
	go run ./cmd/service_control_server

# ============================================================================
# 🧪 TESTING & VALIDATION TOOLS
# ============================================================================

test-choch: ## 🔍 Test Change of Character detection
	@echo "🔍 Testing CHOCH detection..."
	go run ./cmd/test_change_of_structure

test-poi: ## 🎯 Test Point of Interest system
	@echo "🎯 Testing POI system..."
	go run ./cmd/test_direction_poi_system

backtest: ## 📊 Run simple backtesting
	@echo "📊 Running backtest..."
	go run ./cmd/backtest_simple

validate-direction: ## ✅ Validate Step 1: Direction analysis
	@echo "✅ Validating direction analysis..."
	go run ./cmd/validate_step1_direction

validate-liquidation: ## ✅ Validate Step 2: Liquidation zones
	@echo "✅ Validating liquidation zones..."
	go run ./cmd/validate_step2_liquidation

validate-execution: ## ✅ Validate Step 3: Execution logic
	@echo "✅ Validating execution logic..."
	go run ./cmd/validate_step3_execution

# ============================================================================
# 📊 ANALYSIS TOOLS
# ============================================================================

market-precision: ## 🎯 Check market precision settings
	@echo "🎯 Checking market precision..."
	go run ./cmd/market_precision

sl-tp-levels: ## 📏 Show stop-loss and take-profit levels
	@echo "📏 Showing SL/TP levels..."
	go run ./cmd/show_sl_tp_levels

symbol-direction: ## 🧭 Get symbol direction analysis
	@echo "🧭 Analyzing symbol direction..."
	go run ./cmd/get_symbol_direction

parity-check: ## ⚖️ Run parity validation checks
	@echo "⚖️ Running parity checks..."
	go run ./cmd/parity_check

insert-signals: ## 📝 Insert sample trading signals
	@echo "📝 Inserting sample signals..."
	go run ./cmd/insert_sample_signals

# ============================================================================
# 🚦 PROCESS MANAGEMENT
# ============================================================================

stop: ## 🛑 Stop all running Go processes (gentle)
	@echo "🛑 Stopping all Go services..."
	@pkill -f "go run.*service_" || echo "No Go services running"

kill: ## ⚡ Force kill all Go processes
	@echo "⚡ Force killing all Go services..."
	@pkill -9 -f "go run.*service_" || echo "No Go services running"

logs: ## 📋 Show recent logs from terminal files
	@echo "📋 Recent service logs:"
	@ls -la ~/.cursor/projects/*/terminals/*.txt 2>/dev/null | tail -5 || echo "No terminal logs found"

# ============================================================================
# 🏗️ PROJECT SETUP
# ============================================================================

deps: ## 📦 Install/update dependencies
	@echo "📦 Installing dependencies..."
	go mod download
	go mod tidy

install: deps build ## 🚀 Full setup: install deps + build all

# ============================================================================
# 🔥 QUICK SHORTCUTS (Most used commands)
# ============================================================================

c: service-c ## 🔥 Quick shortcut for Service C (SMC Trading)
a: service-a ## 🔥 Quick shortcut for Service A
b: service-b ## 🔥 Quick shortcut for Service B  
d: service-d ## 🔥 Quick shortcut for Service D

# ============================================================================
# 📖 DOCUMENTATION
# ============================================================================

docs: ## 📖 Show available documentation
	@echo "📖 Available documentation:"
	@find docs/ -name "*.md" 2>/dev/null | head -10 || echo "No docs/ directory found"

# ============================================================================
# 🎨 DEVELOPMENT HELPERS
# ============================================================================

fmt: ## 🎨 Format Go code
	@echo "🎨 Formatting Go code..."
	go fmt ./...

lint: ## 🔍 Run linter (if available)
	@echo "🔍 Running linter..."
	@if command -v golangci-lint >/dev/null 2>&1; then \
		golangci-lint run; \
	else \
		echo "golangci-lint not installed. Run: go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest"; \
	fi

vet: ## 🔬 Run go vet
	@echo "🔬 Running go vet..."
	go vet ./...

# ============================================================================
# 📊 QUICK STATUS
# ============================================================================

status: ## 📊 Show running services status
	@echo "📊 Go Scalping Services Status:"
	@echo ""
	@ps aux | grep "go run.*service_" | grep -v grep || echo "No services currently running"
	@echo ""
	@echo "Recent terminal outputs:"
	@find ~/.cursor/projects -name "*.txt" -path "*/terminals/*" -newer ~/.cursor/projects -exec basename {} \; 2>/dev/null | head -3 || echo "No recent terminal outputs"