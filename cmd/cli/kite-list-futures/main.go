// Command kite-list-futures fetches Zerodha Kite instruments master and prints
// all tradable FUT underlying names (NFO+MCX) in YAML-list format.
//
// Usage:
//
//	ZERODHA_API_KEY=... ZERODHA_ACCESS_TOKEN=... go run ./cmd/cli/kite-list-futures
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/asifr/quant-trading/internal/exchange"
	"github.com/asifr/quant-trading/internal/logger"
)

func main() {
	mode := flag.String("mode", "underlyings", "output mode: underlyings | contracts")
	flag.Parse()

	apiKey := os.Getenv("ZERODHA_API_KEY")
	accessToken := os.Getenv("ZERODHA_ACCESS_TOKEN")
	baseURL := os.Getenv("ZERODHA_BASE_URL")
	if baseURL == "" {
		baseURL = "https://api.kite.trade"
	}

	if apiKey == "" || accessToken == "" {
		fmt.Fprintln(os.Stderr, "Missing env vars: ZERODHA_API_KEY and/or ZERODHA_ACCESS_TOKEN")
		os.Exit(2)
	}

	log := logger.New(logger.Config{Level: "info", Console: true})
	k := exchange.NewKiteAPIWithConfig(apiKey, accessToken, baseURL, log, true, exchange.DefaultHTTPClientConfig(), nil)

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	switch *mode {
	case "underlyings":
		names, err := k.ListFuturesUnderlyings(ctx)
		if err != nil {
			fmt.Fprintln(os.Stderr, "Error:", err)
			os.Exit(1)
		}
		for _, n := range names {
			fmt.Println("        - " + n)
		}
	case "contracts":
		contracts, err := k.ListFuturesContracts(ctx)
		if err != nil {
			fmt.Fprintln(os.Stderr, "Error:", err)
			os.Exit(1)
		}
		for _, c := range contracts {
			// YAML-friendly output with some context.
			fmt.Printf("        - %s  # %s %s %s\n", c.Tradingsymbol, c.Exchange, c.Name, c.Expiry)
		}
	default:
		fmt.Fprintln(os.Stderr, "Invalid --mode. Use underlyings or contracts.")
		os.Exit(2)
	}
}
