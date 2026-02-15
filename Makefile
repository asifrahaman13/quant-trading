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
# 🖥️ FRONTEND SERVICES
# ============================================================================

ui: ## 🎨 Start Next.js UI development server
	@echo "🎨 Starting Next.js UI (development mode)..."
	@cd src/ui && npm run dev

ui-build: ## 🏗️ Build Next.js UI for production
	@echo "🏗️ Building Next.js UI for production..."
	@cd src/ui && npm run build

ui-start: ## 🚀 Start Next.js UI production server
	@echo "🚀 Starting Next.js UI (production mode)..."
	@cd src/ui && npm start

ui-install: ## 📦 Install UI dependencies
	@echo "📦 Installing UI dependencies..."
	@cd src/ui && npm install

ui-lint: ## 🔍 Lint UI code
	@echo "🔍 Linting UI code..."
	@cd src/ui && npm run lint

ui-clean: ## 🧹 Clean UI build artifacts
	@echo "🧹 Cleaning UI build artifacts..."
	@cd src/ui && rm -rf .next node_modules package-lock.json

# Alternative commands using bun (if preferred)
ui-bun: ## 🎨 Start UI with Bun (alternative to ui)
	@echo "🎨 Starting UI with Bun..."
	@cd src/ui && bun run dev

ui-bun-install: ## 📦 Install UI dependencies with Bun
	@echo "📦 Installing UI dependencies with Bun..."
	@cd src/ui && bun install

# ============================================================================
# 🚀 FULL-STACK DEVELOPMENT
# ============================================================================

dev-full: ## 🚀 Start full development stack (backend + frontend)
	@echo "🚀 Starting full development stack..."
	@echo "This will start Service A, Service B, Chart Server, Control Server, and UI"
	@echo "Make sure Redis and MongoDB are running first!"
	@$(MAKE) -j5 service-a service-b chart-server control-server ui

dev-backend: ## 🔧 Start all backend services
	@echo "🔧 Starting all backend services..."
	@$(MAKE) -j4 service-a service-b chart-server control-server

dev-setup: ## ⚙️ Initial setup for development (install all deps)
	@echo "⚙️ Setting up development environment..."
	@echo "Installing Go dependencies..."
	@$(MAKE) deps
	@echo "Installing UI dependencies..."
	@$(MAKE) ui-install
	@echo "✅ Development environment ready!"

dev-clean: ## 🧹 Clean all development artifacts
	@echo "🧹 Cleaning all development artifacts..."
	@$(MAKE) clean
	@$(MAKE) ui-clean
	@echo "✅ All artifacts cleaned!"

ui-env: ## ⚙️ Create .env.local for UI (with default values)
	@echo "⚙️ Creating .env.local for UI..."
	@mkdir -p src/ui
	@echo "# Redis Configuration (must match configs/shared.yaml)" > src/ui/.env.local
	@echo "REDIS_HOST=localhost" >> src/ui/.env.local
	@echo "REDIS_PORT=6379" >> src/ui/.env.local
	@echo "REDIS_DB=0" >> src/ui/.env.local
	@echo "REDIS_KEY_PREFIX=smc_go" >> src/ui/.env.local
	@echo "" >> src/ui/.env.local
	@echo "# MongoDB Configuration" >> src/ui/.env.local
	@echo "MONGODB_URI=mongodb://localhost:27017" >> src/ui/.env.local
	@echo "MONGODB_DB=smart_money_trading" >> src/ui/.env.local
	@echo "✅ Created src/ui/.env.local with default configuration"
	@echo "📝 Edit the file if you need different settings"

# ============================================================================
# 🛠️ DEVELOPMENT TOOLS
# ============================================================================

build: ## 🔨 Build all services
	@echo "🔨 Building all services..."
	@for service in service_a service_b service_c service_d; do \
		echo "Building $$service..."; \
		go build -o bin/$$service ./cmd/$$service; \
	done
	@echo "Building chart_server..."
	@go build -o bin/chart_server ./services/chart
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

