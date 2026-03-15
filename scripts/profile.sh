#!/bin/bash
# Profile the web server
# Usage: ./scripts/profile.sh [duration_seconds]

DURATION=${1:-30}
OUTPUT_DIR="profiles"
TIMESTAMP=$(date +%Y%m%d_%H%M%S)

mkdir -p $OUTPUT_DIR

echo "=== Go Scalping Profiler ==="
echo ""

# Check if server is running with pprof
if ! curl -s "http://localhost:3000/debug/pprof/" > /dev/null 2>&1; then
    echo "❌ pprof not available on web server (port 3000)"
    echo "   Restart the server to enable profiling"
    echo ""
    echo "   After restart, pprof will be available at:"
    echo "   - http://localhost:3000/debug/pprof/"
    exit 1
fi

echo "✓ pprof server detected"
echo ""

# Collect CPU profile
echo "📊 Collecting CPU profile for ${DURATION}s..."
echo "   (Make some requests to the server during this time)"
curl -s "http://localhost:3000/debug/pprof/profile?seconds=${DURATION}" > "${OUTPUT_DIR}/cpu_${TIMESTAMP}.prof"
echo "   Saved: ${OUTPUT_DIR}/cpu_${TIMESTAMP}.prof"

# Collect heap profile
echo "📊 Collecting heap profile..."
curl -s "http://localhost:3000/debug/pprof/heap" > "${OUTPUT_DIR}/heap_${TIMESTAMP}.prof"
echo "   Saved: ${OUTPUT_DIR}/heap_${TIMESTAMP}.prof"

# Collect goroutine profile
echo "📊 Collecting goroutine profile..."
curl -s "http://localhost:3000/debug/pprof/goroutine" > "${OUTPUT_DIR}/goroutine_${TIMESTAMP}.prof"
echo "   Saved: ${OUTPUT_DIR}/goroutine_${TIMESTAMP}.prof"

# Collect allocs profile
echo "📊 Collecting allocations profile..."
curl -s "http://localhost:3000/debug/pprof/allocs" > "${OUTPUT_DIR}/allocs_${TIMESTAMP}.prof"
echo "   Saved: ${OUTPUT_DIR}/allocs_${TIMESTAMP}.prof"

echo ""
echo "=== Analysis Commands ==="
echo ""
echo "View CPU profile (interactive):"
echo "  go tool pprof -http=:8080 ${OUTPUT_DIR}/cpu_${TIMESTAMP}.prof"
echo ""
echo "View heap profile:"
echo "  go tool pprof -http=:8080 ${OUTPUT_DIR}/heap_${TIMESTAMP}.prof"
echo ""
echo "Top CPU consumers:"
echo "  go tool pprof -top ${OUTPUT_DIR}/cpu_${TIMESTAMP}.prof"
echo ""
echo "Top memory allocators:"
echo "  go tool pprof -top ${OUTPUT_DIR}/heap_${TIMESTAMP}.prof"
