# Performance Profiling

This guide covers CPU, memory, and goroutine profiling for the trading system using Go's built-in pprof tooling.

## Quick Start

```bash
# Collect all profiles from web server (30 second CPU profile)
make profile

# Or collect specific profiles
make profile-cpu DURATION=60    # 60 second CPU profile
make profile-heap               # Memory/heap profile
make profile-goroutine          # Goroutine profile
make profile-allocs             # Allocation profile
make profile-trace DURATION=5   # Execution trace

# View profiles
make profile-view TYPE=cpu      # Open in browser
make profile-top TYPE=heap      # Show top consumers
```

---

## pprof Endpoints

All services expose pprof endpoints for profiling:

### Web Server (Port 3000)

```
http://localhost:3000/debug/pprof/           # Index
http://localhost:3000/debug/pprof/profile    # CPU profile (30s default)
http://localhost:3000/debug/pprof/heap       # Heap/memory profile
http://localhost:3000/debug/pprof/goroutine  # Goroutine profile
http://localhost:3000/debug/pprof/allocs     # Allocation profile
http://localhost:3000/debug/pprof/block      # Block profile
http://localhost:3000/debug/pprof/mutex      # Mutex profile
http://localhost:3000/debug/pprof/trace      # Execution trace
```

### Service-Specific Ports

Each service runs its own pprof server on a dedicated port:

| Service | pprof Port | Endpoint |
|---------|------------|----------|
| Web Server | 6060 | `http://localhost:6060/debug/pprof/` |
| Execution | 6061 | `http://localhost:6061/debug/pprof/` |
| Watchlist | 6062 | `http://localhost:6062/debug/pprof/` |
| Liquidation | 6063 | `http://localhost:6063/debug/pprof/` |
| Direction | 6064 | `http://localhost:6064/debug/pprof/` |
| Order Manager | 6065 | `http://localhost:6065/debug/pprof/` |

---

## Profile Types

### CPU Profile

Captures where the program spends CPU time.

```bash
# Collect 30 second CPU profile
make profile-cpu

# Collect 60 second CPU profile
make profile-cpu DURATION=60

# From specific service port
make profile-cpu PORT=6061 DURATION=30

# Manual collection
curl "http://localhost:3000/debug/pprof/profile?seconds=30" > cpu.prof
```

**Best for**: Finding hot functions, optimization targets, CPU bottlenecks.

### Heap Profile

Captures current memory allocations (live objects).

```bash
# Collect heap profile
make profile-heap

# From specific service
make profile-heap PORT=6062

# Manual collection
curl "http://localhost:3000/debug/pprof/heap" > heap.prof
```

**Best for**: Finding memory leaks, high memory usage, allocation patterns.

### Allocation Profile

Captures all allocations since program start (including freed memory).

```bash
# Collect allocations profile
make profile-allocs

# Manual collection
curl "http://localhost:3000/debug/pprof/allocs" > allocs.prof
```

**Best for**: Finding allocation-heavy code paths, GC pressure sources.

### Goroutine Profile

Captures stack traces of all current goroutines.

```bash
# Collect goroutine profile
make profile-goroutine

# Manual collection
curl "http://localhost:3000/debug/pprof/goroutine" > goroutine.prof

# Get goroutine count
curl "http://localhost:3000/debug/pprof/goroutine?debug=1" | head -1
```

**Best for**: Finding goroutine leaks, deadlocks, concurrency issues.

### Execution Trace

Captures detailed execution events for trace analysis.

```bash
# Collect 5 second trace
make profile-trace DURATION=5

# Manual collection
curl "http://localhost:3000/debug/pprof/trace?seconds=5" > trace.out

# View trace
go tool trace trace.out
```

**Best for**: Understanding scheduling, latency, GC pauses, syscalls.

### Block Profile

Captures goroutine blocking events (waiting on channels, mutexes).

```bash
# Manual collection
curl "http://localhost:3000/debug/pprof/block" > block.prof
```

**Best for**: Finding contention, synchronization bottlenecks.

### Mutex Profile

Captures mutex contention.

```bash
# Manual collection
curl "http://localhost:3000/debug/pprof/mutex" > mutex.prof
```

**Best for**: Finding lock contention, mutex bottlenecks.

---

## Analyzing Profiles

### Interactive Web UI

```bash
# Open profile in browser (starts server on :8080)
go tool pprof -http=:8080 profiles/cpu_*.prof

# Or use make command
make profile-view TYPE=cpu
make profile-view TYPE=heap
```

The web UI provides:
- **Graph**: Visual call graph
- **Flame Graph**: Flame graph visualization
- **Top**: Top functions by resource usage
- **Source**: Annotated source code
- **Disassembly**: Annotated assembly

### Command Line

```bash
# Top 10 CPU consumers
go tool pprof -top profiles/cpu_*.prof

# Top 20 memory allocators
go tool pprof -top -n 20 profiles/heap_*.prof

# Interactive mode
go tool pprof profiles/cpu_*.prof
(pprof) top10
(pprof) list functionName
(pprof) web
```

### Common pprof Commands

```bash
# In interactive mode:
top10           # Top 10 functions
top20 -cum      # Top 20 by cumulative time
list funcName   # Show source for function
web             # Open graph in browser
weblist funcName # Show annotated source in browser
pdf             # Generate PDF report
```

---

## Profiling Scripts

### Full Profile Collection

```bash
# Run the profile script (collects CPU, heap, goroutine, allocs)
./scripts/profile.sh

# With custom duration
./scripts/profile.sh 60
```

### Profile Comparison

```bash
# Compare two CPU profiles
go tool pprof -base profiles/cpu_before.prof profiles/cpu_after.prof

# Show difference
go tool pprof -diff_base=profiles/cpu_before.prof profiles/cpu_after.prof
```

---

## Best Practices

### When to Profile

1. **CPU Profile**: When response times are slow or CPU usage is high
2. **Heap Profile**: When memory usage grows unexpectedly
3. **Goroutine Profile**: When goroutine count keeps increasing
4. **Trace**: When investigating latency spikes or scheduling issues

### Profiling Tips

1. **Warm up first**: Let the service run for a few minutes before profiling
2. **Generate load**: Make requests during CPU profiling to capture real work
3. **Multiple samples**: Collect several profiles to identify consistent patterns
4. **Compare profiles**: Use `-base` flag to compare before/after optimization

### Production Profiling

pprof endpoints are safe for production use:
- CPU profiling has minimal overhead when not active
- Heap/goroutine profiles are point-in-time snapshots
- Consider restricting access in production (firewall, auth)

---

## Troubleshooting

### pprof Not Available

```bash
# Check if pprof is enabled
curl http://localhost:3000/debug/pprof/

# If 404, restart the service - pprof is enabled by default
```

### Empty Profiles

```bash
# CPU profile empty? Generate load during collection
# Run requests while profiling:
make profile-cpu DURATION=30 &
curl http://localhost:3000/api/symbols  # Generate some load
```

### High Memory Usage

```bash
# Check heap profile
make profile-heap
make profile-view TYPE=heap

# Look for:
# - Large allocations (inuse_space)
# - Many small allocations (inuse_objects)
# - Growing allocations over time
```

### Goroutine Leak

```bash
# Check goroutine count over time
watch -n 5 'curl -s http://localhost:3000/debug/pprof/goroutine?debug=1 | head -1'

# If count keeps growing, collect goroutine profile
make profile-goroutine
make profile-view TYPE=goroutine
```

---

## Related Documentation

- [Architecture Overview](./architecture.md)
- [Configuration Reference](./configuration.md)
- [Trading Profiles](./trading-profiles.md)