monitor: ## 📺 Monitor running services (Use system tools)
	@echo "💡 Use system monitoring tools instead:"
	@echo "   ps aux | grep 'go run.*service_'"
	@echo "   make status"

chart-server: ## 📈 Start chart visualization server
	@echo "📈 Starting chart server..."
	go run ./services/chart

control-server: ## 🎛️ Start service control server
	@echo "🎛️ Starting service control server..."
	go run ./cmd/service_control_server

# ============================================================================
# 🧪 TESTING & VALIDATION TOOLS
# ============================================================================

test-choch: ## 🔍 Test Change of Character detection (REMOVED)
	@echo "❌ This tool has been removed as part of code cleanup"
	@echo "💡 Use validation tools instead: make validate-direction"

test-poi: ## 🎯 Test Point of Interest system (REMOVED)
	@echo "❌ POI batch test tool removed as part of cleanup"
	@echo "💡 Use validation tools instead: make validate-direction"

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
	-@go run ./cmd/get_symbol_direction --symbol $(SYMBOL) --config ./configs/service_a.yaml
	@echo ""
	@echo "🎯 Step 2: Liquidation Zones"
	@echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
	-@go run ./cmd/validate_step2_liquidation --symbol $(SYMBOL) --config ./configs/service_b.yaml
	@echo ""
	@echo "✅ Analysis complete for $(SYMBOL)"

direction-symbol: ## 🧭 Get direction for single symbol (SYMBOL=BTCUSDT)
	@if [ -z "$(SYMBOL)" ]; then \
		echo "❌ Error: Please specify SYMBOL. Example: make direction-symbol SYMBOL=BTCUSDT"; \
		exit 1; \
	fi
	@echo "🧭 Direction analysis for $(SYMBOL)..."
	-@go run ./cmd/get_symbol_direction --symbol $(SYMBOL) --config ./configs/service_a.yaml

validate-symbol-direction: ## ✅ Validate direction for single symbol (SYMBOL=BTCUSDT)
	@if [ -z "$(SYMBOL)" ]; then \
		echo "❌ Error: Please specify SYMBOL. Example: make validate-symbol-direction SYMBOL=BTCUSDT"; \
		exit 1; \
	fi
	@echo "✅ Validating direction for $(SYMBOL)..."
	-@go run ./cmd/validate_step1_direction --symbol $(SYMBOL) --config ./configs/service_a.yaml

validate-symbol-liquidation: ## 🎯 Validate liquidation zones for single symbol (SYMBOL=BTCUSDT)
	@if [ -z "$(SYMBOL)" ]; then \
		echo "❌ Error: Please specify SYMBOL. Example: make validate-symbol-liquidation SYMBOL=BTCUSDT"; \
		exit 1; \
	fi
	@echo "🎯 Validating liquidation zones for $(SYMBOL)..."
	-@go run ./cmd/validate_step2_liquidation --symbol $(SYMBOL) --config ./configs/service_b.yaml

validate-symbol-execution: ## 🚀 Validate execution for single symbol (SYMBOL=BTCUSDT)
	@if [ -z "$(SYMBOL)" ]; then \
		echo "❌ Error: Please specify SYMBOL. Example: make validate-symbol-execution SYMBOL=BTCUSDT"; \
		exit 1; \
	fi
	@echo "🚀 Validating execution for $(SYMBOL)..."
	-@go run ./cmd/validate_step3_execution --symbol $(SYMBOL) --config ./configs/service_c.yaml

show-sl-tp: ## 📏 Show SL/TP levels for symbol and direction (SYMBOL=BTCUSDT DIRECTION=long)
	@if [ -z "$(SYMBOL)" ] || [ -z "$(DIRECTION)" ]; then \
		echo "❌ Error: Please specify both SYMBOL and DIRECTION. Example: make show-sl-tp SYMBOL=BTCUSDT DIRECTION=long"; \
		exit 1; \
	fi
	@echo "📏 SL/TP levels for $(SYMBOL) $(DIRECTION)..."
	-@go run ./cmd/show_sl_tp_levels --symbol $(SYMBOL) --direction $(DIRECTION) --config ./configs/service_c.yaml

