// Package exchange provides exchange API integrations.
package exchange

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/pquerna/otp/totp"
	"golang.org/x/time/rate"
)

// Compile-time interface verification.
var _ interfaces.ExchangeAPI = (*GrowwAPIAdapter)(nil)

// Groww API rate limits (per second)
const (
	// growwOrdersRateLimit   = 10 // Orders: 10/sec, 250/min
	// growwLiveDataRateLimit = 10 // Live Data: 10/sec, 300/min
	// growwNonTradingLimit   = 20 // Non Trading: 20/sec, 500/min
	growwDefaultRateLimit = 5 // Default conservative limit
)

// GrowwAPI is the Groww API client for Indian stock futures trading.
type GrowwAPI struct {
	totpAPIKey string // JWT with role "auth-totp" (permanent)
	totpSecret string // TOTP secret for generating 6-digit codes
	baseURL    string
	// logger is the service-scoped logger from the exchange factory (same pattern as CoinDCXAPI.logger).
	logger     *logger.Logger
	useFutures bool
	client     *http.Client

	// Token management
	accessToken string
	tokenExpiry time.Time
	tokenMutex  sync.RWMutex

	// Rate limiting - Groww allows 10 requests/second for most endpoints
	rateLimiter *rate.Limiter

	// Instrument cache
	instruments     map[string]*models.GrowwInstrument
	instrumentMutex sync.RWMutex
}

// NewGrowwAPI creates a new Groww API client.
func NewGrowwAPI(totpAPIKey, totpSecret, baseURL string, exLog *logger.Logger, useFutures bool) *GrowwAPI {
	return NewGrowwAPIWithConfig(totpAPIKey, totpSecret, baseURL, exLog, useFutures, DefaultHTTPClientConfig())
}

// NewGrowwAPIWithConfig creates a new Groww API client with custom HTTP settings.
func NewGrowwAPIWithConfig(totpAPIKey, totpSecret, baseURL string, exLog *logger.Logger, useFutures bool, httpCfg HTTPClientConfig) *GrowwAPI {
	transport := &http.Transport{
		MaxIdleConns:        httpCfg.MaxIdleConns,
		MaxIdleConnsPerHost: httpCfg.MaxIdleConnsPerHost,
		MaxConnsPerHost:     httpCfg.MaxConnsPerHost,
		IdleConnTimeout:     time.Duration(httpCfg.IdleConnTimeoutSecs) * time.Second,
		DisableCompression:  false,
	}

	// Create rate limiter: 10 requests per second with burst of 10
	// This respects Groww's rate limit of 10 req/sec for most endpoints
	rateLimiter := rate.NewLimiter(rate.Limit(growwDefaultRateLimit), growwDefaultRateLimit)

	return &GrowwAPI{
		totpAPIKey:  totpAPIKey,
		totpSecret:  totpSecret,
		baseURL:     strings.TrimSuffix(baseURL, "/"),
		logger:      exLog,
		useFutures:  useFutures,
		rateLimiter: rateLimiter,
		client: &http.Client{
			Timeout:   time.Duration(httpCfg.RequestTimeoutSecs) * time.Second,
			Transport: transport,
		},
		instruments: make(map[string]*models.GrowwInstrument),
	}
}

// waitForRateLimit waits for rate limiter before making a request.
// Returns error if context is cancelled while waiting.
func (api *GrowwAPI) waitForRateLimit(ctx context.Context) error {
	return api.rateLimiter.Wait(ctx)
}

