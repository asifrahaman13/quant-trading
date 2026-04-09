package models

// ProfilingPorts defines the default pprof ports for each service.
// These are offset from 6060 to avoid conflicts.
var ProfilingPorts = map[string]int{
	"web_server":            6060,
	"service_execution":     6061,
	"service_watchlist":     6062,
	"service_liquidation":   6063,
	"service_direction":     6064,
	"service_order_manager": 6065,
}

// GetProfilingPort returns the pprof port for a given service name.
// Returns 0 if the service is not found.
func GetProfilingPort(serviceName string) int {
	if port, ok := ProfilingPorts[serviceName]; ok {
		return port
	}
	return 0
}
