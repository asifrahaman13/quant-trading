# Go Scalping Trading System Makefile
# Makes development and running services much easier!
#
# TRADING_PROFILE: Set to 'scalping', 'intraday', or 'swing' to use profile-specific configs
# Example: TRADING_PROFILE=scalping make direction

.PHONY: help build test clean run-* stop kill logs server

# Export TRADING_PROFILE if set
ifdef TRADING_PROFILE
export TRADING_PROFILE
endif

# Default target
help: ## Show this help message
	@echo "🚀 Go Scalping Trading System"
	@echo ""
	@echo "Trading Profile: $${TRADING_PROFILE:-default (configs/)}"
	@echo "  Set TRADING_PROFILE=scalping|intraday|swing to use profile configs"
	@echo ""
	@echo "Available commands:"
	@awk 'BEGIN {FS = ":.*##"} /^[a-zA-Z_-]+:.*##/ { printf "  \033[36m%-20s\033[0m %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

# ============================================================================
# 🏃 MAIN SERVICES (Most commonly used)
# ============================================================================

direction: ## 📊 Run Direction Service (market direction analysis)
	@echo "📊 Starting Direction Service..."
	go run ./cmd/service_direction --config ./configs/service_direction.yaml

liquidation: ## 🎯 Run Liquidation Service (liquidation zone detection)
	@echo "🎯 Starting Liquidation Service..."
	go run ./cmd/service_liquidation --config ./configs/service_liquidation.yaml

watchlist: ## 📋 Run Watchlist Service (pattern detection, publishes to Redis)
	@echo "📋 Starting Watchlist Service..."
	go run ./cmd/service_watchlist --config ./configs/service_watchlist.yaml

execution: ## 🚀 Run Execution Service (LTF confirmation, market order execution)
	@echo "🚀 Starting Execution Service..."
	go run ./cmd/service_execution --config ./configs/service_execution.yaml

order-manager: ## 📋 Run Order Manager Service (order management)
	@echo "📋 Starting Order Manager Service..."
	go run ./cmd/service_order_manager --config ./configs/service_order_manager.yaml

# ============================================================================
# 🛠️ DEVELOPMENT TOOLS
# ============================================================================

build: ## 🔨 Build all services
	@echo "🔨 Building all services..."
	@for service in service_direction service_liquidation service_watchlist service_execution service_order_manager; do \
		echo "Building $$service..."; \
		go build -o bin/$$service ./cmd/$$service; \
	done
	@echo "✅ All services built successfully!"

server: ## 🌐 Run web server (http://localhost:3000)
	@echo "🌐 Starting Web Server..."
	go run ./server -port 3000

test: ## 🧪 Run all tests
	@echo "🧪 Running tests..."
	@go test ./tests/... -v -count=1 2>&1 | tee /tmp/test_output.txt | grep -E "^(ok|FAIL|---|\?)" 
	@echo ""
	@echo "========================================"
	@echo "           TEST SUMMARY"
	@echo "========================================"
	@PASSED=$$(grep -c "^--- PASS" /tmp/test_output.txt 2>/dev/null || echo 0); \
	FAILED=$$(grep -c "^--- FAIL" /tmp/test_output.txt 2>/dev/null); \
	if [ -z "$$FAILED" ]; then FAILED=0; fi; \
	echo "✅ Passed: $$PASSED"; \
	echo "❌ Failed: $$FAILED"; \
	echo "========================================"

test-verbose: ## 🧪 Run tests with verbose output
	@echo "🧪 Running tests (verbose)..."
	@go test ./tests/... -v -count=1 2>&1 | tee /tmp/test_output.txt
	@echo ""
	@echo "========================================"
	@echo "           TEST SUMMARY"
	@echo "========================================"
	@PASSED=$$(grep -c "^--- PASS" /tmp/test_output.txt 2>/dev/null || echo 0); \
	FAILED=$$(grep -c "^--- FAIL" /tmp/test_output.txt 2>/dev/null); \
	if [ -z "$$FAILED" ]; then FAILED=0; fi; \
	echo "✅ Passed: $$PASSED"; \
	echo "❌ Failed: $$FAILED"; \
	echo "========================================"

clean: ## 🧹 Clean build artifacts
	@echo "🧹 Cleaning build artifacts..."
	rm -rf bin/
	rm -f service_* backtest test_* 2>/dev/null || true
	go clean

