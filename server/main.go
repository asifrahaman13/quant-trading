package main

import (
	"embed"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"

	"github.com/joho/godotenv"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/exchange"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/repository"
	"github.com/asifr/quant-trading/server/handlers"
)

//go:embed static/*
var staticFiles embed.FS

// Server is the HTTP server for documentation and trading dashboard.
type Server struct {
	docs        *handlers.DocsLoader
	staticFiles embed.FS
	api         *handlers.API
}

func main() {
	loadEnv()

	port := flag.Int("port", 3000, "Port to serve on")
	docsDir := flag.String("docs", "docs", "Documentation directory")
	rootDir := flag.String("root", ".", "Root directory for README, etc.")
	flag.Parse()

	cfg, err := config.Load("configs/shared.yaml")
	if err != nil {
		log.Printf("Warning: failed to load config: %v", err)
		cfg = &config.Config{
			Market: config.MarketConfig{Symbols: []string{"BTCUSDT", "ETHUSDT"}},
			Redis:  config.RedisConfig{Host: "localhost", Port: 6379, KeyPrefix: "smc_go"},
		}
	}

	logr := logger.New(logger.Config{Level: "info", Console: true})

	redisPassword := ""
	if cfg.Redis.Password != nil {
		redisPassword = *cfg.Redis.Password
	}
	redis, err := repository.NewRedisRepository(repository.RedisConfig{
		Host:      cfg.Redis.Host,
		Port:      cfg.Redis.Port,
		DB:        cfg.Redis.DB,
		Password:  redisPassword,
		KeyPrefix: cfg.Redis.KeyPrefix,
		TLS:       cfg.Redis.TLS,
	}, logr)
	if err != nil {
		log.Printf("Warning: Redis connection failed: %v", err)
	}

	coindcx := exchange.NewCoinDCXAPI(
		os.Getenv("COINDCX_API_KEY"),
		os.Getenv("COINDCX_API_SECRET"),
		"https://api.coindcx.com",
		logr,
		true,
	)

	docsLoader := handlers.NewDocsLoader(*docsDir, *rootDir)
	if err := docsLoader.Load(); err != nil {
		log.Printf("Warning: failed to load docs: %v", err)
	}
	log.Printf("📄 Loaded %d documentation pages", len(docsLoader.Pages))

	srv := &Server{
		docs:        docsLoader,
		staticFiles: staticFiles,
		api:         handlers.NewAPI(coindcx, redis, cfg.Market.Symbols),
	}

	registerRoutes(srv)

	addr := fmt.Sprintf(":%d", *port)
	log.Printf("📚 Documentation server running at http://localhost%s", addr)
	log.Fatal(http.ListenAndServe(addr, nil))
}

func loadEnv() {
	if err := godotenv.Load(); err != nil {
		if err := godotenv.Load("../.env"); err != nil {
			log.Printf("Warning: .env file not found, using environment variables")
		}
	}

	if os.Getenv("COINDCX_API_KEY") != "" {
		log.Printf("✓ CoinDCX API credentials loaded")
	} else {
		log.Printf("⚠ CoinDCX API credentials not found")
	}
}

func registerRoutes(srv *Server) {
	http.HandleFunc("/", srv.handleIndex)
	http.HandleFunc("/account", srv.servePage("account.html"))
	http.HandleFunc("/chart", srv.servePage("chart.html"))
	http.HandleFunc("/liquidation", srv.servePage("liquidation.html"))
	http.HandleFunc("/trades", srv.servePage("trades.html"))

	http.HandleFunc("/doc/", srv.handleDoc)
	http.HandleFunc("/static/", srv.handleStatic)
	http.HandleFunc("/api/search", srv.handleSearch)

	http.HandleFunc("/api/chart/candles", srv.api.Candles)
	http.HandleFunc("/api/chart/liquidation", srv.api.Liquidation)
	http.HandleFunc("/api/chart/positions", srv.api.Positions)
	http.HandleFunc("/api/chart/watchlist", srv.api.Watchlist)
	http.HandleFunc("/api/liquidation/all", srv.api.AllLiquidation)
	http.HandleFunc("/api/account/balance", srv.api.AccountBalance)
	http.HandleFunc("/api/ticker", srv.api.Ticker)
	http.HandleFunc("/api/config/symbols", srv.api.Symbols)
	http.HandleFunc("/api/market/precision", srv.api.MarketPrecision)
	http.HandleFunc("/api/trades", srv.api.ActiveTrades)
	http.HandleFunc("/api/trades/history", srv.api.TradeHistory)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}

	// Try readme first
	if _, ok := s.docs.Pages["readme"]; ok {
		http.Redirect(w, r, "/doc/readme", http.StatusFound)
		return
	}

	// Try overview
	if _, ok := s.docs.Pages["overview"]; ok {
		http.Redirect(w, r, "/doc/overview", http.StatusFound)
		return
	}

	// Fall back to first available doc
	if len(s.docs.Navigation) > 0 && len(s.docs.Navigation[0].Items) > 0 {
		http.Redirect(w, r, "/doc/"+s.docs.Navigation[0].Items[0].Slug, http.StatusFound)
		return
	}

	http.Error(w, "No documentation found", http.StatusNotFound)
}

func (s *Server) handleDoc(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimPrefix(r.URL.Path, "/doc/")
	slug = strings.TrimSuffix(slug, "/")

	page, ok := s.docs.Pages[slug]
	if !ok {
		http.NotFound(w, r)
		return
	}

	data := handlers.PageData{
		Title:      page.Title,
		Content:    page.Content,
		Navigation: s.docs.Navigation,
		CurrentDoc: slug,
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := handlers.DocsTemplate.Execute(w, data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/")
	content, err := s.staticFiles.ReadFile(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	contentType := "application/octet-stream"
	switch {
	case strings.HasSuffix(path, ".css"):
		contentType = "text/css"
	case strings.HasSuffix(path, ".js"):
		contentType = "application/javascript"
	case strings.HasSuffix(path, ".html"):
		contentType = "text/html; charset=utf-8"
	}

	w.Header().Set("Content-Type", contentType)
	w.Write(content)
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	query := strings.ToLower(r.URL.Query().Get("q"))
	if query == "" {
		handlers.Empty(w)
		return
	}

	results := s.docs.Search(query)

	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, "[")
	for i, res := range results {
		if i > 0 {
			fmt.Fprintf(w, ",")
		}
		fmt.Fprintf(w, `{"title":"%s","slug":"%s"}`, res["title"], res["slug"])
	}
	fmt.Fprintf(w, "]")
}

func (s *Server) servePage(filename string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		content, err := s.staticFiles.ReadFile("static/" + filename)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		handlers.HTML(w, content)
	}
}
