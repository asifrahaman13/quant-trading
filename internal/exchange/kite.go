// Package exchange — Zerodha Kite Connect (futures: NFO / MCX FUT).
package exchange

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
)

// Compile-time interface verification.
var _ interfaces.ExchangeAPI = (*KiteAPIAdapter)(nil)

const (
	kiteAPIVersion     = "3"
	defaultKiteBaseURL = "https://api.kite.trade"
)

type kiteInstrument struct {
	Token         int64
	Exchange      string
	Tradingsymbol string
	LotSize       int
	TickSize      float64
	InstrumentTyp string
}

// KiteAPI is a Kite Connect v3 client focused on listed F&O futures (NRML/MIS).
// Auth: api_key + access_token on each request. Refresh access_token daily via Zerodha login flow.
type KiteAPI struct {
	apiKey      string
	accessToken string
	baseURL     string
	logger      *logger.Logger
	useFutures  bool
	client      *http.Client
	trackedSyms []string
	product     string // NRML or MIS

	instrumentMu   sync.RWMutex
	instrumentsByS map[string]*kiteInstrument // upper(tradingsymbol) -> row
}

// NewKiteAPIWithConfig builds a Kite client. accessToken is the session token from /session/token.
// Set env ZERODHA_FNO_PRODUCT=MIS for intraday product (default NRML).
func NewKiteAPIWithConfig(apiKey, accessToken, baseURL string, log *logger.Logger, useFutures bool, httpCfg HTTPClientConfig, trackedSymbols []string) *KiteAPI {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultKiteBaseURL
	}
	transport := &http.Transport{
		MaxIdleConns:        httpCfg.MaxIdleConns,
		MaxIdleConnsPerHost: httpCfg.MaxIdleConnsPerHost,
		MaxConnsPerHost:     httpCfg.MaxConnsPerHost,
		IdleConnTimeout:     time.Duration(httpCfg.IdleConnTimeoutSecs) * time.Second,
		DisableCompression:  false,
	}
	prod := "NRML"
	if strings.TrimSpace(strings.ToUpper(os.Getenv("ZERODHA_FNO_PRODUCT"))) == "MIS" {
		prod = "MIS"
	}
	return &KiteAPI{
		apiKey:         strings.TrimSpace(apiKey),
		accessToken:    strings.TrimSpace(accessToken),
		baseURL:        strings.TrimSuffix(baseURL, "/"),
		logger:         log,
		useFutures:     useFutures,
		client:         &http.Client{Timeout: time.Duration(httpCfg.RequestTimeoutSecs) * time.Second, Transport: transport},
		trackedSyms:    append([]string(nil), trackedSymbols...),
		product:        prod,
		instrumentsByS: make(map[string]*kiteInstrument),
	}
}

func (k *KiteAPI) authHeader() string {
	return "token " + k.apiKey + ":" + k.accessToken
}