# ============================================================================
# 📊 PROFILING & PERFORMANCE
# ============================================================================

profile: ## 📊 Collect CPU, heap, goroutine profiles from web server
	@echo "📊 Running profiler..."
	@./scripts/profile.sh $(DURATION)

profile-cpu: ## 📊 Collect CPU profile (DURATION=30 PORT=3000)
	@DURATION=$${DURATION:-30}; PORT=$${PORT:-3000}; \
	echo "📊 Collecting CPU profile for $${DURATION}s from port $${PORT}..."; \
	mkdir -p profiles; \
	curl -s "http://localhost:$${PORT}/debug/pprof/profile?seconds=$${DURATION}" > profiles/cpu_$$(date +%Y%m%d_%H%M%S).prof; \
	echo "✅ Saved to profiles/"

profile-heap: ## 📊 Collect heap/memory profile (PORT=3000)
	@PORT=$${PORT:-3000}; \
	echo "📊 Collecting heap profile from port $${PORT}..."; \
	mkdir -p profiles; \
	curl -s "http://localhost:$${PORT}/debug/pprof/heap" > profiles/heap_$$(date +%Y%m%d_%H%M%S).prof; \
	echo "✅ Saved to profiles/"

profile-goroutine: ## 📊 Collect goroutine profile (PORT=3000)
	@PORT=$${PORT:-3000}; \
	echo "📊 Collecting goroutine profile from port $${PORT}..."; \
	mkdir -p profiles; \
	curl -s "http://localhost:$${PORT}/debug/pprof/goroutine" > profiles/goroutine_$$(date +%Y%m%d_%H%M%S).prof; \
	echo "✅ Saved to profiles/"

profile-allocs: ## 📊 Collect allocations profile (PORT=3000)
	@PORT=$${PORT:-3000}; \
	echo "📊 Collecting allocations profile from port $${PORT}..."; \
	mkdir -p profiles; \
	curl -s "http://localhost:$${PORT}/debug/pprof/allocs" > profiles/allocs_$$(date +%Y%m%d_%H%M%S).prof; \
	echo "✅ Saved to profiles/"

profile-trace: ## 📊 Collect execution trace (DURATION=5 PORT=3000)
	@DURATION=$${DURATION:-5}; PORT=$${PORT:-3000}; \
	echo "📊 Collecting execution trace for $${DURATION}s from port $${PORT}..."; \
	mkdir -p profiles; \
	curl -s "http://localhost:$${PORT}/debug/pprof/trace?seconds=$${DURATION}" > profiles/trace_$$(date +%Y%m%d_%H%M%S).trace; \
	echo "✅ Saved to profiles/"; \
	echo "   View with: go tool trace profiles/trace_*.trace"

profile-view: ## 📊 View latest profile in browser (TYPE=cpu|heap|goroutine|allocs)
	@TYPE=$${TYPE:-cpu}; \
	LATEST=$$(ls -t profiles/$${TYPE}_*.prof 2>/dev/null | head -1); \
	if [ -z "$$LATEST" ]; then \
		echo "❌ No $${TYPE} profile found. Run 'make profile-$${TYPE}' first."; \
		exit 1; \
	fi; \
	echo "📊 Opening $$LATEST in browser..."; \
	go tool pprof -http=:8080 $$LATEST

profile-top: ## 📊 Show top consumers from latest profile (TYPE=cpu|heap)
	@TYPE=$${TYPE:-cpu}; \
	LATEST=$$(ls -t profiles/$${TYPE}_*.prof 2>/dev/null | head -1); \
	if [ -z "$$LATEST" ]; then \
		echo "❌ No $${TYPE} profile found. Run 'make profile-$${TYPE}' first."; \
		exit 1; \
	fi; \
	echo "📊 Top consumers from $$LATEST:"; \
	go tool pprof -top $$LATEST

profile-clean: ## 🧹 Clean profile files
	@echo "🧹 Cleaning profile files..."
	rm -rf profiles/
	@echo "✅ Profiles cleaned"

# ============================================================================
# 🔧 UTILITIES & TOOLS
# ============================================================================

check-config: ## ⚙️ Validate service configurations
	@echo "⚙️ Checking service configurations..."
	go run ./cmd/check_service_config

monitor: ## 📺 Monitor running services (Use system tools)
	@echo "💡 Use system monitoring tools instead:"
	@echo "   ps aux | grep 'go run.*service_'"
	@echo "   make status"

