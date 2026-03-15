package routes

import (
	"net/http"
	"strings"
	"sync"

	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/repository"
	"github.com/asifr/quant-trading/server/handlers/account"
	"github.com/asifr/quant-trading/server/handlers/market"
	"github.com/asifr/quant-trading/server/handlers/trades"
)

// ExchangeInstance holds an exchange API and its metadata.
type ExchangeInstance struct {
	Name    string
	API     interfaces.ExchangeAPI
	Symbols []string
}

// ExchangeRegistry manages multiple exchange instances.
type ExchangeRegistry struct {
	exchanges map[string]*ExchangeInstance
	mu        sync.RWMutex
	defaultEx string
}

// NewExchangeRegistry creates a new exchange registry.
func NewExchangeRegistry() *ExchangeRegistry {
	return &ExchangeRegistry{
		exchanges: make(map[string]*ExchangeInstance),
	}
}

// Register adds an exchange to the registry.
func (r *ExchangeRegistry) Register(name string, api interfaces.ExchangeAPI, symbols []string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	name = strings.ToLower(name)
	r.exchanges[name] = &ExchangeInstance{
		Name:    name,
		API:     api,
		Symbols: symbols,
	}

	// First registered exchange becomes the default
	if r.defaultEx == "" {
		r.defaultEx = name
	}
}

// Get returns an exchange by name, or the default if name is empty.
func (r *ExchangeRegistry) Get(name string) *ExchangeInstance {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if name == "" {
		name = r.defaultEx
	}
	name = strings.ToLower(name)
	return r.exchanges[name]
}

// GetDefault returns the default exchange.
func (r *ExchangeRegistry) GetDefault() *ExchangeInstance {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.exchanges[r.defaultEx]
}

// Names returns all registered exchange names.
func (r *ExchangeRegistry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()

	names := make([]string, 0, len(r.exchanges))
	for name := range r.exchanges {
		names = append(names, name)
	}
	return names
}

// Controllers holds all API controllers with exchange selection support.
type Controllers struct {
	registry *ExchangeRegistry
	redis    *repository.RedisRepository

	// Controller caches per exchange
	marketControllers  map[string]*market.Controller
	tradesControllers  map[string]*trades.Controller
	accountControllers map[string]*account.Controller
	mu                 sync.RWMutex
}

// NewControllers creates controllers with exchange registry support.
func NewControllers(registry *ExchangeRegistry, redis *repository.RedisRepository) *Controllers {
	return &Controllers{
		registry:           registry,
		redis:              redis,
		marketControllers:  make(map[string]*market.Controller),
		tradesControllers:  make(map[string]*trades.Controller),
		accountControllers: make(map[string]*account.Controller),
	}
}

// getMarketController returns or creates a market controller for the exchange.
func (c *Controllers) getMarketController(exchangeName string) *market.Controller {
	c.mu.RLock()
	if ctrl, ok := c.marketControllers[exchangeName]; ok {
		c.mu.RUnlock()
		return ctrl
	}
	c.mu.RUnlock()

	c.mu.Lock()
	defer c.mu.Unlock()

	// Double-check after acquiring write lock
	if ctrl, ok := c.marketControllers[exchangeName]; ok {
		return ctrl
	}

	ex := c.registry.Get(exchangeName)
	if ex == nil {
		return nil
	}

	ctrl := market.NewController(ex.API, c.redis, ex.Symbols, ex.Name)
	c.marketControllers[exchangeName] = ctrl
	return ctrl
}

// getTradesController returns or creates a trades controller for the exchange.
func (c *Controllers) getTradesController(exchangeName string) *trades.Controller {
	c.mu.RLock()
	if ctrl, ok := c.tradesControllers[exchangeName]; ok {
		c.mu.RUnlock()
		return ctrl
	}
	c.mu.RUnlock()

	c.mu.Lock()
	defer c.mu.Unlock()

	if ctrl, ok := c.tradesControllers[exchangeName]; ok {
		return ctrl
	}

	ex := c.registry.Get(exchangeName)
	if ex == nil {
		return nil
	}

	ctrl := trades.NewController(ex.API, c.redis, ex.Name)
	c.tradesControllers[exchangeName] = ctrl
	return ctrl
}

// getAccountController returns or creates an account controller for the exchange.
func (c *Controllers) getAccountController(exchangeName string) *account.Controller {
	c.mu.RLock()
	if ctrl, ok := c.accountControllers[exchangeName]; ok {
		c.mu.RUnlock()
		return ctrl
	}
	c.mu.RUnlock()

	c.mu.Lock()
	defer c.mu.Unlock()

	if ctrl, ok := c.accountControllers[exchangeName]; ok {
		return ctrl
	}

	ex := c.registry.Get(exchangeName)
	if ex == nil {
		return nil
	}

	ctrl := account.NewController(ex.API)
	c.accountControllers[exchangeName] = ctrl
	return ctrl
}

