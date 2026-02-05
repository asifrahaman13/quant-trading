# Consolidated Chart Server Setup

## 🏗️ Simplified Architecture

The system now uses **ONE consolidated server** that handles everything:

```
Frontend (Next.js) → Consolidated Chart Server (Port 8081) → Everything
     ↓                           ↓                              ↓
   Port 3000                Port 8081                Services A/B/C + Charts
```

## ⚙️ Environment Configuration

All services are now controlled via **one server** on port 8081:

```bash
# Consolidated Chart Server Configuration
CHART_SERVER_PORT=8081
NEXT_PUBLIC_CHART_SERVER_URL=http://localhost:8081
PROJECT_ROOT=/home/asifr/code/scalping/go-scalping

# Other existing configurations...
```

**Key Benefits:**
- **Single Server**: Everything goes through port 8081 - no confusion!
- **No Port Juggling**: One server handles charts + service operations
- **Simplified Setup**: Start one server instead of two
- **Environment Based**: Still fully configurable via .env

## 🚀 Starting Services (Simplified!)

### 1. Configure Environment Variables

Make sure your `.env` file has:

```bash
# Consolidated Chart Server Configuration
CHART_SERVER_PORT=8081
NEXT_PUBLIC_CHART_SERVER_URL=http://localhost:8081
PROJECT_ROOT=/home/asifr/code/scalping/go-scalping

# Other existing configurations...
```

### 2. Start the Consolidated Server (Only One Server Needed!)

```bash
# Terminal 1: Consolidated Chart Server (handles EVERYTHING)
source .env && CHART_SERVER_PORT=8081 go run ./cmd/chart_server
```

This will start the server on port 8081 and show:
```
✅ Redis connected db=0 host=localhost port=6379 service=chart_server
Starting Chart Server port=:8081 service=chart_server
```

### 3. Start the Next.js Frontend

```bash
# Terminal 2: Frontend
cd src/ui
bun run dev
# or npm run dev
```

## 📡 **Where to See Logs**

### All Service Logs (Terminal 1)
**Everything now appears in Terminal 1** where the chart server runs:

- **Direction Analysis**: `🎯 Starting direction analysis...` → `✅ Direction analysis completed successfully`
- **Liquidation Analysis**: `💧 Starting liquidation analysis...` → `✅ Liquidation analysis completed successfully`
- **Execution Control**: `▶️ Starting execution service...` → `✅ Execution service started (PID: xxx)`
- **Chart Requests**: `Fetching candles for chart symbol=BTCUSDT`

### Detailed Service Logs
All service analysis and execution logs now appear in **Terminal 1** - the same place as chart operations!

## 🎯 **Benefits of Consolidated Architecture**

1. **One Server Rules All**: Port 8081 handles charts, service operations, and zone editing
2. **No Port Confusion**: Everything uses the same server and port
3. **Centralized Logging**: All logs appear in one terminal
4. **Simpler Setup**: Start one Go server instead of juggling multiple servers
5. **Same Environment Config**: All URLs point to the same consolidated server
6. **Better Performance**: No inter-server communication overhead

## 🔧 **Available Endpoints (All on Port 8081)**

### Chart Operations
```bash
# Get candles and zones
curl http://localhost:8081/api/candles/BTCUSDT?timeframe=4h&limit=70

# Update liquidation zones
curl -X PUT http://localhost:8081/api/zones/BTCUSDT \
  -H "Content-Type: application/json" \
  -d '[{"type":"resistance","high":50000,"low":49000}]'
```

### Service Operations
```bash
# Run direction analysis
curl -X POST http://localhost:8081/api/services/direction/run

# Run liquidation analysis  
curl -X POST http://localhost:8081/api/services/liquidation/run

# Control execution service
curl http://localhost:8081/api/services/execution/control
curl -X POST http://localhost:8081/api/services/execution/control \
  -H "Content-Type: application/json" \
  -d '{"action":"start"}'
```

## 📋 **Old vs New**

| Aspect | Old Architecture | New Architecture |
|--------|------------------|------------------|
| **Servers** | Service Control (8080) + Chart (8081) | Consolidated Chart Server (8081) |
| **Logs** | Scattered across 2 terminals | All in Terminal 1 |
| **Frontend Calls** | Mixed ports (8080/8081) | Single port (8081) |
| **Setup Complexity** | Start 2 Go servers | Start 1 Go server |
| **Port Management** | Remember which port does what | Everything on 8081 |

## 🎉 **Usage**

1. **Configure .env** with port 8081
2. **Start one server** (Terminal 1): Chart server handles everything
3. **Start frontend** (Terminal 2)
4. **Use UI buttons** - all logs appear in Terminal 1
5. **Or call APIs directly** - everything goes to port 8081

**No more port 8080!** Everything is on **port 8081**! 🚀

## 💡 **What This Means**

- ✅ Click direction analysis → calls port 8081 → logs in Terminal 1
- ✅ Click liquidation analysis → calls port 8081 → logs in Terminal 1  
- ✅ Start/stop execution → calls port 8081 → logs in Terminal 1
- ✅ View/edit charts → calls port 8081 → logs in Terminal 1

**One server, one port, one terminal for all logs!** 🎯