# ============================================================================
# 🧪 TESTING & VALIDATION TOOLS
# ============================================================================

backtest: ## 📊 Run simple backtesting
	@echo "📊 Running backtest..."
	go run ./cmd/backtest_simple

test-tpsl-list: ## 📋 List open positions for TP/SL testing
	@echo "📋 Listing open positions..."
	go run ./cmd/test_tpsl --list

test-tpsl: ## 🎯 Test TP/SL API (POSITION_ID=xxx TP=price SL=price)
	@if [ -z "$(POSITION_ID)" ]; then \
		echo "❌ Error: Please specify POSITION_ID. Example: make test-tpsl POSITION_ID=xxx TP=100 SL=90"; \
		echo "   Use 'make test-tpsl-list' to see open positions"; \
		exit 1; \
	fi
	@echo "🎯 Setting TP/SL for position $(POSITION_ID)..."
	go run ./cmd/test_tpsl --position-id=$(POSITION_ID) --tp=$(TP) --sl=$(SL)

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
# 🎯 INDIVIDUAL SYMBOL ANALYSIS (Pass SYMBOL=XXXUSDT)
# ============================================================================

analyze-symbol: ## 🔍 Complete analysis for single symbol (SYMBOL=BTCUSDT)
	@if [ -z "$(SYMBOL)" ]; then \
		echo "❌ Error: Please specify SYMBOL. Example: make analyze-symbol SYMBOL=BTCUSDT"; \
		exit 1; \
	fi
	@echo "🎯 Complete analysis for $(SYMBOL)..."
	@echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
	@echo "📊 Step 1: Direction Analysis"
	@echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
	-@go run ./cmd/get_symbol_direction --symbol $(SYMBOL) --config ./configs/service_direction.yaml
	@echo ""
	@echo "🎯 Step 2: Liquidation Zones"
	@echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
	-@go run ./cmd/validate_step2_liquidation --symbol $(SYMBOL) --config ./configs/service_liquidation.yaml
	@echo ""
	@echo "✅ Analysis complete for $(SYMBOL)"

direction-symbol: ## 🧭 Get direction for single symbol (SYMBOL=BTCUSDT)
	@if [ -z "$(SYMBOL)" ]; then \
		echo "❌ Error: Please specify SYMBOL. Example: make direction-symbol SYMBOL=BTCUSDT"; \
		exit 1; \
	fi
	@echo "🧭 Direction analysis for $(SYMBOL)..."
	-@go run ./cmd/get_symbol_direction --symbol $(SYMBOL) --config ./configs/service_direction.yaml

validate-symbol-direction: ## ✅ Validate direction for single symbol (SYMBOL=BTCUSDT)
	@if [ -z "$(SYMBOL)" ]; then \
		echo "❌ Error: Please specify SYMBOL. Example: make validate-symbol-direction SYMBOL=BTCUSDT"; \
		exit 1; \
	fi
	@echo "✅ Validating direction for $(SYMBOL)..."
	-@go run ./cmd/validate_step1_direction --symbol $(SYMBOL) --config ./configs/service_direction.yaml

validate-symbol-liquidation: ## 🎯 Validate liquidation zones for single symbol (SYMBOL=BTCUSDT)
	@if [ -z "$(SYMBOL)" ]; then \
		echo "❌ Error: Please specify SYMBOL. Example: make validate-symbol-liquidation SYMBOL=BTCUSDT"; \
		exit 1; \
	fi
	@echo "🎯 Validating liquidation zones for $(SYMBOL)..."
	-@go run ./cmd/validate_step2_liquidation --symbol $(SYMBOL) --config ./configs/service_liquidation.yaml

validate-symbol-execution: ## 🚀 Validate execution for single symbol (SYMBOL=BTCUSDT)
	@if [ -z "$(SYMBOL)" ]; then \
		echo "❌ Error: Please specify SYMBOL. Example: make validate-symbol-execution SYMBOL=BTCUSDT"; \
		exit 1; \
	fi
	@echo "🚀 Validating execution for $(SYMBOL)..."
	-@go run ./cmd/validate_step3_execution --symbol $(SYMBOL) --config ./configs/service_execution.yaml

