# Running the Service Control Server

## 🏗️ New Architecture

The system now uses a dedicated Go HTTP server for service control:

```
Frontend (Next.js) → Go Service Control Server → Services A/B/C
     ↓                        ↓                      ↓
   Port 3000            Configurable Port        Direct execution
```

## ⚙️ Environment Configuration

The system is now fully configurable via environment variables in `.env`:

```bash
# Service Control Server Configuration
SERVICE_CONTROL_SERVER_URL=http://localhost:8080
SERVICE_CONTROL_SERVER_PORT=8080
PROJECT_ROOT=/home/asifr/code/scalping/go-scalping

# Chart Server Configuration  
CHART_SERVER_URL=http://localhost:8081
CHART_SERVER_PORT=8081
NEXT_PUBLIC_CHART_SERVER_URL=http://localhost:8081
```

**Key Benefits:**
- **No Hardcoded Values**: All URLs and ports configurable
- **Environment Specific**: Different configs for dev/staging/production  
- **Easy Deployment**: Just update .env for different environments

## 🚀 Starting Services

### 1. Configure Environment Variables

Make sure your `.env` file has:

```bash
# Service Control Server Configuration  
SERVICE_CONTROL_SERVER_URL=http://localhost:8080
SERVICE_CONTROL_SERVER_PORT=8080
PROJECT_ROOT=/home/asifr/code/scalping/go-scalping

# Other existing configurations...
```

### 2. Start the Service Control Server (Required)

```bash
# Terminal 1: Go Service Control Server  
source .env && go run ./cmd/service_control_server
```

This will start the server using your configured port and show:
```
🚀 Service Control Server starting on port :8080
📁 Project root: /home/asifr/code/scalping/go-scalping
📡 Available endpoints:
   POST /api/services/direction/run
   POST /api/services/liquidation/run  
   GET/POST /api/services/execution/control
   GET /health
```

### 3. Start the Chart Server (Optional - for liquidation charts)

```bash  
# Terminal 2: Chart Server
source .env && CHART_SERVER_PORT=$CHART_SERVER_PORT go run ./cmd/chart_server
```

### 4. Start the Next.js Frontend

```bash
# Terminal 3: Frontend
cd src/ui
bun run dev
# or npm run dev
```

## 📡 **Where to See Logs**

### Service Control Logs (Terminal 1)
- **Direction Analysis**: `🎯 Starting direction analysis...` → `✅ Direction analysis completed successfully`
- **Liquidation Analysis**: `💧 Starting liquidation analysis...` → `✅ Liquidation analysis completed successfully`
- **Execution Control**: `▶️ Starting execution service...` → `✅ Execution service started (PID: xxx)`

### Detailed Service Logs
When services run, you'll see their detailed output in the **same terminal** (Terminal 1) where the service control server is running. No more searching across multiple terminals!

## 🎯 **Benefits of New Architecture**

1. **Environment Based**: Fully configurable via `.env` - no hardcoded values
2. **Centralized Logging**: All service logs appear in one terminal (service control server)
3. **Better Process Management**: Go server handles process lifecycle properly
4. **Cleaner APIs**: Next.js just proxies to Go server, no complex spawning logic
5. **Easier Debugging**: Clear separation of concerns
6. **Production Ready**: Can easily deploy Go server independently
7. **Port Flexibility**: Configure any port via environment variables

## 🔧 **API Endpoints**

The Go server provides these endpoints (using your configured URL):

### Health Check
```bash
curl http://localhost:8080/health
```

### Run Direction Analysis  
```bash
curl -X POST http://localhost:8080/api/services/direction/run
```

### Run Liquidation Analysis
```bash
curl -X POST http://localhost:8080/api/services/liquidation/run
```

### Control Execution Service
```bash
# Get status
curl http://localhost:8080/api/services/execution/control

# Start execution
curl -X POST http://localhost:8080/api/services/execution/control \
  -H "Content-Type: application/json" \
  -d '{"action":"start"}'

# Stop execution  
curl -X POST http://localhost:8080/api/services/execution/control \
  -H "Content-Type: application/json" \
  -d '{"action":"stop"}'
```

## 📋 **Old vs New**

| Aspect | Old Architecture | New Architecture |
|--------|------------------|------------------|
| **Configuration** | Hardcoded URLs/ports | Environment variables |
| **Process Spawning** | Next.js spawns Go processes | Go server manages processes |
| **Log Location** | Scattered across Next.js terminal | Centralized in Go server terminal |
| **Process Management** | Complex timeout/kill logic | Native Go process management |
| **API Simplicity** | Complex spawning code | Simple HTTP proxy |
| **Production Readiness** | Node.js managing Go processes | Go managing Go processes |
| **Port Flexibility** | Fixed ports | Configurable via .env |

## 🎉 **Usage**

1. **Configure .env** with your desired URLs and ports
2. **Start the service control server** (Terminal 1) with `source .env && go run ./cmd/service_control_server`
3. **Start the frontend** (Terminal 3)  
4. **Use the UI buttons** - logs will appear in Terminal 1
5. **Or call APIs directly** - same logs in Terminal 1

All service analysis and execution logs now appear in **one place** - the service control server terminal! 🚀

## 🔄 **Different Environments**

**Development:**
```bash
SERVICE_CONTROL_SERVER_URL=http://localhost:8080
SERVICE_CONTROL_SERVER_PORT=8080
```

**Production:**
```bash  
SERVICE_CONTROL_SERVER_URL=http://your-server.com:8080
SERVICE_CONTROL_SERVER_PORT=8080
```

**Docker/Containerized:**
```bash
SERVICE_CONTROL_SERVER_URL=http://service-control:8080
SERVICE_CONTROL_SERVER_PORT=8080
```