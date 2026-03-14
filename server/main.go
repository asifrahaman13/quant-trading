package main

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/joho/godotenv"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/exchange"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
	"github.com/asifr/quant-trading/internal/telemetry"
	"github.com/asifr/quant-trading/server/handlers"
)

//go:embed static/*
var staticFiles embed.FS

// Server is the HTTP server for documentation and trading dashboard.
type Server struct {
	docs        *handlers.DocsLoader
	staticFiles embed.FS
	api         *handlers.API
	tracer      trace.Tracer
	log         *logger.Logger
}

var srvLog *logger.Logger

func main() {
	loadEnv()

	port := flag.Int("port", 3000, "Port to serve on")
	docsDir := flag.String("docs", "docs", "Documentation directory")
	rootDir := flag.String("root", ".", "Root directory for README, etc.")
	flag.Parse()

	cfg, err := config.Load("configs/shared.yaml")
	if err != nil {
		fmt.Printf("Warning: failed to load config: %v\n", err)
		cfg = &config.Config{
			Market: config.MarketConfig{Symbols: []string{"BTCUSDT", "ETHUSDT"}},
			Redis:  config.RedisConfig{Host: "localhost", Port: 6379, KeyPrefix: "smc_go"},
		}
	}

	// Initialize OpenTelemetry tracing
	tp, err := telemetry.Init(telemetry.Config{
		ServiceName: models.ServiceWebServer,
		Endpoint:    cfg.Logging.LokiEndpoint,
		AuthHeader:  cfg.Logging.LokiAuthHeader,
		Enabled:     cfg.Logging.LokiEnabled,
	})
	if err != nil {
		fmt.Printf("Warning: failed to initialize telemetry: %v\n", err)
	}

	// Setup structured logger with file and Loki support
	srvLog = logger.New(logger.Config{
		Name:           models.ServiceWebServer,
		Level:          cfg.Logging.Level,
		LogFile:        models.LogFileWebServer,
		Console:        true,
		MaxBytes:       cfg.Logging.MaxBytes,
		BackupCount:    cfg.Logging.BackupCount,
		LokiEnabled:    cfg.Logging.LokiEnabled,
		LokiEndpoint:   cfg.Logging.LokiEndpoint,
		LokiAuthHeader: cfg.Logging.LokiAuthHeader,
		LokiBatchSize:  cfg.Logging.LokiBatchSize,
	})
	defer srvLog.Close()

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
	}, srvLog)
	if err != nil {
		srvLog.Warn().Err(err).Msg("Redis connection failed")
	}

	coindcx := exchange.NewCoinDCXAPI(
		os.Getenv("COINDCX_API_KEY"),
		os.Getenv("COINDCX_API_SECRET"),
		"https://api.coindcx.com",
		srvLog,
		true,
	)

	if os.Getenv("COINDCX_API_KEY") != "" {
		srvLog.Info().Msg("✓ CoinDCX API credentials loaded")
	} else {
		srvLog.Warn().Msg("⚠ CoinDCX API credentials not found")
	}

	docsLoader := handlers.NewDocsLoader(*docsDir, *rootDir)
	if err := docsLoader.Load(); err != nil {
		srvLog.Warn().Err(err).Msg("Failed to load docs")
	}
	srvLog.Info().Int("pages", len(docsLoader.Pages)).Msg("📄 Documentation loaded")

	srv := &Server{
		docs:        docsLoader,
		staticFiles: staticFiles,
		api:         handlers.NewAPI(coindcx, redis, cfg.Market.Symbols),
		tracer:      otel.Tracer(models.ServiceWebServer),
		log:         srvLog,
	}

	registerRoutes(srv)

	addr := fmt.Sprintf(":%d", *port)
	srvLog.Info().Str("addr", addr).Msg("📚 Web server starting")

	// Create server with graceful shutdown
	server := &http.Server{
		Addr:    addr,
		Handler: tracingMiddleware(loggingMiddleware(http.DefaultServeMux)),
	}

	// Handle shutdown signals
	go func() {
		sigChan := make(chan os.Signal, 1)
		signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
		sig := <-sigChan

		srvLog.Info().Str("signal", sig.String()).Msg("Received shutdown signal")

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		if tp != nil {
			tp.Shutdown(ctx)
		}
		server.Shutdown(ctx)
	}()

	if err := server.ListenAndServe(); err != http.ErrServerClosed {
		srvLog.Fatal().Err(err).Msg("Server failed")
	}
}

// tracingMiddleware adds OpenTelemetry tracing to HTTP requests
func tracingMiddleware(next http.Handler) http.Handler {
	tracer := otel.Tracer(models.ServiceWebServer)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Skip tracing for static assets
		if strings.HasPrefix(r.URL.Path, "/static/") {
			next.ServeHTTP(w, r)
			return
		}

		ctx, span := tracer.Start(r.Context(), r.Method+" "+r.URL.Path,
			trace.WithAttributes(
				attribute.String("http.method", r.Method),
				attribute.String("http.url", r.URL.String()),
				attribute.String("http.path", r.URL.Path),
				attribute.String("http.user_agent", r.UserAgent()),
			),
		)
		defer span.End()

		wrapped := handlers.NewResponseWriter(w)
		next.ServeHTTP(wrapped, r.WithContext(ctx))

		span.SetAttributes(attribute.Int("http.status_code", wrapped.StatusCode))
	})
}

// loggingMiddleware logs all HTTP requests
func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		wrapped := handlers.NewResponseWriter(w)
		next.ServeHTTP(wrapped, r)

		// Skip logging for static assets
		if strings.HasPrefix(r.URL.Path, "/static/") {
			return
		}

		duration := time.Since(start)
		srvLog.Info().
			Str("method", r.Method).
			Str("path", r.URL.Path).
			Int("status", wrapped.StatusCode).
			Dur("duration", duration).
			Msg("HTTP request")
	})
}

func loadEnv() {
	if err := godotenv.Load(); err != nil {
		if err := godotenv.Load("../.env"); err != nil {
			fmt.Println("Warning: .env file not found, using environment variables")
		}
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
	http.HandleFunc("/api/chart/swingpoints", srv.api.SwingPoints)
	http.HandleFunc("/api/liquidation/all", srv.api.AllLiquidation)
	http.HandleFunc("/api/account/balance", srv.api.AccountBalance)
	http.HandleFunc("/api/ticker", srv.api.Ticker)
	http.HandleFunc("/api/config/symbols", srv.api.Symbols)
	http.HandleFunc("/api/config/chart", srv.api.ChartConfig)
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
	case strings.HasSuffix(path, ".svg"):
		contentType = "image/svg+xml"
	case strings.HasSuffix(path, ".png"):
		contentType = "image/png"
	case strings.HasSuffix(path, ".ico"):
		contentType = "image/x-icon"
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