show-sl-tp: ## 📏 Show SL/TP levels for symbol and direction (SYMBOL=BTCUSDT DIRECTION=long)
	@if [ -z "$(SYMBOL)" ] || [ -z "$(DIRECTION)" ]; then \
		echo "❌ Error: Please specify both SYMBOL and DIRECTION. Example: make show-sl-tp SYMBOL=BTCUSDT DIRECTION=long"; \
		exit 1; \
	fi
	@echo "📏 SL/TP levels for $(SYMBOL) $(DIRECTION)..."
	-@go run ./cmd/show_sl_tp_levels --symbol $(SYMBOL) --direction $(DIRECTION) --config ./configs/service_execution.yaml

# ============================================================================
# 📊 ANALYSIS TOOLS
# ============================================================================

sl-tp-levels: ## 📏 Show stop-loss and take-profit levels
	@echo "📏 Showing SL/TP levels..."
	go run ./cmd/show_sl_tp_levels

symbol-direction: ## 🧭 Get symbol direction analysis
	@echo "🧭 Analyzing symbol direction..."
	go run ./cmd/get_symbol_direction

parity-check: ## ⚖️ Run parity validation checks
	@echo "⚖️ Running parity checks..."
	go run ./cmd/parity_check

# ============================================================================
# 🚦 PROCESS MANAGEMENT
# ============================================================================

stop: ## 🛑 Stop all running processes (gentle)
	@echo "🛑 Stopping all services..."
	@pkill -f "go run.*service_" || echo "No Go services running"

kill: ## ⚡ Force kill all processes
	@echo "⚡ Force killing all services..."
	@pkill -9 -f "go run.*service_" || echo "No Go services running"

stop-backend: ## 🛑 Stop only backend services
	@echo "🛑 Stopping backend services..."
	@pkill -f "go run.*service_" || echo "No Go services running"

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

dir: direction ## 🔥 Quick shortcut for Direction Service
liq: liquidation ## 🔥 Quick shortcut for Liquidation Service
wl: watchlist ## 🔥 Quick shortcut for Watchlist Service
exec: execution ## 🔥 Quick shortcut for Execution Service
om: order-manager ## 🔥 Quick shortcut for Order Manager

# Individual symbol analysis shortcuts
allousdt: ## 🎯 Quick analysis for ALLOUSDT
	@$(MAKE) analyze-symbol SYMBOL=ALLOUSDT

btcusdt: ## 🎯 Quick analysis for BTCUSDT
	@$(MAKE) analyze-symbol SYMBOL=BTCUSDT

ethusdt: ## 🎯 Quick analysis for ETHUSDT
	@$(MAKE) analyze-symbol SYMBOL=ETHUSDT

solusdt: ## 🎯 Quick analysis for SOLUSDT
	@$(MAKE) analyze-symbol SYMBOL=SOLUSDT

# ============================================================================
# 📖 DOCUMENTATION
# ============================================================================

docs-list: ## 📖 List available documentation files
	@echo "📖 Available documentation:"
	@find docs/ -name "*.md" 2>/dev/null | head -20 || echo "No docs/ directory found"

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
	@echo "🔧 Backend Services:"
	@ps aux | grep "go run.*service_" | grep -v grep || echo "No backend services running"
	@echo ""
	@echo "📋 Recent terminal outputs:"
	@find ~/.cursor/projects -name "*.txt" -path "*/terminals/*" -newer ~/.cursor/projects -exec basename {} \; 2>/dev/null | head -3 || echo "No recent terminal outputs"

# ============================================================================
# 🐳 DOCKER COMMANDS (Production)
# ============================================================================

docker-up: ## 🐳 Start all services (production)
	@echo "🐳 Starting all services (production)..."
	docker compose up -d

docker-up-build: ## 🐳 Build and start all services (production)
	@echo "🐳 Building and starting all services (production)..."
	docker compose up -d --build

docker-down: ## 🐳 Stop production services
	@echo "🐳 Stopping production services..."
	docker compose down

docker-down-v: ## 🐳 Stop production services and remove volumes
	@echo "🐳 Stopping production services and removing volumes..."
	docker compose down -v

docker-logs: ## 🐳 Show logs from production services
	@echo "🐳 Showing production logs..."
	docker compose logs -f

docker-ps: ## 🐳 Show running production containers
	@echo "🐳 Running production containers:"
	docker compose ps

docker-restart: ## 🐳 Restart all production services
	@echo "🐳 Restarting all production services..."
	docker compose restart

docker-build: ## 🐳 Build all production Docker images
	@echo "🐳 Building all production Docker images..."
	docker compose build

