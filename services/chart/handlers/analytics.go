package handlers

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/rs/zerolog"

	"github.com/asifr/go-scalping/services/chart/models"
	"github.com/asifr/go-scalping/services/chart/repository"
)

type AnalyticsHandler struct {
	repo   *repository.AnalyticsRepository
	logger zerolog.Logger
}

func NewAnalyticsHandler(repo *repository.AnalyticsRepository, logger zerolog.Logger) *AnalyticsHandler {
	return &AnalyticsHandler{
		repo:   repo,
		logger: logger.With().Str("handler", "analytics").Logger(),
	}
}

func (h *AnalyticsHandler) GetSummaryData(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	
	stats, err := h.repo.GetTradeStats(ctx)
	if err != nil {
		h.logger.Error().Err(err).Msg("Failed to get trade stats")
		http.Error(w, "Failed to fetch trade statistics", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(stats); err != nil {
		h.logger.Error().Err(err).Msg("Failed to encode response")
	}
}

func (h *AnalyticsHandler) GetEntryTypeStats(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	
	stats, err := h.repo.GetEntryTypeStats(ctx)
	if err != nil {
		h.logger.Error().Err(err).Msg("Failed to get entry type stats")
		http.Error(w, "Failed to fetch entry type statistics", http.StatusInternalServerError)
		return
	}

	// Transform to the expected format with frontend field names
	entryStats := make([]models.EntryTypeStats, 0, len(stats))
	for _, stat := range stats {
		entryStats = append(entryStats, models.EntryTypeStats{
			PatternType:     stat.ID,
			TotalTrades:     stat.TotalTrades,
			ClosedTrades:    stat.ClosedTrades,
			WinningTrades:   stat.Wins,
			LosingTrades:    stat.Losses,
			OpenTrades:      stat.OpenTrades,
			WinRate:         stat.WinRate,
			AverageRR:       2.0, // Mock average risk-reward ratio
			TotalPnL:        stat.TotalPnL,
		})
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(entryStats); err != nil {
		h.logger.Error().Err(err).Msg("Failed to encode response")
	}
}

// GetStats is an alias for GetSummaryData for backward compatibility
func (h *AnalyticsHandler) GetStats(w http.ResponseWriter, r *http.Request) {
	h.GetSummaryData(w, r)
}

// GetEntryTypes is an alias for GetEntryTypeStats for backward compatibility  
func (h *AnalyticsHandler) GetEntryTypes(w http.ResponseWriter, r *http.Request) {
	h.GetEntryTypeStats(w, r)
}

// GetPerformance placeholder - TODO: implement specific performance metrics
func (h *AnalyticsHandler) GetPerformance(w http.ResponseWriter, r *http.Request) {
	// For now, return trade sequence data as performance data
	h.GetTradeSequenceData(w, r)
}

// GetStreaks returns daily win/loss data for streak analysis
func (h *AnalyticsHandler) GetStreaks(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	
	dayData, err := h.repo.GetDayData(ctx)
	if err != nil {
		h.logger.Error().Err(err).Msg("Failed to get day data")
		http.Error(w, "Failed to fetch streak data", http.StatusInternalServerError)
		return
	}

	// Ensure we return empty array instead of null
	if dayData == nil {
		dayData = []models.DayData{}
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(dayData); err != nil {
		h.logger.Error().Err(err).Msg("Failed to encode response")
	}
}

// GetSessions returns hourly win/loss data for session analysis
func (h *AnalyticsHandler) GetSessions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	
	sessionData, err := h.repo.GetSessionHourData(ctx)
	if err != nil {
		h.logger.Error().Err(err).Msg("Failed to get session hour data")
		http.Error(w, "Failed to fetch session data", http.StatusInternalServerError)
		return
	}

	// Ensure we return empty array instead of null
	if sessionData == nil {
		sessionData = []models.SessionHourData{}
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(sessionData); err != nil {
		h.logger.Error().Err(err).Msg("Failed to encode response")
	}
}

func (h *AnalyticsHandler) GetTradeSequenceData(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	
	// Default limit of 50, but allow override via query parameter
	limit := 50
	if limitStr := r.URL.Query().Get("limit"); limitStr != "" {
		if parsed, err := strconv.Atoi(limitStr); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	
	sequenceData, err := h.repo.GetTradeSequenceData(ctx, limit)
	if err != nil {
		h.logger.Error().Err(err).Msg("Failed to get trade sequence data")
		http.Error(w, "Failed to fetch trade sequence data", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(sequenceData); err != nil {
		h.logger.Error().Err(err).Msg("Failed to encode response")
	}
}