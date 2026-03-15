package routes

import (
	"net/http"

	"github.com/asifr/quant-trading/internal/exchange"
	"github.com/asifr/quant-trading/internal/repository"
	"github.com/asifr/quant-trading/server/handlers/account"
	"github.com/asifr/quant-trading/server/handlers/market"
	"github.com/asifr/quant-trading/server/handlers/trades"
)

// Controllers holds all API controllers.
type Controllers struct {
	Market  *market.Controller
	Trades  *trades.Controller
	Account *account.Controller
}

// NewControllers creates all controllers with their dependencies.
func NewControllers(coindcx *exchange.CoinDCXAPI, redis *repository.RedisRepository, symbols []string) *Controllers {
	return &Controllers{
		Market:  market.NewController(coindcx, redis, symbols),
		Trades:  trades.NewController(coindcx, redis),
		Account: account.NewController(coindcx),
	}
}

// RegisterAPIRoutes registers all API routes with the given controllers.
func RegisterAPIRoutes(c *Controllers) {
	// Chart endpoints
	http.HandleFunc("/api/chart/candles", c.Market.Candles)
	http.HandleFunc("/api/chart/liquidation", c.Market.Liquidation)
	http.HandleFunc("/api/chart/positions", c.Account.Positions)
	http.HandleFunc("/api/chart/watchlist", c.Market.Watchlist)
	http.HandleFunc("/api/chart/swingpoints", c.Market.SwingPoints)

	// Liquidation endpoints
	http.HandleFunc("/api/liquidation/all", c.Market.AllLiquidation)

	// Account endpoints
	http.HandleFunc("/api/account/balance", c.Account.Balance)

	// Market data endpoints
	http.HandleFunc("/api/ticker", c.Market.Ticker)
	http.HandleFunc("/api/market/precision", c.Market.MarketPrecision)

	// Config endpoints
	http.HandleFunc("/api/config/symbols", c.Market.Symbols)
	http.HandleFunc("/api/config/chart", c.Market.ChartConfig)

	// Trade endpoints
	http.HandleFunc("/api/trades", c.Trades.ActiveTrades)
	http.HandleFunc("/api/trades/history", c.Trades.TradeHistory)
}
