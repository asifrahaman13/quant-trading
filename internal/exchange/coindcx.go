// Package exchange provides exchange API integrations.
package exchange

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/pkg/logger"
)

// Compile-time interface verification.
// This ensures CoinDCXAPI implements the ExchangeAPI interface.
var _ interfaces.ExchangeAPI = (*CoinDCXAPIAdapter)(nil)

// CoinDCXAPI is the CoinDCX API client.
type CoinDCXAPI struct {
	apiKey     string
	apiSecret  string
	baseURL    string
	logger     *logger.Logger
	useFutures bool
	client     *http.Client
	marketInfo *marketDetailsCache
}

// NewCoinDCXAPI creates a new CoinDCX API client.
func NewCoinDCXAPI(apiKey, apiSecret, baseURL string, log *logger.Logger, useFutures bool) *CoinDCXAPI {
	return &CoinDCXAPI{
		apiKey:     apiKey,
		apiSecret:  apiSecret,
		baseURL:    strings.TrimSuffix(baseURL, "/"),
		logger:     log,
		useFutures: useFutures,
		client: &http.Client{
			Timeout: 90 * time.Second,
		},
		marketInfo: newMarketDetailsCache(log),
	}
}

// ConvertSymbolToPair converts symbol format (e.g., 'BTCUSDT') to CoinDCX pair format.
// For futures: B-BTC_USDT, for spot: KC-BTC_USDT
func (api *CoinDCXAPI) ConvertSymbolToPair(symbol string) string {
	// If already in pair format, return as-is
	if strings.HasPrefix(symbol, "KC-") || strings.HasPrefix(symbol, "B-") || strings.HasPrefix(symbol, "I-") {
		return symbol
	}

	// For futures trading with USDT pairs
	if api.useFutures && strings.HasSuffix(symbol, "USDT") {
		base := strings.TrimSuffix(symbol, "USDT")
		return fmt.Sprintf("B-%s_USDT", base)
	}

	// For spot trading
	if strings.HasSuffix(symbol, "USDT") {
		base := strings.TrimSuffix(symbol, "USDT")
		return fmt.Sprintf("KC-%s_USDT", base)
	}

	return symbol
}

// ConvertPairToSymbol converts pair format back to symbol format.
func (api *CoinDCXAPI) ConvertPairToSymbol(pair string) string {
	// Remove prefix
	remaining := pair
	if strings.HasPrefix(pair, "B-") {
		remaining = pair[2:]
	} else if strings.HasPrefix(pair, "KC-") {
		remaining = pair[3:]
	} else if strings.HasPrefix(pair, "I-") {
		remaining = pair[2:]
	}

	// Replace "_USDT" with "USDT"
	if strings.HasSuffix(remaining, "_USDT") {
		return strings.TrimSuffix(remaining, "_USDT") + "USDT"
	}

	return remaining
}

// CandlestickResponse represents the API response for candlesticks.
type CandlestickResponse struct {
	Status string            `json:"s"`
	Data   []CandlestickData `json:"data"`
}

// CandlestickData represents a single candlestick from the API.
type CandlestickData struct {
	Time   int64   `json:"time"`
	Open   float64 `json:"open"`
	High   float64 `json:"high"`
	Low    float64 `json:"low"`
	Close  float64 `json:"close"`
	Volume float64 `json:"volume"`
}

func parseCandleTime(t int64) time.Time {
	// Python implementation treats candlesticks "time" as milliseconds:
	// pd.to_datetime(df["time"], unit="ms")
	//
	// CoinDCX sometimes returns ms; guard to support both.
	if t > 1_000_000_000_000 { // ~2001-09-09 in ms
		return time.UnixMilli(t)
	}
	return time.Unix(t, 0)
}