// getAccessToken returns a valid access token, refreshing if necessary.
func (api *GrowwAPI) getAccessToken(ctx context.Context) (string, error) {
	api.tokenMutex.RLock()
	if api.accessToken != "" && time.Now().Before(api.tokenExpiry.Add(-5*time.Minute)) {
		token := api.accessToken
		api.tokenMutex.RUnlock()
		return token, nil
	}
	api.tokenMutex.RUnlock()

	// Need to refresh token
	api.tokenMutex.Lock()
	defer api.tokenMutex.Unlock()

	// Double-check after acquiring write lock
	if api.accessToken != "" && time.Now().Before(api.tokenExpiry.Add(-5*time.Minute)) {
		return api.accessToken, nil
	}

	// Generate TOTP code
	code, err := totp.GenerateCode(api.totpSecret, time.Now())
	if err != nil {
		return "", fmt.Errorf("failed to generate TOTP: %w", err)
	}

	// Request new access token
	reqBody := map[string]string{
		"key_type": "totp",
		"totp":     code,
	}
	jsonBody, _ := json.Marshal(reqBody)

	req, err := http.NewRequestWithContext(ctx, "POST", "https://api.groww.in/v1/token/api/access", bytes.NewBuffer(jsonBody))
	if err != nil {
		return "", fmt.Errorf("failed to create token request: %w", err)
	}

	req.Header.Set("Authorization", "Bearer "+api.totpAPIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-API-VERSION", "1.0")

	resp, err := api.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("token request failed: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("token request returned %d: %s", resp.StatusCode, string(body))
	}

	var tokenResp struct {
		Token  string `json:"token"`
		Expiry string `json:"expiry"`
	}
	if err := json.Unmarshal(body, &tokenResp); err != nil {
		return "", fmt.Errorf("failed to parse token response: %w", err)
	}

	api.accessToken = tokenResp.Token
	// Parse expiry time (format: "2026-04-02T06:00:00")
	if expiry, err := time.Parse("2006-01-02T15:04:05", tokenResp.Expiry); err == nil {
		api.tokenExpiry = expiry
	} else {
		// Default to 6 AM IST next day
		api.tokenExpiry = time.Now().Add(12 * time.Hour)
	}

	if api.logger != nil {
		api.logger.Info().
			Str("expiry", api.tokenExpiry.Format(time.RFC3339)).
			Msg("Groww access token refreshed")
	}

	return api.accessToken, nil
}

// doAuthedRequest performs an authenticated API request with rate limiting.
func (api *GrowwAPI) doAuthedRequest(ctx context.Context, method, url string, body interface{}) (*http.Response, []byte, error) {
	// Wait for rate limiter before making request
	if err := api.waitForRateLimit(ctx); err != nil {
		return nil, nil, fmt.Errorf("rate limit wait cancelled: %w", err)
	}

	token, err := api.getAccessToken(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get access token: %w", err)
	}

	var reqBody io.Reader
	if body != nil {
		jsonBody, _ := json.Marshal(body)
		reqBody = bytes.NewBuffer(jsonBody)
	}

	req, err := http.NewRequestWithContext(ctx, method, url, reqBody)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-API-VERSION", "1.0")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := api.client.Do(req)
	if err != nil {
		return nil, nil, err
	}

	respBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	return resp, respBody, nil
}

// extractUnderlying extracts the underlying symbol from a futures symbol.
// Examples:
//   - "RELIANCE26APRFUT" -> "RELIANCE"
//   - "BANKNIFTY26APRFUT" -> "BANKNIFTY"
//   - "NIFTY26APRFUT" -> "NIFTY"
//   - "BAJAJ-AUTO26APRFUT" -> "BAJAJ-AUTO"
//   - "TCS" -> "TCS" (already underlying)
func extractUnderlying(symbol string) string {
	// If it doesn't end with FUT, assume it's already an underlying
	if !strings.HasSuffix(symbol, "FUT") {
		return symbol
	}

	// Pattern: {UNDERLYING}{YY}{MMM}FUT
	// Find where the year digits start (2 digits followed by 3-letter month and FUT)
	// Months: JAN, FEB, MAR, APR, MAY, JUN, JUL, AUG, SEP, OCT, NOV, DEC
	months := []string{"JAN", "FEB", "MAR", "APR", "MAY", "JUN", "JUL", "AUG", "SEP", "OCT", "NOV", "DEC"}

	for _, month := range months {
		suffix := month + "FUT"
		idx := strings.Index(symbol, suffix)
		if idx > 2 { // At least 2 chars for year before month
			// Check if the 2 chars before month are digits (year)
			yearStart := idx - 2
			if yearStart >= 0 && isDigit(symbol[yearStart]) && isDigit(symbol[yearStart+1]) {
				return symbol[:yearStart]
			}
		}
	}

	// Fallback: remove last 9 chars (YYMONTHFUT pattern like "26APRFUT")
	if len(symbol) > 9 {
		return symbol[:len(symbol)-9]
	}

	return symbol
}

// isDigit checks if a byte is a digit character.
func isDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

// isIndexSymbol checks if the underlying is an index (not a stock).
// Indices don't have CASH segment data, only FNO.
func isIndexSymbol(underlying string) bool {
	indices := map[string]bool{
		"NIFTY":      true,
		"BANKNIFTY":  true,
		"FINNIFTY":   true,
		"MIDCPNIFTY": true,
		"NIFTYNXT50": true,
		"SENSEX":     true,
		"BANKEX":     true,
	}
	return indices[underlying]
}

// GetCurrentFuturesSymbol converts an underlying symbol to the current month's futures symbol.
// Example: "RELIANCE" -> "RELIANCE26APRFUT" (if current month is April 2026)
// If the symbol already ends with FUT, it returns as-is.
func GetCurrentFuturesSymbol(underlying string) string {
	// If already a futures symbol, return as-is
	if strings.HasSuffix(underlying, "FUT") {
		return underlying
	}

	// Get current month's expiry format
	now := time.Now()
	year := now.Year() % 100 // Last 2 digits of year
	month := strings.ToUpper(now.Month().String()[:3])

	return fmt.Sprintf("%s%02d%sFUT", underlying, year, month)
}

// GetNearMonthFuturesSymbol converts an underlying to the near month futures symbol.
// Near month is the current month if before expiry (last Thursday), otherwise next month.
func GetNearMonthFuturesSymbol(underlying string) string {
	// If already a futures symbol, return as-is
	if strings.HasSuffix(underlying, "FUT") {
		return underlying
	}

	now := time.Now()

	// Find last Thursday of current month (typical FNO expiry)
	year, month, _ := now.Date()
	lastDay := time.Date(year, month+1, 0, 0, 0, 0, 0, now.Location())
	lastThursday := lastDay
	for lastThursday.Weekday() != time.Thursday {
		lastThursday = lastThursday.AddDate(0, 0, -1)
	}

	// If we're past expiry, use next month
	targetMonth := now.Month()
	targetYear := now.Year()
	if now.After(lastThursday) {
		targetMonth++
		if targetMonth > 12 {
			targetMonth = 1
			targetYear++
		}
	}

	monthStr := strings.ToUpper(targetMonth.String()[:3])
	return fmt.Sprintf("%s%02d%sFUT", underlying, targetYear%100, monthStr)
}

// ConvertSymbolToPair converts internal symbol format to Groww format.
// For Groww FNO: "NIFTY26APRFUT" -> "NSE-NIFTY-28Apr26-FUT"
// For Groww CASH: "SBIN" -> "NSE-SBIN"
func (api *GrowwAPI) ConvertSymbolToPair(symbol string) string {
	// If already in Groww format, return as-is
	if strings.HasPrefix(symbol, "NSE-") || strings.HasPrefix(symbol, "BSE-") {
		return symbol
	}

	// For futures, the symbol should already be in trading_symbol format
	// Just return as-is for now, the actual conversion happens in order placement
	return symbol
}

// ConvertPairToSymbol converts Groww pair format back to internal symbol format.
func (api *GrowwAPI) ConvertPairToSymbol(pair string) string {
	// Remove NSE- or BSE- prefix
	if strings.HasPrefix(pair, "NSE-") {
		return pair[4:]
	}
	if strings.HasPrefix(pair, "BSE-") {
		return pair[4:]
	}
	return pair
}

// GetKlines fetches historical kline/candlestick data.
func (api *GrowwAPI) GetKlines(ctx context.Context, symbol, interval string, limit int, excludeDeveloping bool) (models.CandleSlice, error) {
	fetchLimit := limit
	if excludeDeveloping {
		fetchLimit = limit + 1
	}

	candles, err := withRetry(ctx, DefaultRetryConfig(), func() (models.CandleSlice, error) {
		return api.getKlinesOnce(ctx, symbol, interval, fetchLimit, time.Now())
	})
	if err != nil {
		return nil, err
	}

	if excludeDeveloping && len(candles) > 1 {
		candles = candles[:len(candles)-1]
	}

	return candles, nil
}

// GetKlinesWithEndTime fetches historical kline/candlestick data ending at a specific time.
func (api *GrowwAPI) GetKlinesWithEndTime(ctx context.Context, symbol, interval string, limit int, endTime int64) (models.CandleSlice, error) {
	return withRetry(ctx, DefaultRetryConfig(), func() (models.CandleSlice, error) {
		return api.getKlinesOnce(ctx, symbol, interval, limit, time.Unix(endTime, 0))
	})
}

// getKlinesOnce performs a single attempt to fetch kline data from Groww.
// For FNO symbols, it extracts the underlying and fetches CASH segment data
// to get full historical data (futures contracts have limited history).
// Index symbols (NIFTY, BANKNIFTY, etc.) use FNO segment as they don't have CASH data.
// Supports both underlying symbols (e.g., "RELIANCE") and full futures symbols (e.g., "RELIANCE26APRFUT").
func (api *GrowwAPI) getKlinesOnce(ctx context.Context, symbol, interval string, limit int, endTime time.Time) (models.CandleSlice, error) {
	reqStart := time.Now()

	// Extract underlying symbol (handles both "RELIANCE" and "RELIANCE26APRFUT")
	underlying := extractUnderlying(symbol)

	// Determine segment - indices don't have CASH data, use FNO
	segment := "CASH"
	tradingSymbol := underlying
	if isIndexSymbol(underlying) {
		segment = "FNO"
		// For indices, we need the full futures symbol
		// If symbol is already a futures symbol, use it; otherwise generate current month
		if strings.HasSuffix(symbol, "FUT") {
			tradingSymbol = symbol
		} else {
			tradingSymbol = GetNearMonthFuturesSymbol(underlying)
		}
	}

	// Convert interval to Groww format and calculate duration
	intervalMinutes := map[string]int{
		"1m": 1, "5m": 5, "15m": 15, "30m": 30,
		"1h": 60, "2h": 120, "4h": 240, "1d": 1440, "1w": 10080,
	}
	minutes := intervalMinutes[interval]
	if minutes == 0 {
		minutes = 1
	}

	// Calculate time range
	startTime := endTime.Add(-time.Duration(limit*minutes) * time.Minute)

	// Format times for Groww API
	startStr := startTime.Format("2006-01-02 15:04:05")
	endStr := endTime.Format("2006-01-02 15:04:05")

	// Use the deprecated but working endpoint
	url := fmt.Sprintf("%s/v1/historical/candle/range?exchange=NSE&segment=%s&trading_symbol=%s&start_time=%s&end_time=%s&interval_in_minutes=%d",
		api.baseURL, segment, tradingSymbol, strings.ReplaceAll(startStr, " ", "%20"), strings.ReplaceAll(endStr, " ", "%20"), minutes)

	resp, body, err := api.doAuthedRequest(ctx, "GET", url, nil)
	elapsed := time.Since(reqStart)

	if elapsed > time.Second && api.logger != nil {
		api.logger.Warn().
			Str("symbol", symbol).
			Str("interval", interval).
			Int("limit", limit).
			Int64("elapsed_ms", elapsed.Milliseconds()).
			Msg("⚠️ SLOW API: GetKlines")
	}

	if err != nil {
		return nil, fmt.Errorf("request failed (took %dms): %w", elapsed.Milliseconds(), err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("API returned status %d: %s", resp.StatusCode, string(body))
	}

	var response struct {
		Status  string `json:"status"`
		Payload struct {
			Candles [][]interface{} `json:"candles"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}

	if response.Status != "SUCCESS" {
		return nil, fmt.Errorf("API returned error status: %s", response.Status)
	}

	candles := make(models.CandleSlice, 0, len(response.Payload.Candles))
	for _, c := range response.Payload.Candles {
		if len(c) < 6 {
			continue
		}
		// Format: [timestamp, open, high, low, close, volume]
		// Safely extract values with nil checks
		ts, ok := c[0].(float64)
		if !ok || c[1] == nil || c[2] == nil || c[3] == nil || c[4] == nil || c[5] == nil {
			continue
		}
		open, ok1 := c[1].(float64)
		high, ok2 := c[2].(float64)
		low, ok3 := c[3].(float64)
		close, ok4 := c[4].(float64)
		vol, ok5 := c[5].(float64)
		if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 {
			continue
		}
		candles = append(candles, models.Candle{
			Timestamp: time.Unix(int64(ts), 0),
			Open:      open,
			High:      high,
			Low:       low,
			Close:     close,
			Volume:    vol,
		})
	}

	sort.Slice(candles, func(i, j int) bool {
		return candles[i].Timestamp.Before(candles[j].Timestamp)
	})

	return candles, nil
}

// GetTicker fetches the current ticker price for a symbol.
// Falls back to daily candle if 1-minute data isn't available (e.g., market closed).
func (api *GrowwAPI) GetTicker(ctx context.Context, symbol string) (interfaces.TickerResult, error) {
	// Prefer Groww's live-data quote for "original" ticker price (LTP).
	// Candle-close fallbacks can diverge from LTP, especially during active sessions.

	underlying := extractUnderlying(symbol)
	segment := "CASH"
	tradingSymbol := symbol
	// Indices don't have CASH segment data, only FNO.
	if isIndexSymbol(underlying) {
		segment = "FNO"
		tradingSymbol = GetNearMonthFuturesSymbol(underlying)
	} else if api.useFutures {
		segment = "FNO"
		tradingSymbol = GetNearMonthFuturesSymbol(underlying)
	}

	quoteURL := fmt.Sprintf(
		"%s/v1/live-data/quote?exchange=NSE&segment=%s&trading_symbol=%s",
		api.baseURL,
		url.QueryEscape(segment),
		url.QueryEscape(tradingSymbol),
	)
	resp, body, err := api.doAuthedRequest(ctx, "GET", quoteURL, nil)
	if err == nil && resp != nil && resp.StatusCode == http.StatusOK {
		var q struct {
			Status  string `json:"status"`
			Payload struct {
				LastPrice float64 `json:"last_price"`
			} `json:"payload"`
		}
		if json.Unmarshal(body, &q) == nil && strings.EqualFold(q.Status, "SUCCESS") && q.Payload.LastPrice > 0 {
			return &GrowwTickerResult{LastPrice: q.Payload.LastPrice}, nil
		}
	}

	// Fallback: Groww intraday (1m) data is often unavailable/off-hours.
	// Use the smallest reliable interval first, then fallback to daily with a wider lookback.
	tryIntervals := []struct {
		interval string
		limit    int
	}{
		{"5m", 10},
		{"15m", 10},
		{"1h", 10},
		{"1d", 30},
	}

	var lastErr error
	if err != nil {
		lastErr = err
	}
	for _, t := range tryIntervals {
		candles, err := api.GetKlines(ctx, symbol, t.interval, t.limit, false)
		if err != nil {
			lastErr = err
			continue
		}
		if len(candles) > 0 {
			return &GrowwTickerResult{LastPrice: candles[len(candles)-1].Close}, nil
		}
	}

	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("no ticker data for %s", symbol)
}

// GrowwTickerResult implements interfaces.TickerResult.
type GrowwTickerResult struct {
	LastPrice float64
}

func (t *GrowwTickerResult) GetLastPrice() float64 {
	return t.LastPrice
}

// GetAllTickers fetches all ticker prices.
func (api *GrowwAPI) GetAllTickers(ctx context.Context) (map[string]float64, error) {
	// Groww doesn't have a bulk ticker endpoint
	// Return empty map - individual tickers will be fetched as needed
	return make(map[string]float64), nil
}

// GetPricePrecision returns the decimal precision for a symbol's price.
func (api *GrowwAPI) GetPricePrecision(symbol string) int {
	// Default precision for Indian stocks
	return 2
}

// PlaceOrder places a new order on Groww.
func (api *GrowwAPI) PlaceOrder(
	ctx context.Context,
	symbol string,
	price float64,
	side string,
	orderType string,
	quantity float64,
	stopLoss float64,
	takeProfit float64,
	leverage int,
) (interfaces.OrderResult, error) {
	segment := "FNO"
	if !api.useFutures {
		segment = "CASH"
	}

	// Determine product type
	product := "INTRADAY" // For futures intraday
	if !api.useFutures {
		product = "CNC" // Cash and Carry for delivery
	}

	// Convert order type
	growwOrderType := "MARKET"
	if strings.ToLower(orderType) == "limit" {
		growwOrderType = "LIMIT"
	}

	// Convert side
	transactionType := "BUY"
	if strings.ToLower(side) == "sell" {
		transactionType = "SELL"
	}

	reqBody := map[string]interface{}{
		"exchange":         "NSE",
		"segment":          segment,
		"trading_symbol":   symbol,
		"transaction_type": transactionType,
		"order_type":       growwOrderType,
		"quantity":         int(quantity),
		"product":          product,
		"validity":         "DAY",
	}

	if growwOrderType == "LIMIT" && price > 0 {
		reqBody["price"] = price
	}

	url := fmt.Sprintf("%s/v1/order/create", api.baseURL)
	resp, body, err := api.doAuthedRequest(ctx, "POST", url, reqBody)
	if err != nil {
		return nil, fmt.Errorf("order request failed: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("order failed with status %d: %s", resp.StatusCode, string(body))
	}

	var orderResp struct {
		Status  string `json:"status"`
		Payload struct {
			GrowwOrderID string `json:"groww_order_id"`
		} `json:"payload"`
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &orderResp); err != nil {
		return nil, fmt.Errorf("failed to parse order response: %w", err)
	}

	if orderResp.Status != "SUCCESS" {
		return nil, fmt.Errorf("order failed: %s - %s", orderResp.Error.Code, orderResp.Error.Message)
	}

	return &GrowwOrderResult{
		OrderID:  orderResp.Payload.GrowwOrderID,
		Symbol:   symbol,
		Price:    price,
		Quantity: quantity,
		Side:     side,
		Status:   "OPEN",
		RawData:  orderResp,
	}, nil
}

// GrowwOrderResult implements interfaces.OrderResult.
type GrowwOrderResult struct {
	OrderID  string
	Symbol   string
	Price    float64
	Quantity float64
	Side     string
	Status   string
	RawData  interface{}
}

func (o *GrowwOrderResult) GetOrderID() string   { return o.OrderID }
func (o *GrowwOrderResult) GetSymbol() string    { return o.Symbol }
func (o *GrowwOrderResult) GetPrice() float64    { return o.Price }
func (o *GrowwOrderResult) GetQuantity() float64 { return o.Quantity }
func (o *GrowwOrderResult) GetSide() string      { return o.Side }
func (o *GrowwOrderResult) GetStatus() string    { return o.Status }
func (o *GrowwOrderResult) GetRaw() interface{}  { return o.RawData }

// CreatePositionTPSL creates take profit and stop loss for a position.
func (api *GrowwAPI) CreatePositionTPSL(
	ctx context.Context,
	positionID string,
	pair string,
	takeProfit float64,
	stopLoss float64,
) (*interfaces.TPSLResult, error) {
	// Groww handles TP/SL differently - through GTT orders
	// For now, return success without actual implementation
	return &interfaces.TPSLResult{}, nil
}

// GetFuturesOrders fetches futures orders.
func (api *GrowwAPI) GetFuturesOrders(ctx context.Context, status, side string, page, size int) ([]interfaces.FuturesOrder, error) {
	segment := "FNO"
	if !api.useFutures {
		segment = "CASH"
	}

	url := fmt.Sprintf("%s/v1/order/list?segment=%s", api.baseURL, segment)
	resp, body, err := api.doAuthedRequest(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to get orders: %s", string(body))
	}

	var orderResp struct {
		Status  string `json:"status"`
		Payload struct {
			OrderList []map[string]interface{} `json:"order_list"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(body, &orderResp); err != nil {
		return nil, err
	}

	orders := make([]interfaces.FuturesOrder, 0, len(orderResp.Payload.OrderList))
	for _, o := range orderResp.Payload.OrderList {
		orders = append(orders, &GrowwFuturesOrder{raw: o})
	}

	return orders, nil
}

// GrowwFuturesOrder implements interfaces.FuturesOrder.
type GrowwFuturesOrder struct {
	raw map[string]interface{}
}

func (o *GrowwFuturesOrder) GetID() string {
	if id, ok := o.raw["groww_order_id"].(string); ok {
		return id
	}
	return ""
}
func (o *GrowwFuturesOrder) GetPair() string {
	if pair, ok := o.raw["trading_symbol"].(string); ok {
		return pair
	}
	return ""
}
func (o *GrowwFuturesOrder) GetSide() string {
	if side, ok := o.raw["transaction_type"].(string); ok {
		return strings.ToLower(side)
	}
	return ""
}
func (o *GrowwFuturesOrder) GetStatus() string {
	if status, ok := o.raw["order_status"].(string); ok {
		return status
	}
	return ""
}
func (o *GrowwFuturesOrder) GetOrderType() string {
	if ot, ok := o.raw["order_type"].(string); ok {
		return ot
	}
	return ""
}
func (o *GrowwFuturesOrder) GetCreatedAt() interface{} {
	return o.raw["created_at"]
}
func (o *GrowwFuturesOrder) GetUpdatedAt() interface{} {
	return o.raw["exchange_time"]
}
func (o *GrowwFuturesOrder) GetRaw() map[string]interface{} {
	return o.raw
}

// CancelFuturesOrder cancels a futures order.
func (api *GrowwAPI) CancelFuturesOrder(ctx context.Context, orderID string) error {
	segment := "FNO"
	if !api.useFutures {
		segment = "CASH"
	}

	url := fmt.Sprintf("%s/v1/order/cancel/%s?segment=%s", api.baseURL, orderID, segment)
	resp, body, err := api.doAuthedRequest(ctx, "DELETE", url, nil)
	if err != nil {
		return err
	}

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("failed to cancel order: %s", string(body))
	}

	return nil
}

// ExitPosition closes an open position.
func (api *GrowwAPI) ExitPosition(ctx context.Context, positionID string) error {
	// Groww doesn't have a direct exit position endpoint
	// Need to place an opposite order
	return fmt.Errorf("ExitPosition not implemented for Groww - use PlaceOrder with opposite side")
}

// PartialClosePosition closes a portion of an open position.
func (api *GrowwAPI) PartialClosePosition(ctx context.Context, positionID, symbol, side string, quantity float64) error {
	// Place opposite order
	oppositeSide := "sell"
	if strings.ToLower(side) == "sell" || strings.ToLower(side) == "short" {
		oppositeSide = "buy"
	}

	_, err := api.PlaceOrder(ctx, symbol, 0, oppositeSide, "market", quantity, 0, 0, 1)
	return err
}

// GetOpenPositions returns all open positions.
func (api *GrowwAPI) GetOpenPositions(ctx context.Context) ([]map[string]interface{}, error) {
	segment := "FNO"
	if !api.useFutures {
		segment = "CASH"
	}

	// Groww positions are part of the Portfolio APIs.
	// Docs: GET /v1/positions/user?segment=...
	url := fmt.Sprintf("%s/v1/positions/user?segment=%s", api.baseURL, url.QueryEscape(segment))
	resp, body, err := api.doAuthedRequest(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to get positions: %s", string(body))
	}

	var posResp struct {
		Status  string `json:"status"`
		Payload struct {
			Positions []map[string]interface{} `json:"positions"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(body, &posResp); err != nil {
		return nil, err
	}

	// Normalize into the format expected by shared execution logic:
	// - pair: string (used to match symbol)
	// - active_pos: float64 (non-zero means open position)
	normalized := make([]map[string]interface{}, 0, len(posResp.Payload.Positions))
	for _, p := range posResp.Payload.Positions {
		tradingSymbol, _ := p["trading_symbol"].(string)
		activePos := 0.0
		switch v := p["quantity"].(type) {
		case float64:
			activePos = v
		case int:
			activePos = float64(v)
		case int64:
			activePos = float64(v)
		}

		out := map[string]interface{}{
			"pair":       api.ConvertSymbolToPair(tradingSymbol),
			"active_pos": activePos,
			"raw":        p,
		}
		normalized = append(normalized, out)
	}

	return normalized, nil
}

// GetFuturesWallets retrieves futures wallet balances.
func (api *GrowwAPI) GetFuturesWallets(ctx context.Context) ([]map[string]interface{}, error) {
	// Docs: GET /v1/margins/detail/user
	url := fmt.Sprintf("%s/v1/margins/detail/user", api.baseURL)
	resp, body, err := api.doAuthedRequest(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to get wallets: %s", string(body))
	}

	var marginResp struct {
		Status  string                 `json:"status"`
		Payload map[string]interface{} `json:"payload"`
	}
	if err := json.Unmarshal(body, &marginResp); err != nil {
		return nil, err
	}

	// Normalize the payload to preserve old field names used by sizing logic.
	normalized := marginResp.Payload
	if normalized == nil {
		normalized = map[string]interface{}{}
	}
	// Map Groww's "future_balance_available" to our legacy "available_margin" key.
	if _, ok := normalized["available_margin"]; !ok {
		if fno, ok := normalized["fno_margin_details"].(map[string]interface{}); ok {
			if v, ok := fno["future_balance_available"]; ok {
				normalized["available_margin"] = v
			}
		}
	}
	// Provide a best-effort "total_account_equity" if absent.
	// For now, use clear_cash + collateral_available + adhoc_margin (all in rupees).
	if _, ok := normalized["total_account_equity"]; !ok {
		sum := func(v interface{}) float64 {
			switch t := v.(type) {
			case float64:
				return t
			case int:
				return float64(t)
			case int64:
				return float64(t)
			default:
				return 0
			}
		}
		total := sum(normalized["clear_cash"]) + sum(normalized["collateral_available"]) + sum(normalized["adhoc_margin"])
		if total > 0 {
			normalized["total_account_equity"] = total
		}
	}

	return []map[string]interface{}{normalized}, nil
}

// GetAvailableBalance returns the available balance for trading.
func (api *GrowwAPI) GetAvailableBalance(ctx context.Context) (float64, error) {
	wallets, err := api.GetFuturesWallets(ctx)
	if err != nil {
		return 0, err
	}

	if len(wallets) > 0 {
		if available, ok := wallets[0]["available_margin"].(float64); ok {
			return available, nil
		}
	}

	return 0, nil
}

// GetCrossMarginDetails returns cross margin account details.
func (api *GrowwAPI) GetCrossMarginDetails(ctx context.Context) (map[string]interface{}, error) {
	wallets, err := api.GetFuturesWallets(ctx)
	if err != nil {
		return nil, err
	}

	if len(wallets) > 0 {
		return wallets[0], nil
	}

	return make(map[string]interface{}), nil
}

// GrowwAPIAdapter wraps GrowwAPI to implement interfaces.ExchangeAPI.
// This adapter mirrors CoinDCXAPIAdapter: explicit delegates for interface-returning methods.
type GrowwAPIAdapter struct {
	*GrowwAPI
}

// NewGrowwAPIAdapter creates a new adapter that implements interfaces.ExchangeAPI.
func NewGrowwAPIAdapter(api *GrowwAPI) *GrowwAPIAdapter {
	return &GrowwAPIAdapter{GrowwAPI: api}
}

// GetKlines implements interfaces.MarketDataProvider (delegates to GrowwAPI.logger-backed implementation).
func (a *GrowwAPIAdapter) GetKlines(ctx context.Context, symbol, interval string, limit int, excludeDeveloping bool) (models.CandleSlice, error) {
	return a.GrowwAPI.GetKlines(ctx, symbol, interval, limit, excludeDeveloping)
}

// GetKlinesWithEndTime implements interfaces.MarketDataProvider.
func (a *GrowwAPIAdapter) GetKlinesWithEndTime(ctx context.Context, symbol, interval string, limit int, endTime int64) (models.CandleSlice, error) {
	return a.GrowwAPI.GetKlinesWithEndTime(ctx, symbol, interval, limit, endTime)
}

// GetTicker implements interfaces.MarketDataProvider.
func (a *GrowwAPIAdapter) GetTicker(ctx context.Context, symbol string) (interfaces.TickerResult, error) {
	return a.GrowwAPI.GetTicker(ctx, symbol)
}

// GetAllTickers implements interfaces.MarketDataProvider.
func (a *GrowwAPIAdapter) GetAllTickers(ctx context.Context) (map[string]float64, error) {
	return a.GrowwAPI.GetAllTickers(ctx)
}

// GetPricePrecision implements interfaces.MarketDataProvider.
func (a *GrowwAPIAdapter) GetPricePrecision(symbol string) int {
	return a.GrowwAPI.GetPricePrecision(symbol)
}

// PlaceOrder implements interfaces.TradingOperations.
func (a *GrowwAPIAdapter) PlaceOrder(
	ctx context.Context,
	symbol string,
	price float64,
	side string,
	orderType string,
	quantity float64,
	stopLoss float64,
	takeProfit float64,
	leverage int,
) (interfaces.OrderResult, error) {
	return a.GrowwAPI.PlaceOrder(ctx, symbol, price, side, orderType, quantity, stopLoss, takeProfit, leverage)
}

// GetFuturesOrders implements interfaces.TradingOperations.
func (a *GrowwAPIAdapter) GetFuturesOrders(ctx context.Context, status, side string, page, size int) ([]interfaces.FuturesOrder, error) {
	return a.GrowwAPI.GetFuturesOrders(ctx, status, side, page, size)
}

// CreatePositionTPSL implements interfaces.TradingOperations.
func (a *GrowwAPIAdapter) CreatePositionTPSL(ctx context.Context, positionID string, pair string, takeProfit, stopLoss float64) (*interfaces.TPSLResult, error) {
	return a.GrowwAPI.CreatePositionTPSL(ctx, positionID, pair, takeProfit, stopLoss)
}

// CancelFuturesOrder implements interfaces.TradingOperations.
func (a *GrowwAPIAdapter) CancelFuturesOrder(ctx context.Context, orderID string) error {
	return a.GrowwAPI.CancelFuturesOrder(ctx, orderID)
}

// ExitPosition implements interfaces.TradingOperations.
func (a *GrowwAPIAdapter) ExitPosition(ctx context.Context, positionID string) error {
	return a.GrowwAPI.ExitPosition(ctx, positionID)
}

// PartialClosePosition implements interfaces.TradingOperations.
func (a *GrowwAPIAdapter) PartialClosePosition(ctx context.Context, positionID, symbol, side string, quantity float64) error {
	return a.GrowwAPI.PartialClosePosition(ctx, positionID, symbol, side, quantity)
}

// GetOpenPositions implements interfaces.AccountOperations.
func (a *GrowwAPIAdapter) GetOpenPositions(ctx context.Context) ([]map[string]interface{}, error) {
	return a.GrowwAPI.GetOpenPositions(ctx)
}

// GetFuturesWallets implements interfaces.AccountOperations.
func (a *GrowwAPIAdapter) GetFuturesWallets(ctx context.Context) ([]map[string]interface{}, error) {
	return a.GrowwAPI.GetFuturesWallets(ctx)
}

// GetAvailableBalance implements interfaces.AccountOperations.
func (a *GrowwAPIAdapter) GetAvailableBalance(ctx context.Context) (float64, error) {
	return a.GrowwAPI.GetAvailableBalance(ctx)
}

// GetCrossMarginDetails implements interfaces.AccountOperations.
func (a *GrowwAPIAdapter) GetCrossMarginDetails(ctx context.Context) (map[string]interface{}, error) {
	return a.GrowwAPI.GetCrossMarginDetails(ctx)
}

// ConvertSymbolToPair implements interfaces.SymbolConverter.
func (a *GrowwAPIAdapter) ConvertSymbolToPair(symbol string) string {
	return a.GrowwAPI.ConvertSymbolToPair(symbol)
}

// ConvertPairToSymbol implements interfaces.SymbolConverter.
func (a *GrowwAPIAdapter) ConvertPairToSymbol(pair string) string {
	return a.GrowwAPI.ConvertPairToSymbol(pair)
}

// GetInstrumentData fetches instrument details for a symbol.
func (api *GrowwAPI) GetInstrumentData(ctx context.Context, symbol string) (*models.InstrumentDataWrapper, error) {
	// Return basic instrument data for Groww
	return &models.InstrumentDataWrapper{
		Instrument: models.InstrumentData{
			PriceIncrement:    0.05,
			QuantityIncrement: 1,
			MinQuantity:       1,
		},
		Symbol: symbol,
	}, nil
}