docker-clean: ## 🐳 Remove all production Docker resources
	@echo "🐳 Cleaning production Docker resources..."
	docker compose down -v --rmi all

# ============================================================================
# 🐳 DOCKER COMMANDS (Development)
# ============================================================================

docker-dev: ## 🐳 Start development environment (hot-reload)
	@echo "🐳 Starting development environment..."
	docker compose -f compose.dev.yml up -d

docker-dev-build: ## 🐳 Build and start development environment
	@echo "🐳 Building and starting development environment..."
	docker compose -f compose.dev.yml up -d --build

docker-dev-down: ## 🐳 Stop development services
	@echo "🐳 Stopping development services..."
	docker compose -f compose.dev.yml down

docker-dev-down-v: ## 🐳 Stop development services and remove volumes
	@echo "🐳 Stopping development services and removing volumes..."
	docker compose -f compose.dev.yml down -v

docker-dev-logs: ## 🐳 Show logs from development services
	@echo "🐳 Showing development logs..."
	docker compose -f compose.dev.yml logs -f

docker-dev-ps: ## 🐳 Show running development containers
	@echo "🐳 Running development containers:"
	docker compose -f compose.dev.yml ps

docker-dev-restart: ## 🐳 Restart all development services
	@echo "🐳 Restarting all development services..."
	docker compose -f compose.dev.yml restart

docker-dev-clean: ## 🐳 Remove all development Docker resources
	@echo "🐳 Cleaning development Docker resources..."
	docker compose -f compose.dev.yml down -v --rmi all

# ============================================================================
# 🐳 DOCKER UTILITIES
# ============================================================================

docker-logs-service: ## 🐳 Show logs for specific service (SERVICE=direction)
	@if [ -z "$(SERVICE)" ]; then \
		echo "❌ Error: Please specify SERVICE. Example: make docker-logs-service SERVICE=direction"; \
		exit 1; \
	fi
	docker compose logs -f $(SERVICE)

docker-restart-service: ## 🐳 Restart specific service (SERVICE=direction)
	@if [ -z "$(SERVICE)" ]; then \
		echo "❌ Error: Please specify SERVICE. Example: make docker-restart-service SERVICE=direction"; \
		exit 1; \
	fi
	docker compose restart $(SERVICE)

docker-pull: ## 🐳 Pull latest base images
	@echo "🐳 Pulling latest base images..."
	docker compose pull

docker-shell: ## 🐳 Open shell in service container (SERVICE=direction)
	@if [ -z "$(SERVICE)" ]; then \
		echo "❌ Error: Please specify SERVICE. Example: make docker-shell SERVICE=direction"; \
		exit 1; \
	fi
	docker compose exec $(SERVICE) sh

# ============================================================================
# 🐳 DOCKER INDIVIDUAL SERVICES (Production)
# ============================================================================

docker-direction: ## 🐳 Start only Direction Service (production)
	@echo "🐳 Starting Direction Service..."
	docker compose up -d redis direction

docker-liquidation: ## 🐳 Start only Liquidation Service (production)
	@echo "🐳 Starting Liquidation Service..."
	docker compose up -d redis liquidation

docker-execution: ## 🐳 Start only Execution Service (production)
	@echo "🐳 Starting Execution Service..."
	docker compose up -d redis execution

docker-order-manager: ## 🐳 Start only Order Manager (production)
	@echo "🐳 Starting Order Manager..."
	docker compose up -d redis order_manager

docker-infra: ## 🐳 Start only infrastructure (Redis)
	@echo "🐳 Starting infrastructure services..."
	docker compose up -d redis

docker-server: ## 🐳 Start only Web Server (production)
	@echo "🐳 Starting Web Server..."
	docker compose up -d server

# Quick Docker shortcuts
dc-up: docker-up ## 🔥 Quick shortcut for docker-up
dc-down: docker-down ## 🔥 Quick shortcut for docker-down
dc-logs: docker-logs ## 🔥 Quick shortcut for docker-logs
dc-ps: docker-ps ## 🔥 Quick shortcut for docker-ps
dc-dev: docker-dev ## 🔥 Quick shortcut for docker-dev

# ============================================================================
# 📊 UTILITIES
# ============================================================================

fetch-markets: ## 📊 Fetch market details from CoinDCX for all symbols
	@echo "📊 Fetching market details..."
	go run ./cmd/fetch_market_details --config ./configs/swing/shared.yaml --output ./server/static/markets_details.json