// GetKlines fetches historical kline/candlestick data.
// Uses public.coindcx.com/market_data/candlesticks endpoint.
func (api *CoinDCXAPI) GetKlines(ctx context.Context, symbol, interval string, limit int) (core.CandleSlice, error) {
	pair := api.ConvertSymbolToPair(symbol)

	// Convert interval to CoinDCX resolution format
	// CoinDCX candlestick endpoint accepts `resolution` as minutes (e.g. 60, 120, 240)
	// plus some string resolutions like 1D/1W.
	resolutionMap := map[string]string{
		"1m":  "1",
		"5m":  "5",
		"15m": "15",
		"30m": "30",
		"1h":  "60",
		"2h":  "120",
		"4h":  "240",
		"1d":  "1D",
		"1w":  "1W",
	}

	resolution, ok := resolutionMap[interval]
	if !ok {
		resolution = "1"
	}

	// Calculate time range
	endTime := time.Now().Unix()

	// Estimate start time based on interval and limit
	intervalMinutes := map[string]int{
		"1m":  1,
		"5m":  5,
		"15m": 15,
		"30m": 30,
		"1h":  60,
		"2h":  120,
		"4h":  240,
		"1d":  1440,
		"1w":  10080,
	}
	minutes := intervalMinutes[interval]
	if minutes == 0 {
		minutes = 1
	}
	startTime := endTime - int64(limit*minutes*60)

	// Build URL - use public.coindcx.com for candlesticks endpoint
	url := fmt.Sprintf("https://public.coindcx.com/market_data/candlesticks?pair=%s&from=%d&to=%d&resolution=%s&pcode=f",
		pair, startTime, endTime, resolution)

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := api.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("API returned status %d", resp.StatusCode)
	}

	var response CandlestickResponse
	if err := json.NewDecoder(resp.Body).Decode(&response); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}

	// Check response status
	if response.Status != "ok" {
		return nil, fmt.Errorf("API returned error status: %s", response.Status)
	}

	if len(response.Data) == 0 {
		return nil, fmt.Errorf("empty data in response")
	}

	// Convert to CandleSlice
	candles := make(core.CandleSlice, len(response.Data))
	for i, k := range response.Data {
		candles[i] = core.Candle{
			Timestamp: parseCandleTime(k.Time),
			Open:      k.Open,
			High:      k.High,
			Low:       k.Low,
			Close:     k.Close,
			Volume:    k.Volume,
		}
	}

	// Sort by timestamp (oldest first)
	sort.Slice(candles, func(i, j int) bool {
		return candles[i].Timestamp.Before(candles[j].Timestamp)
	})

	return candles, nil
}

// TickerData represents ticker information.
type TickerData struct {
	LastPrice float64 `json:"last_price"`
}

// GetLastPrice implements interfaces.TickerResult.
func (t *TickerData) GetLastPrice() float64 {
	return t.LastPrice
}

// GetTicker fetches the current ticker price for a symbol.
func (api *CoinDCXAPI) GetTicker(ctx context.Context, symbol string) (*TickerData, error) {
	// Match Python behavior:
	// - Uses /exchange/v1/derivatives/futures/data/trades?pair=B-... and takes latest trade price
	pair := api.ConvertSymbolToPair(symbol)

	url := fmt.Sprintf("%s/exchange/v1/derivatives/futures/data/trades?pair=%s", api.baseURL, pair)

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := api.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("trades API returned status %d", resp.StatusCode)
	}

	// Response is an array of recent trades; Python uses the LAST element.
	var trades []map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&trades); err != nil {
		return nil, fmt.Errorf("failed to parse trades response: %w", err)
	}
	if len(trades) == 0 {
		return nil, fmt.Errorf("empty trades response")
	}

	latest := trades[len(trades)-1]
	priceVal, ok := latest["price"]
	if !ok {
		return nil, fmt.Errorf("no price field in latest trade")
	}

	var price float64
	switch v := priceVal.(type) {
	case float64:
		price = v
	case string:
		p, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid price string %q: %w", v, err)
		}
		price = p
	default:
		return nil, fmt.Errorf("unexpected price type %T", priceVal)
	}

	if price <= 0 {
		return nil, fmt.Errorf("invalid price %f", price)
	}

	return &TickerData{LastPrice: price}, nil
}