func (k *KiteAPI) doRequest(ctx context.Context, method, path string, body url.Values, bodyJSON []byte) (*http.Response, error) {
	var rdr io.Reader
	if bodyJSON != nil {
		rdr = bytes.NewReader(bodyJSON)
	} else if body != nil {
		rdr = strings.NewReader(body.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, k.baseURL+path, rdr)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Kite-Version", kiteAPIVersion)
	req.Header.Set("Authorization", k.authHeader())
	if bodyJSON != nil {
		req.Header.Set("Content-Type", "application/json")
	} else if body != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	return k.client.Do(req)
}

func (k *KiteAPI) parseKiteError(body []byte) string {
	var er struct {
		Message string `json:"message"`
		Status  string `json:"status"`
		Type    string `json:"error_type"`
	}
	if json.Unmarshal(body, &er) == nil {
		if er.Message != "" {
			return er.Message
		}
	}
	return string(body)
}

// refreshInstruments downloads and parses /instruments (gzip CSV).
func (k *KiteAPI) refreshInstruments(ctx context.Context) error {
	resp, err := k.doRequest(ctx, http.MethodGet, "/instruments", nil, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("kite instruments: status %d: %s", resp.StatusCode, k.parseKiteError(raw))
	}
	if len(raw) >= 2 && raw[0] == 0x1f && raw[1] == 0x8b {
		gz, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return fmt.Errorf("kite instruments gzip: %w", err)
		}
		unz, err := io.ReadAll(gz)
		gz.Close()
		if err != nil {
			return err
		}
		raw = unz
	}
	cr := csv.NewReader(bytes.NewReader(raw))
	cr.FieldsPerRecord = -1

	records, err := cr.ReadAll()
	if err != nil {
		return fmt.Errorf("kite instruments csv: %w", err)
	}
	if len(records) < 2 {
		return fmt.Errorf("kite instruments: empty csv")
	}
	header := records[0]
	col := func(name string) int {
		for i, h := range header {
			if strings.TrimSpace(h) == name {
				return i
			}
		}
		return -1
	}
	iTok := col("instrument_token")
	iSym := col("tradingsymbol")
	iTick := col("tick_size")
	iLot := col("lot_size")
	iTyp := col("instrument_type")
	iExch := col("exchange")
	if iTok < 0 || iSym < 0 || iExch < 0 || iTyp < 0 {
		return fmt.Errorf("kite instruments: missing columns")
	}

	newMap := make(map[string]*kiteInstrument)
	for _, row := range records[1:] {
		if len(row) <= iTok {
			continue
		}
		typ := strings.TrimSpace(row[iTyp])
		if typ != "FUT" {
			continue
		}
		exch := strings.TrimSpace(row[iExch])
		if exch != "NFO" && exch != "MCX" {
			continue
		}
		tok, err := strconv.ParseInt(strings.TrimSpace(row[iTok]), 10, 64)
		if err != nil {
			continue
		}
		sym := strings.TrimSpace(row[iSym])
		if sym == "" {
			continue
		}
		lot := 1
		if iLot >= 0 && iLot < len(row) {
			if l, err := strconv.Atoi(strings.TrimSpace(row[iLot])); err == nil && l > 0 {
				lot = l
			}
		}
		tick := 0.05
		if iTick >= 0 && iTick < len(row) {
			if t, err := strconv.ParseFloat(strings.TrimSpace(row[iTick]), 64); err == nil && t > 0 {
				tick = t
			}
		}
		ins := &kiteInstrument{
			Token:         tok,
			Exchange:      exch,
			Tradingsymbol: sym,
			LotSize:       lot,
			TickSize:      tick,
			InstrumentTyp: typ,
		}
		key := strings.ToUpper(sym)
		if prev, ok := newMap[key]; ok {
			if prev.Exchange == "NFO" {
				continue
			}
			if ins.Exchange == "NFO" {
				newMap[key] = ins
			}
			continue
		}
		newMap[key] = ins
	}

	k.instrumentMu.Lock()
	k.instrumentsByS = newMap
	k.instrumentMu.Unlock()
	return nil
}

func (k *KiteAPI) lookupFutures(ctx context.Context, tradingsymbol string) (*kiteInstrument, error) {
	if !k.useFutures {
		return nil, fmt.Errorf("kite: futures disabled for this instance")
	}
	key := strings.ToUpper(strings.TrimSpace(tradingsymbol))
	k.instrumentMu.RLock()
	ins, ok := k.instrumentsByS[key]
	k.instrumentMu.RUnlock()
	if ok && ins != nil {
		return ins, nil
	}
	if err := k.refreshInstruments(ctx); err != nil {
		return nil, err
	}
	k.instrumentMu.RLock()
	ins, ok = k.instrumentsByS[key]
	k.instrumentMu.RUnlock()
	if !ok || ins == nil {
		return nil, fmt.Errorf("kite: unknown FUT tradingsymbol %q (refresh instruments master)", tradingsymbol)
	}
	return ins, nil
}

func kiteQuoteKey(exchange, tradingsymbol string) string {
	return exchange + ":" + tradingsymbol
}

// kiteInterval maps app interval to Kite :interval path and optional aggregation of 60m bars.
func kiteInterval(interval string) (path string, from60Agg int, err error) {
	switch strings.ToLower(strings.TrimSpace(interval)) {
	case "1m":
		return "minute", 1, nil
	case "3m":
		return "3minute", 1, nil
	case "5m":
		return "5minute", 1, nil
	case "10m":
		return "10minute", 1, nil
	case "15m":
		return "15minute", 1, nil
	case "30m":
		return "30minute", 1, nil
	case "1h", "60m":
		return "60minute", 1, nil
	case "4h":
		return "60minute", 4, nil
	case "1d", "1day", "day":
		return "day", 1, nil
	default:
		return "", 0, fmt.Errorf("kite: unsupported interval %q", interval)
	}
}