# ============================================================================
# 📊 ANALYSIS TOOLS
# ============================================================================

market-precision: ## 🎯 Check market precision settings (REMOVED)
	@echo "❌ This debug tool has been removed"
	@echo "💡 Market precision is handled automatically in the UI utils"

sl-tp-levels: ## 📏 Show stop-loss and take-profit levels
	@echo "📏 Showing SL/TP levels..."
	go run ./cmd/show_sl_tp_levels

symbol-direction: ## 🧭 Get symbol direction analysis
	@echo "🧭 Analyzing symbol direction..."
	go run ./cmd/get_symbol_direction

parity-check: ## ⚖️ Run parity validation checks
	@echo "⚖️ Running parity checks..."
	go run ./cmd/parity_check

insert-signals: ## 📝 Insert sample trading signals (REMOVED)
	@echo "❌ Sample signal insertion tool removed"  
	@echo "💡 Use the UI or API to create signals instead"

# ============================================================================
# 🚦 PROCESS MANAGEMENT
# ============================================================================

stop: ## 🛑 Stop all running processes (gentle)
	@echo "🛑 Stopping all services..."
	@pkill -f "go run.*service_" || echo "No Go services running"
	@pkill -f "npm run dev" || echo "No npm dev server running"
	@pkill -f "bun run dev" || echo "No bun dev server running"
	@pkill -f "next-server" || echo "No Next.js server running"

kill: ## ⚡ Force kill all processes
	@echo "⚡ Force killing all services..."
	@pkill -9 -f "go run.*service_" || echo "No Go services running"
	@pkill -9 -f "npm run dev" || echo "No npm dev server running"
	@pkill -9 -f "bun run dev" || echo "No bun dev server running"
	@pkill -9 -f "next-server" || echo "No Next.js server running"

stop-backend: ## 🛑 Stop only backend services
	@echo "🛑 Stopping backend services..."
	@pkill -f "go run.*service_" || echo "No Go services running"

stop-frontend: ## 🛑 Stop only frontend services
	@echo "🛑 Stopping frontend services..."
	@pkill -f "npm run dev" || echo "No npm dev server running"
	@pkill -f "bun run dev" || echo "No bun dev server running"
	@pkill -f "next-server" || echo "No Next.js server running"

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
web: ui ## 🔥 Quick shortcut for UI (web frontend)
frontend: ui ## 🔥 Another shortcut for UI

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

docs: ## 📖 Show available documentation
	@echo "📖 Available documentation:"
	@find docs/ -name "*.md" 2>/dev/null | head -10 || echo "No docs/ directory found"

# ============================================================================
# 🎨 DEVELOPMENT HELPERS
# ============================================================================

fmt: ## 🎨 Format Go and frontend code
	@echo "🎨 Formatting Go code..."
	go fmt ./...
	@echo "🎨 Formatting frontend code..."
	@if [ -d "src/ui" ]; then \
		cd src/ui && npm run format 2>/dev/null || echo "⚠️  Frontend formatting skipped (run 'npm install' in src/ui first)"; \
	fi

fmt-go: ## 🎨 Format Go code only
	@echo "🎨 Formatting Go code..."
	go fmt ./...

fmt-ui: ## 🎨 Format frontend code only
	@echo "🎨 Formatting frontend code..."
	@cd src/ui && npm run format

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
	@echo "🎨 Frontend Services:"
	@ps aux | grep -E "(npm run dev|bun run dev|next-server)" | grep -v grep || echo "No frontend services running"
	@echo ""
	@echo "📋 Recent terminal outputs:"
	@find ~/.cursor/projects -name "*.txt" -path "*/terminals/*" -newer ~/.cursor/projects -exec basename {} \; 2>/dev/null | head -3 || echo "No recent terminal outputs"