// OrderResult represents the result of placing an order.
type OrderResult struct {
	OrderID  string      `json:"order_id"`
	Symbol   string      `json:"symbol"`
	Price    float64     `json:"price"`
	Quantity float64     `json:"quantity"`
	Side     string      `json:"side"`
	Status   string      `json:"status"`
	Raw      interface{} `json:"-"`
}

// GetOrderID implements interfaces.OrderResult.
func (o *OrderResult) GetOrderID() string { return o.OrderID }

// GetSymbol implements interfaces.OrderResult.
func (o *OrderResult) GetSymbol() string { return o.Symbol }

// GetPrice implements interfaces.OrderResult.
func (o *OrderResult) GetPrice() float64 { return o.Price }

// GetQuantity implements interfaces.OrderResult.
func (o *OrderResult) GetQuantity() float64 { return o.Quantity }

// GetSide implements interfaces.OrderResult.
func (o *OrderResult) GetSide() string { return o.Side }

// GetStatus implements interfaces.OrderResult.
func (o *OrderResult) GetStatus() string { return o.Status }

// GetRaw implements interfaces.OrderResult.
func (o *OrderResult) GetRaw() interface{} { return o.Raw }

// FuturesOrder represents a futures order returned by CoinDCX.
type FuturesOrder struct {
	ID        string                 `json:"id"`
	Pair      string                 `json:"pair"`
	Side      string                 `json:"side"`
	Status    string                 `json:"status"`
	OrderType string                 `json:"order_type"`
	CreatedAt time.Time              `json:"-"`
	UpdatedAt time.Time              `json:"-"`
	Raw       map[string]interface{} `json:"-"`
}

// GetID implements interfaces.FuturesOrder.
func (o FuturesOrder) GetID() string { return o.ID }

// GetPair implements interfaces.FuturesOrder.
func (o FuturesOrder) GetPair() string { return o.Pair }

// GetSide implements interfaces.FuturesOrder.
func (o FuturesOrder) GetSide() string { return o.Side }

// GetStatus implements interfaces.FuturesOrder.
func (o FuturesOrder) GetStatus() string { return o.Status }

// GetOrderType implements interfaces.FuturesOrder.
func (o FuturesOrder) GetOrderType() string { return o.OrderType }

// GetCreatedAt implements interfaces.FuturesOrder.
func (o FuturesOrder) GetCreatedAt() interface{} { return o.CreatedAt }

// GetUpdatedAt implements interfaces.FuturesOrder.
func (o FuturesOrder) GetUpdatedAt() interface{} { return o.UpdatedAt }

func parseMillisField(v interface{}) (time.Time, bool) {
	switch x := v.(type) {
	case float64:
		return time.UnixMilli(int64(x)), true
	case int64:
		return time.UnixMilli(x), true
	case int:
		return time.UnixMilli(int64(x)), true
	case string:
		if i, err := strconv.ParseInt(x, 10, 64); err == nil {
			// API uses ms epoch
			return time.UnixMilli(i), true
		}
	}
	return time.Time{}, false
}

// GetFuturesOrders fetches futures orders for a given status/side.
// Mirrors the Python snippet: POST /exchange/v1/derivatives/futures/orders
func (api *CoinDCXAPI) GetFuturesOrders(ctx context.Context, status, side string, page, size int) ([]FuturesOrder, error) {
	body := map[string]interface{}{
		"status":                     "open",
		"side":                       strings.ToLower(side),
		"page":                       strconv.Itoa(page),
		"size":                       strconv.Itoa(size),
		"margin_currency_short_name": []string{"USDT"},
	}
	if status != "" {
		body["status"] = status
	}
	resp, _, err := api.doAuthedJSON(ctx, "POST", "/exchange/v1/derivatives/futures/orders", body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		msg := strings.TrimSpace(string(bodyBytes))
		return nil, fmt.Errorf("get_orders status %d: %s", resp.StatusCode, msg)
	}

	var rawArr []map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&rawArr); err != nil {
		return nil, fmt.Errorf("parse get_orders response: %w", err)
	}

	out := make([]FuturesOrder, 0, len(rawArr))
	for _, r := range rawArr {
		o := FuturesOrder{
			Raw: r,
		}
		if id, ok := r["id"].(string); ok {
			o.ID = id
		}
		if pair, ok := r["pair"].(string); ok {
			o.Pair = pair
		}
		if s, ok := r["side"].(string); ok {
			o.Side = strings.ToLower(s)
		}
		if s, ok := r["status"].(string); ok {
			o.Status = strings.ToLower(s)
		}
		if s, ok := r["order_type"].(string); ok {
			o.OrderType = strings.ToLower(s)
		}
		if t, ok := parseMillisField(r["created_at"]); ok {
			o.CreatedAt = t
		}
		if t, ok := parseMillisField(r["updated_at"]); ok {
			o.UpdatedAt = t
		}
		out = append(out, o)
	}
	return out, nil
}

