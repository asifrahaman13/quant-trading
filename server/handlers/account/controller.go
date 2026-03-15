package account

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/server/handlers"
)

// Controller handles account-related API endpoints.
type Controller struct {
	api interfaces.ExchangeAPI
}

// NewController creates a new account controller.
func NewController(api interfaces.ExchangeAPI) *Controller {
	return &Controller{
		api: api,
	}
}

// Balance fetches account balance.
func (c *Controller) Balance(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	balance, err := c.api.GetCrossMarginDetails(ctx)
	if err != nil {
		handlers.Error(w, http.StatusInternalServerError, err.Error())
		return
	}

	handlers.OK(w, balance)
}

// Positions fetches open positions for chart display.
func (c *Controller) Positions(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	positions, err := c.api.GetOpenPositions(ctx)
	if err != nil {
		log.Printf("Failed to fetch positions: %v", err)
		handlers.Empty(w)
		return
	}

	handlers.OK(w, positions)
}
