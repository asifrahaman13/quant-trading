// Package profiling provides pprof HTTP server for performance profiling.
package profiling

import (
	"fmt"
	"net/http"
	_ "net/http/pprof" // Register pprof handlers

	"github.com/asifr/quant-trading/internal/logger"
)

// StartServer starts a pprof HTTP server on the specified port.
// Access profiles at:
//   - http://localhost:<port>/debug/pprof/           - Index
//   - http://localhost:<port>/debug/pprof/profile    - CPU profile (30s default)
//   - http://localhost:<port>/debug/pprof/heap       - Heap profile
//   - http://localhost:<port>/debug/pprof/goroutine  - Goroutine profile
//   - http://localhost:<port>/debug/pprof/allocs     - Allocation profile
//   - http://localhost:<port>/debug/pprof/block      - Block profile
//   - http://localhost:<port>/debug/pprof/mutex      - Mutex profile
//   - http://localhost:<port>/debug/pprof/trace      - Execution trace
func StartServer(port int, log *logger.Logger) {
	go func() {
		addr := fmt.Sprintf("localhost:%d", port)
		log.Info().Int("port", port).Msg("Starting pprof server")
		if err := http.ListenAndServe(addr, nil); err != nil {
			log.Error().Err(err).Msg("pprof server failed")
		}
	}()
}