// CancelFuturesOrder cancels a futures order by id.
// Mirrors the Python snippet: POST /exchange/v1/derivatives/futures/orders/cancel
func (api *CoinDCXAPI) CancelFuturesOrder(ctx context.Context, id string) error {
	body := map[string]interface{}{
		"id": id,
	}
	resp, _, err := api.doAuthedJSON(ctx, "POST", "/exchange/v1/derivatives/futures/orders/cancel", body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		msg := strings.TrimSpace(string(bodyBytes))
		return fmt.Errorf("cancel_order status %d: %s", resp.StatusCode, msg)
	}
	return nil
}

// PlaceOrder places a new order on the exchange.
func (api *CoinDCXAPI) PlaceOrder(
	ctx context.Context,
	symbol string,
	price float64,
	side string,
	orderType string,
	quantity float64,
	stopLoss float64,
	takeProfit float64,
	leverage int,
) (*OrderResult, error) {
	// NOTE: For full parity with Python, this must call the authenticated
	// futures create order endpoint:
	// POST /exchange/v1/derivatives/futures/orders/create
	//
	// Python also performs symbol-specific rounding using markets_details.json.
	pair := api.ConvertSymbolToPair(symbol)

	// Best-effort step/precision rounding (matches Python strategy).
	// If markets_details can't be loaded, we proceed with raw values.
	if api.marketInfo != nil {
		if md, err := api.marketInfo.get(symbol); err == nil {
			qStep := md.Instrument.QuantityIncrement
			if qStep > 0 {
				oldQuantity := quantity
				quantity = roundToStep(quantity, qStep)
				api.logger.Info().
					Str("symbol", symbol).
					Float64("original_quantity", oldQuantity).
					Float64("rounded_quantity", quantity).
					Float64("quantity_step", qStep).
					Msg("Applied quantity rounding")
			}
			// Price precision based on price_increment
			pInc := md.Instrument.PriceIncrement
			if pInc > 0 {
				dec := decimalsFromIncrement(pInc)
				price = roundToDecimals(price, dec)
				stopLoss = roundToDecimals(stopLoss, dec)
				takeProfit = roundToDecimals(takeProfit, dec)
			}
		} else {
			api.logger.Warn().
				Str("symbol", symbol).
				Err(err).
				Msg("Failed to get market details for symbol - proceeding with raw values")
		}
	} else {
		api.logger.Warn().
			Str("symbol", symbol).
			Msg("Market info cache is nil - proceeding with raw values")
	}

	apiOrderType := ""
	switch strings.ToLower(orderType) {
	case "limit":
		apiOrderType = "limit_order"
	case "market":
		apiOrderType = "market_order"
	default:
		apiOrderType = strings.ToLower(orderType) + "_order"
	}

	orderObj := map[string]interface{}{
		"side":           strings.ToLower(side),
		"pair":           pair,
		"order_type":     apiOrderType,
		"total_quantity": quantity,
		"leverage":       leverage,
		"notification":   "no_notification",
		"hidden":         false,
		"post_only":      false,
	}

	// Python: With 1x leverage and USDT balance, specify USDT margin currency
	if leverage == 1 {
		orderObj["margin_currency_short_name"] = "USDT"
	}

	// LIMIT-only fields
	if apiOrderType == "limit_order" {
		// Python validates: quantity < 9500.0 for limit orders
		if quantity >= 9500.0 {
			return nil, fmt.Errorf("quantity %f exceeds max 9500.0 for limit orders", quantity)
		}
		if price <= 0 {
			return nil, fmt.Errorf("price is required for limit orders")
		}
		orderObj["price"] = strconv.FormatFloat(price, 'f', -1, 64)
		orderObj["stop_price"] = strconv.FormatFloat(price, 'f', -1, 64)
		orderObj["time_in_force"] = "good_till_cancel"
	}

	// TP/SL
	if stopLoss > 0 {
		orderObj["stop_loss_price"] = stopLoss
	}
	if takeProfit > 0 {
		orderObj["take_profit_price"] = takeProfit
	}

	body := map[string]interface{}{
		"order": orderObj,
	}

	resp, _, err := api.doAuthedJSON(ctx, "POST", "/exchange/v1/derivatives/futures/orders/create", body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		msg := strings.TrimSpace(string(bodyBytes))
		if len(msg) > 2000 {
			msg = msg[:2000] + "...(truncated)"
		}
		if msg == "" {
			return nil, fmt.Errorf("place_order status %d", resp.StatusCode)
		}
		return nil, fmt.Errorf("place_order status %d: %s", resp.StatusCode, msg)
	}

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read place_order response: %w", err)
	}

	// CoinDCX sometimes returns an object, sometimes an array.
	var raw interface{}
	if err := json.Unmarshal(bodyBytes, &raw); err != nil {
		return nil, fmt.Errorf("parse place_order response: %w", err)
	}

	// Best-effort extraction of order id.
	orderID := ""
	switch v := raw.(type) {
	case map[string]interface{}:
		if id, ok := v["id"]; ok {
			orderID = fmt.Sprintf("%v", id)
		}
	case []interface{}:
		if len(v) > 0 {
			if first, ok := v[0].(map[string]interface{}); ok {
				if id, ok := first["id"]; ok {
					orderID = fmt.Sprintf("%v", id)
				}
			}
		}
	}

	// We return a minimal result; caller will store Raw to Redis (like Python).
	return &OrderResult{
		OrderID:  orderID,
		Symbol:   symbol,
		Price:    price,
		Quantity: quantity,
		Side:     side,
		Status:   "ok",
		Raw:      raw,
	}, nil
}

