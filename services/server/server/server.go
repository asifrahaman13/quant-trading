package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/gorilla/mux"
	"github.com/redis/go-redis/v9"
	"github.com/rs/cors"
	"github.com/rs/zerolog"
	"go.mongodb.org/mongo-driver/mongo"

	"github.com/asifr/go-scalping/internal/interfaces"
	"github.com/asifr/go-scalping/services/server/handlers"
	"github.com/asifr/go-scalping/services/server/repository"
)

type ChartServer struct {
	logger           zerolog.Logger
	redisClient      *redis.Client
	mongoDB          *mongo.Database
	analyticsRepo    *repository.AnalyticsRepository
	analyticsHandler *handlers.AnalyticsHandler
	dataHandler      *handlers.DataHandler
	servicesHandler  *handlers.ServicesHandler
	docsHandler      *handlers.DocsHandler
	router           http.Handler
}

type Config struct {
	Port           string
	RedisClient    *redis.Client
	MongoDB        *mongo.Database
	CoinDCXAPI     interfaces.ExchangeAPI
	Logger         zerolog.Logger
	RedisKeyPrefix string // Redis key prefix (e.g., "scalping:coindcx")
	RootPath       string // Path to project root for serving docs
}

func New(config Config) *ChartServer {
	// Initialize repositories
	analyticsRepo := repository.NewAnalyticsRepository(config.MongoDB)

	// Initialize handlers
	analyticsHandler := handlers.NewAnalyticsHandler(analyticsRepo, config.Logger)
	dataHandler := handlers.NewDataHandler(config.RedisClient, config.MongoDB, config.CoinDCXAPI, config.Logger, config.RedisKeyPrefix)
	servicesHandler := handlers.NewServicesHandler(config.Logger)
	docsHandler := handlers.NewDocsHandler(config.RootPath, config.Logger)

	server := &ChartServer{
		logger:           config.Logger.With().Str("service", "chart_server").Logger(),
		redisClient:      config.RedisClient,
		mongoDB:          config.MongoDB,
		analyticsRepo:    analyticsRepo,
		analyticsHandler: analyticsHandler,
		dataHandler:      dataHandler,
		servicesHandler:  servicesHandler,
		docsHandler:      docsHandler,
	}

	server.setupRoutes()
	return server
}

func (s *ChartServer) setupRoutes() {
	router := mux.NewRouter()

	// API routes
	api := router.PathPrefix("/api").Subrouter()

	// Analytics endpoints
	api.HandleFunc("/analytics/summary", s.analyticsHandler.GetSummaryData).Methods("GET")
	api.HandleFunc("/analytics/stats", s.analyticsHandler.GetStats).Methods("GET")
	api.HandleFunc("/analytics/entry-type-stats", s.analyticsHandler.GetEntryTypeStats).Methods("GET")
	api.HandleFunc("/analytics/entry-types", s.analyticsHandler.GetEntryTypes).Methods("GET")
	api.HandleFunc("/analytics/trade-sequence", s.analyticsHandler.GetTradeSequenceData).Methods("GET")
	api.HandleFunc("/analytics/performance", s.analyticsHandler.GetPerformance).Methods("GET")
	api.HandleFunc("/analytics/streaks", s.analyticsHandler.GetStreaks).Methods("GET")
	api.HandleFunc("/analytics/sessions", s.analyticsHandler.GetSessions).Methods("GET")

	// Data endpoints
	api.HandleFunc("/directions", s.dataHandler.GetDirections).Methods("GET")
	api.HandleFunc("/liquidation", s.dataHandler.GetLiquidation).Methods("GET")
	api.HandleFunc("/zones/{symbol}", s.dataHandler.UpdateZones).Methods("PUT") // New endpoint for zone editing
	api.HandleFunc("/candles/{symbol}", s.dataHandler.GetCandles).Methods("GET")
	api.HandleFunc("/trades", s.dataHandler.GetTrades).Methods("GET")
	api.HandleFunc("/trades/sync", s.dataHandler.SyncTrades).Methods("POST")
	api.HandleFunc("/signals", s.dataHandler.GetSignals).Methods("GET")
	api.HandleFunc("/signals/{id}", s.dataHandler.DeleteSignal).Methods("DELETE")
	api.HandleFunc("/balance", s.dataHandler.GetBalance).Methods("GET")

	// Services endpoints
	api.HandleFunc("/services/execution/control", s.servicesHandler.ExecutionControl).Methods("GET", "POST")
	api.HandleFunc("/services/direction/run", s.servicesHandler.RunDirectionAnalysis).Methods("POST")
	api.HandleFunc("/services/liquidation/run", s.servicesHandler.RunLiquidationAnalysis).Methods("POST")

	// Documentation endpoints
	api.HandleFunc("/docs", s.docsHandler.DocsIndex).Methods("GET")
	api.HandleFunc("/docs.json", s.docsHandler.ListDocs).Methods("GET")
	api.HandleFunc("/docs/{name}", s.docsHandler.GetDoc).Methods("GET")

	// Health check
	api.HandleFunc("/health", s.healthCheck).Methods("GET")

	// Apply CORS middleware
	c := cors.New(cors.Options{
		AllowedOrigins:   []string{"http://localhost:3000", "http://127.0.0.1:3000"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"*"},
		ExposedHeaders:   []string{"*"},
		AllowCredentials: true,
		MaxAge:           300,
	})

	s.router = c.Handler(router)
}

func (s *ChartServer) healthCheck(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	// Check Redis connection
	redisStatus := "healthy"
	if err := s.redisClient.Ping(ctx).Err(); err != nil {
		redisStatus = fmt.Sprintf("error: %v", err)
		s.logger.Warn().Err(err).Msg("Redis health check failed")
	}

	// Check MongoDB connection
	mongoStatus := "healthy"
	if err := s.mongoDB.Client().Ping(ctx, nil); err != nil {
		mongoStatus = fmt.Sprintf("error: %v", err)
		s.logger.Warn().Err(err).Msg("MongoDB health check failed")
	}

	status := map[string]interface{}{
		"status":    "healthy",
		"timestamp": time.Now().UTC(),
		"services": map[string]string{
			"redis":   redisStatus,
			"mongodb": mongoStatus,
		},
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	if err := json.NewEncoder(w).Encode(status); err != nil {
		s.logger.Error().Err(err).Msg("Failed to encode health check response")
	}
}

func (s *ChartServer) Start(port string) error {
	s.logger.Info().
		Str("port", port).
		Msg("Starting Chart Server")

	server := &http.Server{
		Addr:         port,
		Handler:      s.router,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	return server.ListenAndServe()
}

func (s *ChartServer) Shutdown(ctx context.Context) error {
	s.logger.Info().Msg("Shutting down Chart Server")

	// Close connections
	if s.redisClient != nil {
		if err := s.redisClient.Close(); err != nil {
			s.logger.Warn().Err(err).Msg("Error closing Redis connection")
		}
	}

	if s.mongoDB != nil {
		if err := s.mongoDB.Client().Disconnect(ctx); err != nil {
			s.logger.Warn().Err(err).Msg("Error disconnecting from MongoDB")
		}
	}

	return nil
}