func istLocation() *time.Location {
	loc, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		return time.FixedZone("IST", 19800)
	}
	return loc
}

func (k *KiteAPI) fetchHistorical(
	ctx context.Context,
	token int64,
	kitePath string,
	from, to time.Time,
) ([][]interface{}, error) {
	fromS := from.In(istLocation()).Format("2006-01-02 15:04:05")
	toS := to.In(istLocation()).Format("2006-01-02 15:04:05")
	q := url.Values{}
	q.Set("from", fromS)
	q.Set("to", toS)
	path := fmt.Sprintf("/instruments/historical/%d/%s?%s", token, kitePath, q.Encode())
	resp, err := k.doRequest(ctx, http.MethodGet, path, nil, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("kite historical: %d: %s", resp.StatusCode, k.parseKiteError(body))
	}
	var wrap struct {
		Status string `json:"status"`
		Data   struct {
			Candles [][]interface{} `json:"candles"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &wrap); err != nil {
		return nil, fmt.Errorf("kite historical json: %w", err)
	}
	if wrap.Status != "success" {
		return nil, fmt.Errorf("kite historical: %s", string(body))
	}
	return wrap.Data.Candles, nil
}

func parseKiteCandleRow(row []interface{}) (models.Candle, error) {
	if len(row) < 6 {
		return models.Candle{}, fmt.Errorf("short row")
	}
	tsStr, ok := row[0].(string)
	if !ok {
		return models.Candle{}, fmt.Errorf("time type")
	}
	t, err := time.Parse(time.RFC3339, tsStr)
	if err != nil {
		t, err = time.ParseInLocation("2006-01-02T15:04:05-0700", tsStr, istLocation())
		if err != nil {
			return models.Candle{}, err
		}
	}
	f := func(i int) float64 {
		v := row[i]
		switch x := v.(type) {
		case float64:
			return x
		case json.Number:
			y, _ := x.Float64()
			return y
		case string:
			y, _ := strconv.ParseFloat(x, 64)
			return y
		default:
			return 0
		}
	}
	vol := f(5)
	return models.Candle{
		Timestamp: t,
		Open:      f(1),
		High:      f(2),
		Low:       f(3),
		Close:     f(4),
		Volume:    vol,
	}, nil
}

func aggregateCandles(in []models.Candle, factor int) []models.Candle {
	if factor <= 1 || len(in) == 0 {
		return in
	}
	var out []models.Candle
	for i := 0; i < len(in); i += factor {
		end := i + factor
		if end > len(in) {
			break
		}
		chunk := in[i:end]
		c := models.Candle{
			Timestamp: chunk[0].Timestamp,
			Open:      chunk[0].Open,
			High:      chunk[0].High,
			Low:       chunk[0].Low,
			Close:     chunk[len(chunk)-1].Close,
			Volume:    0,
		}
		for _, x := range chunk {
			if x.High > c.High {
				c.High = x.High
			}
			if x.Low < c.Low {
				c.Low = x.Low
			}
			c.Volume += x.Volume
		}
		out = append(out, c)
	}
	return out
}

func (k *KiteAPI) GetKlines(ctx context.Context, symbol, interval string, limit int, excludeDeveloping bool) (models.CandleSlice, error) {
	if limit <= 0 {
		limit = 120
	}
	ins, err := k.lookupFutures(ctx, symbol)
	if err != nil {
		return nil, err
	}
	kPath, agg, err := kiteInterval(interval)
	if err != nil {
		return nil, err
	}
	ist := istLocation()
	now := time.Now().In(ist)
	mult := agg
	if mult < 1 {
		mult = 1
	}
	var step time.Duration
	switch kPath {
	case "minute":
		step = time.Duration(limit*mult+5) * time.Minute
	case "3minute":
		step = time.Duration((limit*mult+5)*3) * time.Minute
	case "5minute":
		step = time.Duration((limit*mult+5)*5) * time.Minute
	case "10minute":
		step = time.Duration((limit*mult+5)*10) * time.Minute
	case "15minute":
		step = time.Duration((limit*mult+5)*15) * time.Minute
	case "30minute":
		step = time.Duration((limit*mult+5)*30) * time.Minute
	case "60minute":
		step = time.Duration((limit*mult+10)*60) * time.Minute
	case "day":
		step = time.Duration((limit*mult)+10) * 24 * time.Hour
	default:
		step = 7 * 24 * time.Hour
	}
	from := now.Add(-step)
	rawRows, err := k.fetchHistorical(ctx, ins.Token, kPath, from, now)
	if err != nil {
		return nil, err
	}
	var candles models.CandleSlice
	for _, row := range rawRows {
		c, err := parseKiteCandleRow(row)
		if err != nil {
			continue
		}
		candles = append(candles, c)
	}
	if agg > 1 {
		candles = aggregateCandles(candles, agg)
	}
	sort.Slice(candles, func(i, j int) bool { return candles[i].Timestamp.Before(candles[j].Timestamp) })
	if len(candles) > limit {
		candles = candles[len(candles)-limit:]
	}
	if excludeDeveloping && len(candles) > 0 {
		candles = candles[:len(candles)-1]
	}
	return candles, nil
}

// GetKlinesWithEndTime fetches candles ending at endTime (unix seconds).
func (k *KiteAPI) GetKlinesWithEndTime(ctx context.Context, symbol, interval string, limit int, endTime int64) (models.CandleSlice, error) {
	if limit <= 0 {
		limit = 120
	}
	ins, err := k.lookupFutures(ctx, symbol)
	if err != nil {
		return nil, err
	}
	kPath, agg, err := kiteInterval(interval)
	if err != nil {
		return nil, err
	}
	ist := istLocation()
	end := time.Unix(endTime, 0).In(ist)
	mult := agg
	if mult < 1 {
		mult = 1
	}
	var step time.Duration
	switch kPath {
	case "minute":
		step = time.Duration(limit*mult+5) * time.Minute
	case "3minute":
		step = time.Duration((limit*mult+5)*3) * time.Minute
	case "5minute":
		step = time.Duration((limit*mult+5)*5) * time.Minute
	case "10minute":
		step = time.Duration((limit*mult+5)*10) * time.Minute
	case "15minute":
		step = time.Duration((limit*mult+5)*15) * time.Minute
	case "30minute":
		step = time.Duration((limit*mult+5)*30) * time.Minute
	case "60minute":
		step = time.Duration((limit*mult+10)*60) * time.Minute
	case "day":
		step = time.Duration((limit*mult)+10) * 24 * time.Hour
	default:
		step = 7 * 24 * time.Hour
	}
	from := end.Add(-step)
	rawRows, err := k.fetchHistorical(ctx, ins.Token, kPath, from, end)
	if err != nil {
		return nil, err
	}
	var candles models.CandleSlice
	for _, row := range rawRows {
		c, err := parseKiteCandleRow(row)
		if err != nil {
			continue
		}
		candles = append(candles, c)
	}
	if agg > 1 {
		candles = aggregateCandles(candles, agg)
	}
	sort.Slice(candles, func(i, j int) bool { return candles[i].Timestamp.Before(candles[j].Timestamp) })
	if len(candles) > limit {
		candles = candles[len(candles)-limit:]
	}
	return candles, nil
}

// KiteTickerResult implements interfaces.TickerResult.
type KiteTickerResult struct{ Price float64 }

func (t *KiteTickerResult) GetLastPrice() float64 { return t.Price }

func (k *KiteAPI) GetTicker(ctx context.Context, symbol string) (interfaces.TickerResult, error) {
	ins, err := k.lookupFutures(ctx, symbol)
	if err != nil {
		return nil, err
	}
	qk := kiteQuoteKey(ins.Exchange, ins.Tradingsymbol)
	path := "/quote/ltp?i=" + url.QueryEscape(qk)
	resp, err := k.doRequest(ctx, http.MethodGet, path, nil, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("kite ltp: %d: %s", resp.StatusCode, k.parseKiteError(body))
	}
	var wrap struct {
		Status string `json:"status"`
		Data   map[string]struct {
			LastPrice float64 `json:"last_price"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &wrap); err != nil {
		return nil, err
	}
	if node, ok := wrap.Data[qk]; ok {
		return &KiteTickerResult{Price: node.LastPrice}, nil
	}
	return nil, fmt.Errorf("kite ltp: missing %s", qk)
}

func (k *KiteAPI) GetAllTickers(ctx context.Context) (map[string]float64, error) {
	if len(k.trackedSyms) == 0 {
		return map[string]float64{}, nil
	}
	out := make(map[string]float64)
	const batch = 80
	for i := 0; i < len(k.trackedSyms); i += batch {
		j := i + batch
		if j > len(k.trackedSyms) {
			j = len(k.trackedSyms)
		}
		var sb strings.Builder
		for _, sym := range k.trackedSyms[i:j] {
			ins, err := k.lookupFutures(ctx, sym)
			if err != nil {
				continue
			}
			if sb.Len() > 0 {
				sb.WriteByte('&')
			}
			sb.WriteString("i=")
			sb.WriteString(url.QueryEscape(kiteQuoteKey(ins.Exchange, ins.Tradingsymbol)))
		}
		if sb.Len() == 0 {
			continue
		}
		path := "/quote/ltp?" + sb.String()
		resp, err := k.doRequest(ctx, http.MethodGet, path, nil, nil)
		if err != nil {
			return out, err
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			continue
		}
		var wrap struct {
			Data map[string]struct {
				LastPrice float64 `json:"last_price"`
			} `json:"data"`
		}
		if json.Unmarshal(body, &wrap) != nil {
			continue
		}
		for _, sym := range k.trackedSyms[i:j] {
			ins, err := k.lookupFutures(ctx, sym)
			if err != nil {
				continue
			}
			qk := kiteQuoteKey(ins.Exchange, ins.Tradingsymbol)
			if node, ok := wrap.Data[qk]; ok {
				out[strings.ToUpper(sym)] = node.LastPrice
			}
		}
	}
	return out, nil
}

func (k *KiteAPI) GetPricePrecision(symbol string) int {
	key := strings.ToUpper(strings.TrimSpace(symbol))
	k.instrumentMu.RLock()
	ins := k.instrumentsByS[key]
	k.instrumentMu.RUnlock()
	if ins == nil || ins.TickSize <= 0 {
		return 2
	}
	return decimalsFromIncrement(ins.TickSize)
}

func (k *KiteAPI) ConvertSymbolToPair(symbol string) string { return strings.TrimSpace(symbol) }
func (k *KiteAPI) ConvertPairToSymbol(pair string) string   { return strings.TrimSpace(pair) }

func (k *KiteAPI) orderQuantityUnits(lotSize int, lots float64) int {
	if lotSize <= 0 {
		lotSize = 1
	}
	nLots := int(math.Max(1, math.Round(lots)))
	return nLots * lotSize
}

func (k *KiteAPI) PlaceOrder(
	ctx context.Context,
	symbol string,
	price float64,
	side string,
	orderType string,
	quantity float64,
	_, _ float64,
	_ int,
) (interfaces.OrderResult, error) {
	ins, err := k.lookupFutures(ctx, symbol)
	if err != nil {
		return nil, err
	}
	tx := strings.ToUpper(side)
	if tx == "BUY" || tx == "LONG" {
		tx = "BUY"
	} else {
		tx = "SELL"
	}
	ot := strings.ToUpper(orderType)
	if ot != "LIMIT" {
		ot = "MARKET"
	}
	qty := k.orderQuantityUnits(ins.LotSize, quantity)
	form := url.Values{}
	form.Set("exchange", ins.Exchange)
	form.Set("tradingsymbol", ins.Tradingsymbol)
	form.Set("transaction_type", tx)
	form.Set("order_type", ot)
	form.Set("quantity", strconv.Itoa(qty))
	form.Set("product", k.product)
	form.Set("validity", "DAY")
	if ot == "LIMIT" && price > 0 {
		form.Set("price", strconv.FormatFloat(price, 'f', -1, 64))
	}
	resp, err := k.doRequest(ctx, http.MethodPost, "/orders/regular", form, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("order failed with status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var wrap struct {
		Status string `json:"status"`
		Data   struct {
			OrderID string `json:"order_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &wrap); err != nil {
		return nil, err
	}
	if wrap.Status != "success" {
		return nil, fmt.Errorf("kite order: %s", string(body))
	}
	return &kiteOrderResult{
		OrderID: wrap.Data.OrderID, Symbol: symbol, Price: price, Quantity: float64(qty), Side: strings.ToLower(side), Status: "OPEN", Raw: wrap,
	}, nil
}

type kiteOrderResult struct {
	OrderID, Symbol, Side, Status string
	Price, Quantity               float64
	Raw                           interface{}
}

func (o *kiteOrderResult) GetOrderID() string   { return o.OrderID }
func (o *kiteOrderResult) GetSymbol() string    { return o.Symbol }
func (o *kiteOrderResult) GetPrice() float64    { return o.Price }
func (o *kiteOrderResult) GetQuantity() float64 { return o.Quantity }
func (o *kiteOrderResult) GetSide() string      { return o.Side }
func (o *kiteOrderResult) GetStatus() string    { return o.Status }
func (o *kiteOrderResult) GetRaw() interface{}  { return o.Raw }
func (k *KiteAPI) CreatePositionTPSL(ctx context.Context, _, _ string, _, _ float64) (*interfaces.TPSLResult, error) {
	return &interfaces.TPSLResult{}, nil
}

type kiteFuturesOrder struct{ raw map[string]interface{} }

func (o *kiteFuturesOrder) GetID() string {
	if v, ok := o.raw["order_id"].(string); ok {
		return v
	}
	return ""
}
func (o *kiteFuturesOrder) GetPair() string {
	if v, ok := o.raw["tradingsymbol"].(string); ok {
		return v
	}
	return ""
}
func (o *kiteFuturesOrder) GetSide() string {
	if v, ok := o.raw["transaction_type"].(string); ok {
		return strings.ToLower(v)
	}
	return ""
}
func (o *kiteFuturesOrder) GetStatus() string {
	if v, ok := o.raw["status"].(string); ok {
		return v
	}
	return ""
}
func (o *kiteFuturesOrder) GetOrderType() string {
	if v, ok := o.raw["order_type"].(string); ok {
		return v
	}
	return ""
}
func (o *kiteFuturesOrder) GetCreatedAt() interface{} { return o.raw["order_timestamp"] }
func (o *kiteFuturesOrder) GetUpdatedAt() interface{} { return o.raw["exchange_update_timestamp"] }
func (o *kiteFuturesOrder) GetRaw() map[string]interface{} {
	return o.raw
}

func (k *KiteAPI) GetFuturesOrders(ctx context.Context, _, _ string, _, _ int) ([]interfaces.FuturesOrder, error) {
	resp, err := k.doRequest(ctx, http.MethodGet, "/orders", nil, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("kite orders: %d: %s", resp.StatusCode, k.parseKiteError(body))
	}
	var wrap struct {
		Status string                   `json:"status"`
		Data   []map[string]interface{} `json:"data"`
	}
	if err := json.Unmarshal(body, &wrap); err != nil {
		return nil, err
	}
	out := make([]interfaces.FuturesOrder, 0, len(wrap.Data))
	for _, row := range wrap.Data {
		out = append(out, &kiteFuturesOrder{raw: row})
	}
	return out, nil
}

func (k *KiteAPI) CancelFuturesOrder(ctx context.Context, orderID string) error {
	path := "/orders/regular/" + url.PathEscape(orderID)
	resp, err := k.doRequest(ctx, http.MethodDelete, path, nil, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("kite cancel: %d: %s", resp.StatusCode, string(body))
	}
	return nil
}

// ExitPosition closes a net F&O position by placing an opposite MARKET order for the full net qty.
// positionID should be the tradingsymbol (same as system symbol).
func (k *KiteAPI) ExitPosition(ctx context.Context, positionID string) error {
	positions, err := k.GetOpenPositions(ctx)
	if err != nil {
		return err
	}
	var qty float64
	key := strings.ToUpper(strings.TrimSpace(positionID))
	for _, p := range positions {
		pair, _ := p["pair"].(string)
		if strings.ToUpper(pair) != key {
			continue
		}
		if ap, ok := p["active_pos"].(float64); ok {
			qty = ap
		}
		break
	}
	if qty == 0 {
		return fmt.Errorf("kite ExitPosition: no open qty for %s", positionID)
	}
	lotSz := lookupLot(k, positionID)
	if lotSz < 1 {
		lotSz = 1
	}
	lots := math.Abs(qty) / float64(lotSz)
	if lots < 1 {
		lots = 1
	}
	op := "sell"
	if qty < 0 {
		op = "buy"
	}
	_, err = k.PlaceOrder(ctx, positionID, 0, op, "market", lots, 0, 0, 1)
	return err
}

func lookupLot(k *KiteAPI, symbol string) int {
	k.instrumentMu.RLock()
	defer k.instrumentMu.RUnlock()
	if ins := k.instrumentsByS[strings.ToUpper(symbol)]; ins != nil && ins.LotSize > 0 {
		return ins.LotSize
	}
	return 1
}

func (k *KiteAPI) PartialClosePosition(ctx context.Context, _, symbol, side string, quantity float64) error {
	op := "sell"
	if strings.EqualFold(side, "sell") || strings.EqualFold(side, "short") {
		op = "buy"
	}
	_, err := k.PlaceOrder(ctx, symbol, 0, op, "market", quantity, 0, 0, 1)
	return err
}

func (k *KiteAPI) GetOpenPositions(ctx context.Context) ([]map[string]interface{}, error) {
	resp, err := k.doRequest(ctx, http.MethodGet, "/portfolio/positions", nil, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("kite positions: %d: %s", resp.StatusCode, k.parseKiteError(body))
	}
	var wrap struct {
		Status string `json:"status"`
		Data   struct {
			Net []map[string]interface{} `json:"net"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &wrap); err != nil {
		return nil, err
	}
	normalized := make([]map[string]interface{}, 0, len(wrap.Data.Net))
	for _, p := range wrap.Data.Net {
		ts, _ := p["tradingsymbol"].(string)
		if ts == "" {
			continue
		}
		qty := 0.0
		switch v := p["quantity"].(type) {
		case float64:
			qty = v
		case int:
			qty = float64(v)
		case int64:
			qty = float64(v)
		case json.Number:
			qty, _ = v.Float64()
		}
		if qty == 0 {
			continue
		}
		side := "long"
		if qty < 0 {
			side = "short"
		}
		avg := 0.0
		if v, ok := p["average_price"].(float64); ok {
			avg = v
		}
		mark := 0.0
		if v, ok := p["last_price"].(float64); ok {
			mark = v
		}
		normalized = append(normalized, map[string]interface{}{
			"pair":       k.ConvertSymbolToPair(ts),
			"active_pos": qty,
			"side":       side,
			"avg_price":  avg,
			"mark_price": mark,
			"raw":        p,
		})
	}
	return normalized, nil
}

func (k *KiteAPI) GetFuturesWallets(ctx context.Context) ([]map[string]interface{}, error) {
	resp, err := k.doRequest(ctx, http.MethodGet, "/user/margins", nil, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("kite margins: %d: %s", resp.StatusCode, k.parseKiteError(body))
	}
	var wrap struct {
		Status string `json:"status"`
		Data   struct {
			Equity struct {
				Net       float64 `json:"net"`
				Available struct {
					LiveBalance float64 `json:"live_balance"`
					Cash        float64 `json:"cash"`
				} `json:"available"`
				Utilised struct {
					M2MUnrealised float64 `json:"m2m_unrealised"`
					M2MRealised   float64 `json:"m2m_realised"`
				} `json:"utilised"`
			} `json:"equity"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &wrap); err != nil {
		return nil, err
	}
	eq := wrap.Data.Equity
	m := map[string]interface{}{
		"available_margin":     eq.Available.LiveBalance,
		"total_account_equity": eq.Net,
		"cash":                 eq.Available.Cash,
		"unrealised_pnl":       eq.Utilised.M2MUnrealised,
		"realised_pnl":         eq.Utilised.M2MRealised,
		"raw":                  wrap.Data,
	}
	return []map[string]interface{}{m}, nil
}

func (k *KiteAPI) GetAvailableBalance(ctx context.Context) (float64, error) {
	w, err := k.GetFuturesWallets(ctx)
	if err != nil || len(w) == 0 {
		return 0, err
	}
	if v, ok := w[0]["available_margin"].(float64); ok {
		return v, nil
	}
	return 0, nil
}

func (k *KiteAPI) GetCrossMarginDetails(ctx context.Context) (map[string]interface{}, error) {
	w, err := k.GetFuturesWallets(ctx)
	if err != nil || len(w) == 0 {
		return map[string]interface{}{}, err
	}
	return w[0], nil
}

func (k *KiteAPI) GetInstrumentData(ctx context.Context, symbol string) (*models.InstrumentDataWrapper, error) {
	ins, err := k.lookupFutures(ctx, symbol)
	if err != nil {
		return nil, err
	}
	inc := ins.TickSize
	if inc <= 0 {
		inc = 0.05
	}
	return &models.InstrumentDataWrapper{
		Symbol: symbol,
		Instrument: models.InstrumentData{
			Pair:           k.ConvertSymbolToPair(symbol),
			PriceIncrement: inc,
			MinTradeSize:   float64(ins.LotSize),
			MinQuantity:    float64(ins.LotSize),
		},
	}, nil
}

// KiteAPIAdapter wraps KiteAPI as interfaces.ExchangeAPI.
type KiteAPIAdapter struct{ *KiteAPI }

func NewKiteAPIAdapter(api *KiteAPI) *KiteAPIAdapter {
	return &KiteAPIAdapter{KiteAPI: api}
}

func (a *KiteAPIAdapter) GetKlines(ctx context.Context, symbol, interval string, limit int, ex bool) (models.CandleSlice, error) {
	return a.KiteAPI.GetKlines(ctx, symbol, interval, limit, ex)
}
func (a *KiteAPIAdapter) GetKlinesWithEndTime(ctx context.Context, symbol, interval string, limit int, end int64) (models.CandleSlice, error) {
	return a.KiteAPI.GetKlinesWithEndTime(ctx, symbol, interval, limit, end)
}
func (a *KiteAPIAdapter) GetTicker(ctx context.Context, symbol string) (interfaces.TickerResult, error) {
	return a.KiteAPI.GetTicker(ctx, symbol)
}
func (a *KiteAPIAdapter) GetAllTickers(ctx context.Context) (map[string]float64, error) {
	return a.KiteAPI.GetAllTickers(ctx)
}
func (a *KiteAPIAdapter) GetPricePrecision(symbol string) int {
	return a.KiteAPI.GetPricePrecision(symbol)
}
func (a *KiteAPIAdapter) PlaceOrder(ctx context.Context, symbol string, price float64, side, orderType string, quantity float64, sl, tp float64, lev int) (interfaces.OrderResult, error) {
	return a.KiteAPI.PlaceOrder(ctx, symbol, price, side, orderType, quantity, sl, tp, lev)
}
func (a *KiteAPIAdapter) CreatePositionTPSL(ctx context.Context, positionID, pair string, tp, sl float64) (*interfaces.TPSLResult, error) {
	return a.KiteAPI.CreatePositionTPSL(ctx, positionID, pair, tp, sl)
}
func (a *KiteAPIAdapter) GetFuturesOrders(ctx context.Context, status, side string, page, size int) ([]interfaces.FuturesOrder, error) {
	orders, err := a.KiteAPI.GetFuturesOrders(ctx, status, side, page, size)
	if err != nil {
		return nil, err
	}
	out := make([]interfaces.FuturesOrder, len(orders))
	for i := range orders {
		out[i] = orders[i]
	}
	return out, nil
}
func (a *KiteAPIAdapter) CancelFuturesOrder(ctx context.Context, orderID string) error {
	return a.KiteAPI.CancelFuturesOrder(ctx, orderID)
}
func (a *KiteAPIAdapter) ExitPosition(ctx context.Context, positionID string) error {
	return a.KiteAPI.ExitPosition(ctx, positionID)
}
func (a *KiteAPIAdapter) PartialClosePosition(ctx context.Context, positionID, symbol, side string, quantity float64) error {
	return a.KiteAPI.PartialClosePosition(ctx, positionID, symbol, side, quantity)
}
func (a *KiteAPIAdapter) GetOpenPositions(ctx context.Context) ([]map[string]interface{}, error) {
	return a.KiteAPI.GetOpenPositions(ctx)
}
func (a *KiteAPIAdapter) GetFuturesWallets(ctx context.Context) ([]map[string]interface{}, error) {
	return a.KiteAPI.GetFuturesWallets(ctx)
}
func (a *KiteAPIAdapter) GetAvailableBalance(ctx context.Context) (float64, error) {
	return a.KiteAPI.GetAvailableBalance(ctx)
}
func (a *KiteAPIAdapter) GetCrossMarginDetails(ctx context.Context) (map[string]interface{}, error) {
	return a.KiteAPI.GetCrossMarginDetails(ctx)
}
func (a *KiteAPIAdapter) ConvertSymbolToPair(symbol string) string {
	return a.KiteAPI.ConvertSymbolToPair(symbol)
}
func (a *KiteAPIAdapter) ConvertPairToSymbol(pair string) string {
	return a.KiteAPI.ConvertPairToSymbol(pair)
}
