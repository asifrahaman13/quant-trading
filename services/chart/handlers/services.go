package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/rs/zerolog"
)

type ServicesHandler struct {
	logger zerolog.Logger
}

func NewServicesHandler(logger zerolog.Logger) *ServicesHandler {
	return &ServicesHandler{
		logger: logger.With().Str("handler", "services").Logger(),
	}
}

// ExecutionControl handles GET and POST requests to /api/services/execution/control
func (h *ServicesHandler) ExecutionControl(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.getExecutionStatus(w, r)
	case http.MethodPost:
		h.controlExecution(w, r)
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func (h *ServicesHandler) getExecutionStatus(w http.ResponseWriter, r *http.Request) {
	// TODO: Implement actual service status checking
	// For now, return a mock response
	status := map[string]interface{}{
		"service_c": map[string]interface{}{
			"status":      "running",
			"last_update": "2026-02-12T02:40:00Z",
			"trades":      0,
		},
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(status); err != nil {
		h.logger.Error().Err(err).Msg("Failed to encode execution status")
		http.Error(w, "Internal server error", http.StatusInternalServerError)
	}
}

func (h *ServicesHandler) controlExecution(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Action string `json:"action"`
	}

	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	// TODO: Implement actual service control
	// For now, return a mock response
	response := map[string]interface{}{
		"success": true,
		"message": fmt.Sprintf("Execution service %s command acknowledged", request.Action),
		"status":  "running",
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(response); err != nil {
		h.logger.Error().Err(err).Msg("Failed to encode execution control response")
		http.Error(w, "Internal server error", http.StatusInternalServerError)
	}
}

// RunDirectionAnalysis handles POST requests to /api/services/direction/run  
func (h *ServicesHandler) RunDirectionAnalysis(w http.ResponseWriter, r *http.Request) {
	// TODO: Implement actual direction analysis triggering
	// For now, return a mock response
	response := map[string]interface{}{
		"success": true,
		"message": "Direction analysis started",
		"status":  "running",
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(response); err != nil {
		h.logger.Error().Err(err).Msg("Failed to encode direction analysis response")
		http.Error(w, "Internal server error", http.StatusInternalServerError)
	}
}

// RunLiquidationAnalysis handles POST requests to /api/services/liquidation/run
func (h *ServicesHandler) RunLiquidationAnalysis(w http.ResponseWriter, r *http.Request) {
	// TODO: Implement actual liquidation analysis triggering
	// For now, return a mock response
	response := map[string]interface{}{
		"success": true,
		"message": "Liquidation analysis started", 
		"status":  "running",
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(response); err != nil {
		h.logger.Error().Err(err).Msg("Failed to encode liquidation analysis response")
		http.Error(w, "Internal server error", http.StatusInternalServerError)
	}
}