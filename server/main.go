package main

import (
	"embed"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"

	"github.com/joho/godotenv"
)

//go:embed static/*
var staticFiles embed.FS

func main() {
	// Load .env file
	if err := godotenv.Load(); err != nil {
		// Try parent directory
		if err := godotenv.Load("../.env"); err != nil {
			log.Printf("Warning: .env file not found, using environment variables")
		}
	}

	// Debug: print if API keys are loaded
	if os.Getenv("COINDCX_API_KEY") != "" {
		log.Printf("✓ CoinDCX API credentials loaded")
	} else {
		log.Printf("⚠ CoinDCX API credentials not found")
	}

	port := flag.Int("port", 3000, "Port to serve on")
	docsDir := flag.String("docs", "docs", "Documentation directory")
	rootDir := flag.String("root", ".", "Root directory for README, etc.")
	flag.Parse()

	// Load documentation
	loader := NewDocsLoader(*docsDir, *rootDir)
	if err := loader.Load(); err != nil {
		log.Fatalf("Failed to load docs: %v", err)
	}

	// Create server
	srv := NewServer(loader, staticFiles)

	// Main navigation pages
	http.HandleFunc("/account", srv.HandleAccount)
	http.HandleFunc("/chart", srv.HandleChart)
	http.HandleFunc("/liquidation", srv.HandleLiquidation)
	http.HandleFunc("/trades", srv.HandleTrades)

	// Documentation routes
	http.HandleFunc("/", srv.HandleIndex)
	http.HandleFunc("/doc/", srv.HandleDoc)
	http.HandleFunc("/static/", srv.HandleStatic)
	http.HandleFunc("/api/search", srv.HandleSearch)

	// Chart API routes
	http.HandleFunc("/api/chart/candles", srv.HandleChartCandles)
	http.HandleFunc("/api/chart/liquidation", srv.HandleChartLiquidation)
	http.HandleFunc("/api/chart/positions", srv.HandleChartPositions)
	http.HandleFunc("/api/chart/watchlist", srv.HandleChartWatchlist)

	// Liquidation API routes
	http.HandleFunc("/api/liquidation/all", srv.HandleAllLiquidation)

	// Account API routes
	http.HandleFunc("/api/account/balance", srv.HandleAccountBalance)
	http.HandleFunc("/api/ticker", HandleTicker)

	// Config API routes
	http.HandleFunc("/api/config/symbols", srv.HandleSymbols)

	// Trades API routes
	http.HandleFunc("/api/trades", HandleTrades)
	http.HandleFunc("/api/trades/history", HandleTradeHistory)

	addr := fmt.Sprintf(":%d", *port)
	log.Printf("📚 Documentation server running at http://localhost%s", addr)
	log.Fatal(http.ListenAndServe(addr, nil))
}