// GetOpenPositions returns all open positions.
func (api *CoinDCXAPI) GetOpenPositions(ctx context.Context) ([]map[string]interface{}, error) {
	// Mirrors Python get_open_positions():
	// POST /exchange/v1/derivatives/futures/positions with authenticated JSON body.
	body := map[string]interface{}{
		"margin_currency_short_name": []string{"USDT"},
	}

	resp, _, err := api.doAuthedJSON(ctx, "POST", "/exchange/v1/derivatives/futures/positions", body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("positions status %d", resp.StatusCode)
	}

	var out []map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("parse positions response: %w", err)
	}
	return out, nil
}

// CreatePositionTPSL creates or updates take profit and stop loss for an existing position.
// Uses the /exchange/v1/derivatives/futures/positions/create_tpsl endpoint.
// Only market orders are supported (take_profit_market, stop_market).
// pair: The trading pair (e.g., "B-PENGU_USDT" or "PENGUUSDT") for price precision lookup.
func (api *CoinDCXAPI) CreatePositionTPSL(ctx context.Context, positionID string, pair string, takeProfit, stopLoss float64) (*interfaces.TPSLResult, error) {
	if positionID == "" {
		return nil, fmt.Errorf("position ID is required")
	}

	// Apply price precision from market details (same as PlaceOrder)
	if pair != "" && api.marketInfo != nil {
		if md, err := api.marketInfo.get(pair); err == nil {
			pInc := md.Instrument.PriceIncrement
			if pInc > 0 {
				dec := decimalsFromIncrement(pInc)
				takeProfit = roundToDecimals(takeProfit, dec)
				stopLoss = roundToDecimals(stopLoss, dec)
				api.logger.Debug().
					Str("pair", pair).
					Float64("price_increment", pInc).
					Int("decimals", dec).
					Float64("rounded_tp", takeProfit).
					Float64("rounded_sl", stopLoss).
					Msg("Applied price precision from market details")
			}
		} else {
			api.logger.Warn().
				Str("pair", pair).
				Err(err).
				Msg("Could not get market details for pair - proceeding with raw values")
		}
	}

	body := map[string]interface{}{
		"timestamp": time.Now().UnixMilli(),
		"id":        positionID,
	}

	// Add take profit if specified
	if takeProfit > 0 {
		body["take_profit"] = map[string]interface{}{
			"stop_price": strconv.FormatFloat(takeProfit, 'f', -1, 64),
			"order_type": "take_profit_market",
		}
	}

	// Add stop loss if specified
	if stopLoss > 0 {
		body["stop_loss"] = map[string]interface{}{
			"stop_price": strconv.FormatFloat(stopLoss, 'f', -1, 64),
			"order_type": "stop_market",
		}
	}

	api.logger.Debug().
		Str("position_id", positionID).
		Str("pair", pair).
		Float64("take_profit", takeProfit).
		Float64("stop_loss", stopLoss).
		Msg("Creating position TP/SL")

	resp, _, err := api.doAuthedJSON(ctx, "POST", "/exchange/v1/derivatives/futures/positions/create_tpsl", body)
	if err != nil {
		return nil, fmt.Errorf("create_tpsl request failed: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read create_tpsl response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(string(bodyBytes))
		if len(msg) > 500 {
			msg = msg[:500] + "...(truncated)"
		}
		return nil, fmt.Errorf("create_tpsl status %d: %s", resp.StatusCode, msg)
	}

	// Parse the response
	var rawResp map[string]interface{}
	if err := json.Unmarshal(bodyBytes, &rawResp); err != nil {
		return nil, fmt.Errorf("parse create_tpsl response: %w", err)
	}

	result := &interfaces.TPSLResult{}

	// Parse take_profit response
	if tpData, ok := rawResp["take_profit"].(map[string]interface{}); ok {
		tpResult := &interfaces.TPSLOrderResult{Raw: tpData}

		// Check if it's an error response
		if success, ok := tpData["success"].(bool); ok && !success {
			tpResult.Success = false
			if errMsg, ok := tpData["error"].(string); ok {
				tpResult.Error = errMsg
			}
		} else {
			// Successful creation
			tpResult.Success = true
			if id, ok := tpData["id"].(string); ok {
				tpResult.ID = id
			}
			if pair, ok := tpData["pair"].(string); ok {
				tpResult.Pair = pair
			}
			if side, ok := tpData["side"].(string); ok {
				tpResult.Side = side
			}
			if status, ok := tpData["status"].(string); ok {
				tpResult.Status = status
			}
			if orderType, ok := tpData["order_type"].(string); ok {
				tpResult.OrderType = orderType
			}
			if price, ok := tpData["price"].(float64); ok {
				tpResult.Price = price
			}
			if stopPrice, ok := tpData["stop_price"].(float64); ok {
				tpResult.StopPrice = stopPrice
			}
		}
		result.TakeProfit = tpResult
	}

	// Parse stop_loss response
	if slData, ok := rawResp["stop_loss"].(map[string]interface{}); ok {
		slResult := &interfaces.TPSLOrderResult{Raw: slData}

		// Check if it's an error response
		if success, ok := slData["success"].(bool); ok && !success {
			slResult.Success = false
			if errMsg, ok := slData["error"].(string); ok {
				slResult.Error = errMsg
			}
		} else {
			// Successful creation
			slResult.Success = true
			if id, ok := slData["id"].(string); ok {
				slResult.ID = id
			}
			if pair, ok := slData["pair"].(string); ok {
				slResult.Pair = pair
			}
			if side, ok := slData["side"].(string); ok {
				slResult.Side = side
			}
			if status, ok := slData["status"].(string); ok {
				slResult.Status = status
			}
			if orderType, ok := slData["order_type"].(string); ok {
				slResult.OrderType = orderType
			}
			if price, ok := slData["price"].(float64); ok {
				slResult.Price = price
			}
			if stopPrice, ok := slData["stop_price"].(float64); ok {
				slResult.StopPrice = stopPrice
			}
		}
		result.StopLoss = slResult
	}

	api.logger.Info().
		Str("position_id", positionID).
		Interface("result", result).
		Msg("TP/SL created")

	return result, nil
}

// GetFuturesWallets retrieves futures wallet balances
func (api *CoinDCXAPI) GetFuturesWallets(ctx context.Context) ([]map[string]interface{}, error) {
	body := map[string]interface{}{
		"timestamp": time.Now().UnixMilli(),
		"stage":     "all",
		"page":      "1",
		"size":      "10",
	}

	resp, _, err := api.doAuthedJSON(ctx, "GET", "/exchange/v1/derivatives/futures/wallets", body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("wallets status %d", resp.StatusCode)
	}

	var out []map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("parse wallets response: %w", err)
	}
	return out, nil
}