// extractExchange gets the exchange name from query parameter, defaulting to the first registered.
func (c *Controllers) extractExchange(r *http.Request) string {
	exchange := r.URL.Query().Get("exchange")
	if exchange == "" {
		if def := c.registry.GetDefault(); def != nil {
			return def.Name
		}
	}
	return strings.ToLower(exchange)
}

// wrapHandler creates a handler that routes to the correct exchange controller.
func (c *Controllers) wrapMarketHandler(handler func(*market.Controller) http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		exchangeName := c.extractExchange(r)
		ctrl := c.getMarketController(exchangeName)
		if ctrl == nil {
			http.Error(w, "Exchange not found: "+exchangeName, http.StatusBadRequest)
			return
		}
		handler(ctrl)(w, r)
	}
}

func (c *Controllers) wrapTradesHandler(handler func(*trades.Controller) http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		exchangeName := c.extractExchange(r)
		ctrl := c.getTradesController(exchangeName)
		if ctrl == nil {
			http.Error(w, "Exchange not found: "+exchangeName, http.StatusBadRequest)
			return
		}
		handler(ctrl)(w, r)
	}
}

func (c *Controllers) wrapAccountHandler(handler func(*account.Controller) http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		exchangeName := c.extractExchange(r)
		ctrl := c.getAccountController(exchangeName)
		if ctrl == nil {
			http.Error(w, "Exchange not found: "+exchangeName, http.StatusBadRequest)
			return
		}
		handler(ctrl)(w, r)
	}
}

// GetExchanges returns the list of available exchanges (for API endpoint).
func (c *Controllers) GetExchanges(w http.ResponseWriter, r *http.Request) {
	names := c.registry.Names()
	defaultEx := ""
	if def := c.registry.GetDefault(); def != nil {
		defaultEx = def.Name
	}

	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"exchanges":[`))
	for i, name := range names {
		if i > 0 {
			w.Write([]byte(","))
		}
		w.Write([]byte(`"` + name + `"`))
	}
	w.Write([]byte(`],"default":"` + defaultEx + `"}`))
}

// RegisterAPIRoutes registers all API routes with exchange selection support.
func RegisterAPIRoutes(c *Controllers) {
	// Exchange list endpoint
	http.HandleFunc("/api/exchanges", c.GetExchanges)

	// Chart endpoints
	http.HandleFunc("/api/chart/candles", c.wrapMarketHandler(func(ctrl *market.Controller) http.HandlerFunc {
		return ctrl.Candles
	}))
	http.HandleFunc("/api/chart/liquidation", c.wrapMarketHandler(func(ctrl *market.Controller) http.HandlerFunc {
		return ctrl.Liquidation
	}))
	http.HandleFunc("/api/chart/positions", c.wrapAccountHandler(func(ctrl *account.Controller) http.HandlerFunc {
		return ctrl.Positions
	}))
	http.HandleFunc("/api/chart/watchlist", c.wrapMarketHandler(func(ctrl *market.Controller) http.HandlerFunc {
		return ctrl.Watchlist
	}))
	http.HandleFunc("/api/chart/swingpoints", c.wrapMarketHandler(func(ctrl *market.Controller) http.HandlerFunc {
		return ctrl.SwingPoints
	}))

	// Liquidation endpoints
	http.HandleFunc("/api/liquidation/all", c.wrapMarketHandler(func(ctrl *market.Controller) http.HandlerFunc {
		return ctrl.AllLiquidation
	}))

	// Account endpoints
	http.HandleFunc("/api/account/balance", c.wrapAccountHandler(func(ctrl *account.Controller) http.HandlerFunc {
		return ctrl.Balance
	}))

	// Market data endpoints
	http.HandleFunc("/api/ticker", c.wrapMarketHandler(func(ctrl *market.Controller) http.HandlerFunc {
		return ctrl.Ticker
	}))
	http.HandleFunc("/api/market/precision", c.wrapMarketHandler(func(ctrl *market.Controller) http.HandlerFunc {
		return ctrl.MarketPrecision
	}))

	// Config endpoints
	http.HandleFunc("/api/config/symbols", c.wrapMarketHandler(func(ctrl *market.Controller) http.HandlerFunc {
		return ctrl.Symbols
	}))
	http.HandleFunc("/api/config/chart", c.wrapMarketHandler(func(ctrl *market.Controller) http.HandlerFunc {
		return ctrl.ChartConfig
	}))

	// Trade endpoints
	http.HandleFunc("/api/trades", c.wrapTradesHandler(func(ctrl *trades.Controller) http.HandlerFunc {
		return ctrl.ActiveTrades
	}))
	http.HandleFunc("/api/trades/history", c.wrapTradesHandler(func(ctrl *trades.Controller) http.HandlerFunc {
		return ctrl.TradeHistory
	}))
}
