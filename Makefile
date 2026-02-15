# Go Scalping Trading System Makefile
# Makes development and running services much easier!

.PHONY: help build test clean run-* stop kill logs

# Default target
help: ## Show this help message
	@echo "🚀 Go Scalping Trading System"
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

execution: ## 🚀 Run Execution Service (trade execution)
	@echo "🚀 Starting Execution Service..."
	go run ./cmd/service_execution --config ./configs/service_execution.yaml

order-manager: ## 📋 Run Order Manager Service (order management)
	@echo "📋 Starting Order Manager Service..."
	go run ./cmd/service_order_manager --config ./configs/service_order_manager.yaml

server: ## 📈 Start API server (charts and data)
	@echo "📈 Starting API server..."
	go run ./services/server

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
	@echo "This will start Direction, Liquidation, Server, and UI"
	@echo "Make sure Redis and MongoDB are running first!"
	@$(MAKE) -j4 direction liquidation server ui

dev-backend: ## 🔧 Start all backend services
	@echo "🔧 Starting all backend services..."
	@$(MAKE) -j4 direction liquidation execution server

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
	@for service in service_direction service_liquidation service_execution service_order_manager; do \
		echo "Building $$service..."; \
		go build -o bin/$$service ./cmd/$$service; \
	done
	@echo "Building server..."
	@go build -o bin/server ./services/server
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

control-server: ## 🎛️ Start service control server
	@echo "🎛️ Starting service control server..."
	go run ./cmd/service_control_server

# ============================================================================
# 🧪 TESTING & VALIDATION TOOLS
# ============================================================================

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

dir: direction ## 🔥 Quick shortcut for Direction Service
liq: liquidation ## 🔥 Quick shortcut for Liquidation Service
exec: execution ## 🔥 Quick shortcut for Execution Service
om: order-manager ## 🔥 Quick shortcut for Order Manager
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

# ============================================================================
# 🐳 DOCKER COMMANDS
# ============================================================================

docker-up: ## 🐳 Start all services with Docker Compose (production)
	@echo "🐳 Starting all services with Docker Compose..."
	docker compose up -d

docker-up-build: ## 🐳 Build and start all services with Docker Compose
	@echo "🐳 Building and starting all services..."
	docker compose up -d --build

docker-dev: ## 🐳 Start development environment with Docker Compose
	@echo "🐳 Starting development environment..."
	docker compose --profile dev up -d

docker-dev-build: ## 🐳 Build and start development environment
	@echo "🐳 Building and starting development environment..."
	docker compose --profile dev up -d --build

docker-down: ## 🐳 Stop all Docker services
	@echo "🐳 Stopping all Docker services..."
	docker compose down

docker-down-v: ## 🐳 Stop all Docker services and remove volumes
	@echo "🐳 Stopping all Docker services and removing volumes..."
	docker compose down -v

docker-logs: ## 🐳 Show logs from all Docker services
	@echo "🐳 Showing Docker logs..."
	docker compose logs -f

docker-logs-service: ## 🐳 Show logs for specific service (SERVICE=direction)
	@if [ -z "$(SERVICE)" ]; then \
		echo "❌ Error: Please specify SERVICE. Example: make docker-logs-service SERVICE=direction"; \
		exit 1; \
	fi
	docker compose logs -f $(SERVICE)

docker-ps: ## 🐳 Show running Docker containers
	@echo "🐳 Running Docker containers:"
	docker compose ps

docker-restart: ## 🐳 Restart all Docker services
	@echo "🐳 Restarting all Docker services..."
	docker compose restart

docker-restart-service: ## 🐳 Restart specific service (SERVICE=direction)
	@if [ -z "$(SERVICE)" ]; then \
		echo "❌ Error: Please specify SERVICE. Example: make docker-restart-service SERVICE=direction"; \
		exit 1; \
	fi
	docker compose restart $(SERVICE)

docker-build: ## 🐳 Build all Docker images
	@echo "🐳 Building all Docker images..."
	docker compose build

docker-pull: ## 🐳 Pull latest base images
	@echo "🐳 Pulling latest base images..."
	docker compose pull

docker-clean: ## 🐳 Remove all Docker images and containers for this project
	@echo "🐳 Cleaning Docker resources..."
	docker compose down -v --rmi all

docker-shell: ## 🐳 Open shell in service container (SERVICE=direction)
	@if [ -z "$(SERVICE)" ]; then \
		echo "❌ Error: Please specify SERVICE. Example: make docker-shell SERVICE=direction"; \
		exit 1; \
	fi
	docker compose exec $(SERVICE) sh

# ============================================================================
# 🐳 DOCKER INDIVIDUAL SERVICES
# ============================================================================

docker-direction: ## 🐳 Start only Direction Service in Docker
	@echo "🐳 Starting Direction Service..."
	docker compose up -d redis direction

docker-liquidation: ## 🐳 Start only Liquidation Service in Docker
	@echo "🐳 Starting Liquidation Service..."
	docker compose up -d redis liquidation

docker-execution: ## 🐳 Start only Execution Service in Docker
	@echo "🐳 Starting Execution Service..."
	docker compose up -d redis mongodb execution

docker-order-manager: ## 🐳 Start only Order Manager in Docker
	@echo "🐳 Starting Order Manager..."
	docker compose up -d redis order_manager

docker-server: ## 🐳 Start only API Server in Docker
	@echo "🐳 Starting API Server..."
	docker compose up -d redis mongodb server

docker-ui: ## 🐳 Start only UI in Docker
	@echo "🐳 Starting UI..."
	docker compose up -d ui

docker-infra: ## 🐳 Start only infrastructure (Redis + MongoDB)
	@echo "🐳 Starting infrastructure services..."
	docker compose up -d redis mongodb

docker-backend: ## 🐳 Start all backend services (no UI)
	@echo "🐳 Starting all backend services..."
	docker compose up -d redis mongodb direction liquidation execution order_manager server

# Quick Docker shortcuts
dc-up: docker-up ## 🔥 Quick shortcut for docker-up
dc-down: docker-down ## 🔥 Quick shortcut for docker-down
dc-logs: docker-logs ## 🔥 Quick shortcut for docker-logs
dc-ps: docker-ps ## 🔥 Quick shortcut for docker-ps