// instrumentResponse wraps the API response which nests data under "instrument" key.
type instrumentResponse struct {
	Instrument models.InstrumentData `json:"instrument"`
}

// GetInstrumentData fetches market instrument details for a symbol.
// This is a public endpoint that doesn't require authentication.
func (api *CoinDCXAPI) GetInstrumentData(ctx context.Context, symbol string) (*models.InstrumentDataWrapper, error) {
	pair := api.ConvertSymbolToPair(symbol)
	url := fmt.Sprintf("%s/exchange/v1/derivatives/futures/data/instrument?pair=%s&margin_currency_short_name=USDT",
		api.baseURL, pair)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	resp, err := api.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("execute request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("instrument data status %d", resp.StatusCode)
	}

	var wrapper instrumentResponse
	if err := json.NewDecoder(resp.Body).Decode(&wrapper); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	return &models.InstrumentDataWrapper{
		Instrument: wrapper.Instrument,
		Symbol:     symbol,
	}, nil
}

// CoinDCXAPIAdapter wraps CoinDCXAPI to implement interfaces.ExchangeAPI.
// This adapter converts concrete types to interface types for abstraction.
type CoinDCXAPIAdapter struct {
	*CoinDCXAPI
}

// NewCoinDCXAPIAdapter creates a new adapter that implements interfaces.ExchangeAPI.
func NewCoinDCXAPIAdapter(api *CoinDCXAPI) *CoinDCXAPIAdapter {
	return &CoinDCXAPIAdapter{CoinDCXAPI: api}
}

