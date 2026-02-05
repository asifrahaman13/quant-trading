# Service Control APIs

Easy web-based control for all trading services through the UI.

## 🎯 Overview

Instead of manually starting `service_a`, `service_b`, and `service_c` from command line, you can now control everything from the web interface with simple button clicks.

**Key Changes:**
- Services A & B now support `-once` flag for single-cycle execution
- No more timeouts needed - services exit naturally after one cycle
- Trading controls moved to trades page only for better UX

## 📡 Available APIs

### 1. Direction Analysis (Service A)
**Endpoint:** `POST /api/services/direction/run`

**Description:** Runs one cycle of market direction analysis using the new `-once` flag

**How it works:**
- Spawns `go run ./cmd/service_a -once`
- Service runs one complete analysis cycle and exits
- Returns immediately when process completes (no timeout needed)

**Response:**
```json
{
  "success": true,
  "message": "Direction analysis completed successfully",
  "output": "... last 500 chars of service output ..."
}
```

### 2. Liquidation Analysis (Service B)
**Endpoint:** `POST /api/services/liquidation/run`

**Description:** Runs one cycle of liquidation zone analysis using the new `-once` flag

**How it works:**
- Spawns `go run ./cmd/service_b -once`
- Service runs one complete analysis cycle and exits
- Returns immediately when process completes (no timeout needed)

**Response:**
```json
{
  "success": true,
  "message": "Liquidation analysis completed successfully", 
  "output": "... last 500 chars of service output ..."
}
```

### 3. Trade Execution Control (Service C)

#### Get Status
**Endpoint:** `GET /api/services/execution/control`

**Response:**
```json
{
  "status": "running",
  "running": true,
  "pid": 12345
}
```

#### Start/Stop Trading
**Endpoint:** `POST /api/services/execution/control`

**Request:**
```json
{
  "action": "start"  // or "stop"
}
```

**Response:**
```json
{
  "success": true,
  "message": "Service C (Trade Execution) started successfully",
  "status": "running",
  "pid": 12345
}
```

## 🖥️ UI Controls (Updated Layout)

### Directions Page
- **🔄 Run Direction Analysis** - Execute Service A once
- **Refresh** - Reload directions data
- ~~Trading controls removed~~ - moved to trades page

### Liquidation Page  
- **🔄 Run Liquidation Analysis** - Execute Service B once
- **Refresh** - Reload liquidation data

### Trades Page
- **▶️ Start Trading** / **⏹️ Stop Trading** - Control Service C
- **Trading: [STATUS]** - Real-time status display

## 🚀 Usage Examples

### Using cURL

```bash
# Run direction analysis (single cycle)
curl -X POST http://localhost:3000/api/services/direction/run

# Run liquidation analysis (single cycle)
curl -X POST http://localhost:3000/api/services/liquidation/run

# Start trading
curl -X POST http://localhost:3000/api/services/execution/control \
  -H "Content-Type: application/json" \
  -d '{"action":"start"}'

# Stop trading
curl -X POST http://localhost:3000/api/services/execution/control \
  -H "Content-Type: application/json" \
  -d '{"action":"stop"}'

# Check trading status
curl http://localhost:3000/api/services/execution/control
```

### Using the Web UI

1. **Directions Page** (`/directions`)
   - Click "🔄 Run Direction Analysis" to update market directions
   - Data refreshes automatically after completion

2. **Liquidation Page** (`/liquidation`) 
   - Click "🔄 Run Liquidation Analysis" to update POI zones
   - Edit zones manually if needed

3. **Trades Page** (`/trades`)
   - Monitor live trades  
   - Control trading execution with start/stop buttons
   - See real-time trading status

## ⚙️ How It Works

### Service A & B (Analysis Services) - NEW APPROACH
- **Single-cycle execution:** Use `-once` flag to run analysis once and exit
- **Natural completion:** No timeouts needed - services exit after completion
- **Faster response:** APIs return immediately when Go process finishes
- **Output capture:** Last 500 characters returned for debugging
- **Auto-refresh:** UI automatically refreshes data after completion

### Service C (Trading Execution) - UNCHANGED  
- **Persistent process:** Runs continuously until stopped
- **Process management:** Tracks PID and status globally
- **Graceful shutdown:** SIGTERM first, then SIGKILL if needed
- **Status monitoring:** Real-time status updates in UI

## 🔧 Technical Implementation

### Go Service Modifications

Both Service A and Service B now support the `-once` flag:

**service_a/main.go:**
```go
once := flag.Bool("once", false, "Run one analysis cycle and exit (for API calls)")

if *once {
    log.Info().Msg("🎯 Running single direction analysis cycle")
    if err := svc.RunAnalysisCycle(ctx); err != nil {
        log.Fatal().Err(err).Msg("Analysis cycle failed")
    }
    log.Info().Msg("✅ Single analysis cycle completed")
} else {
    // Run continuously (default behavior)
    if err := svc.Run(ctx, 0); err != nil {
        // ... continuous loop
    }
}
```

### API Implementation

**Direction/Liquidation APIs:**
```typescript
const service = spawn('go', ['run', `./cmd/service_${type}`, '-once'], {
  cwd: process.cwd(),
  stdio: ['ignore', 'pipe', 'pipe']
});

// Service exits naturally after one cycle - no timeout needed
service.on('close', (code) => {
  if (code === 0) {
    resolve({ success: true, message: 'Analysis completed successfully' });
  } else {
    resolve({ success: false, message: `Analysis failed with exit code ${code}` });
  }
});
```

## 📋 CLI Commands Still Available

The original CLI commands still work with both modes:

```bash
# Single-cycle execution (NEW)
go run ./cmd/service_a -once     # Direction analysis (once)
go run ./cmd/service_b -once     # Liquidation analysis (once)

# Continuous execution (ORIGINAL)
go run ./cmd/service_a           # Direction analysis (continuous)
go run ./cmd/service_b           # Liquidation analysis (continuous) 
go run ./cmd/service_c           # Trade execution (continuous)

# Use the scripts (continuous mode)
./run_services.sh                # Start all services
```

## 🎉 Benefits of New Approach

✅ **Faster APIs:** No artificial timeouts - services return when done  
✅ **Cleaner Code:** Services handle their own completion logic  
✅ **More Reliable:** No race conditions with timeout killing  
✅ **Better UX:** Trading controls centralized on trades page  
✅ **Backwards Compatible:** CLI usage unchanged for continuous mode  
✅ **Natural Flow:** Single cycles for manual analysis, continuous for automation  

## 🔄 Migration Notes

- **Service A & B:** Added `-once` flag support, maintaining backwards compatibility
- **APIs:** Removed timeout logic, now rely on natural process completion  
- **UI:** Moved trading controls from directions page to trades page only
- **CLI:** Both `-once` and continuous modes available for all services

Now you can manage your entire trading system from the web interface with proper single-cycle control! 🚀