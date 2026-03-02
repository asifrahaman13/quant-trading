package main

import (
	"embed"
	"flag"
	"fmt"
	"log"
	"net/http"
)

//go:embed static/*
var staticFiles embed.FS

func main() {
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

	// Config API routes
	http.HandleFunc("/api/config/symbols", srv.HandleSymbols)

	// Trades API routes
	http.HandleFunc("/api/trades", HandleTrades)

	addr := fmt.Sprintf(":%d", *port)
	log.Printf("📚 Documentation server running at http://localhost%s", addr)
	log.Fatal(http.ListenAndServe(addr, nil))
}