// GetTicker implements interfaces.MarketDataProvider.
func (a *CoinDCXAPIAdapter) GetTicker(ctx context.Context, symbol string) (interfaces.TickerResult, error) {
	return a.CoinDCXAPI.GetTicker(ctx, symbol)
}

// PlaceOrder implements interfaces.TradingOperations.
func (a *CoinDCXAPIAdapter) PlaceOrder(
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
	return a.CoinDCXAPI.PlaceOrder(ctx, symbol, price, side, orderType, quantity, stopLoss, takeProfit, leverage)
}

// GetFuturesOrders implements interfaces.TradingOperations.
func (a *CoinDCXAPIAdapter) GetFuturesOrders(ctx context.Context, status, side string, page, size int) ([]interfaces.FuturesOrder, error) {
	orders, err := a.CoinDCXAPI.GetFuturesOrders(ctx, status, side, page, size)
	if err != nil {
		return nil, err
	}

	// Convert to interface slice
	result := make([]interfaces.FuturesOrder, len(orders))
	for i, o := range orders {
		result[i] = o
	}
	return result, nil
}

// CreatePositionTPSL implements interfaces.TradingOperations.
func (a *CoinDCXAPIAdapter) CreatePositionTPSL(ctx context.Context, positionID string, pair string, takeProfit, stopLoss float64) (*interfaces.TPSLResult, error) {
	return a.CoinDCXAPI.CreatePositionTPSL(ctx, positionID, pair, takeProfit, stopLoss)
}
