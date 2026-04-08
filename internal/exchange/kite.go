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
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
	"golang.org/x/time/rate"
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
	Name          string
	Expiry        time.Time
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
	instrumentsByS map[string]*kiteInstrument   // upper(tradingsymbol) -> row
	futuresByName  map[string][]*kiteInstrument // upper(name) -> contracts (sorted by expiry asc)

	// Instruments refresh coordination to avoid hammering /instruments (rate limited).
	instrumentsRefreshMu       sync.Mutex
	instrumentsRefreshInFlight bool
	instrumentsRefreshWaiters  []chan struct{}
	instrumentsLastRefresh     time.Time
	instrumentsLastAttempt     time.Time
	instrumentsLastErr         error

	// Global request rate limiter (Kite has per-endpoint limits; we use a conservative global cap).
	rateLimiter *rate.Limiter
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

	// Global throttle: 3 req/sec burst 1 — Kite historical is 3 rps, be conservative.
	rl := rate.NewLimiter(rate.Limit(3), 1)
	k := &KiteAPI{
		apiKey:         strings.TrimSpace(apiKey),
		accessToken:    strings.TrimSpace(accessToken),
		baseURL:        strings.TrimSuffix(baseURL, "/"),
		logger:         log,
		useFutures:     useFutures,
		client:         &http.Client{Timeout: time.Duration(httpCfg.RequestTimeoutSecs) * time.Second, Transport: transport},
		trackedSyms:    append([]string(nil), trackedSymbols...),
		product:        prod,
		instrumentsByS: make(map[string]*kiteInstrument),
		futuresByName:  make(map[string][]*kiteInstrument),
		rateLimiter:    rl,
	}

	// Pre-load instruments at startup (blocking) so symbol lookups don't all race to /instruments.
	if useFutures {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if err := k.ensureInstrumentsLoadedWithRetry(ctx); err != nil && log != nil {
			log.Warn().Err(err).Msg("kite: failed to pre-load instruments at startup; will retry on first symbol lookup")
		}
	}

	return k
}

// ensureInstrumentsLoadedWithRetry wraps ensureInstrumentsLoaded with exponential backoff for 429s.
func (k *KiteAPI) ensureInstrumentsLoadedWithRetry(ctx context.Context) error {
	var err error
	backoff := 2 * time.Second
	for attempt := 0; attempt < 5; attempt++ {
		err = k.ensureInstrumentsLoaded(ctx)
		if err == nil {
			return nil
		}
		// If it's a 429, wait and retry.
		if strings.Contains(err.Error(), "429") || strings.Contains(err.Error(), "Too many requests") {
			if k.logger != nil {
				k.logger.Warn().Err(err).Int("attempt", attempt+1).Dur("backoff", backoff).Msg("kite: instruments 429, retrying")
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(backoff):
			}
			backoff *= 2
			if backoff > 30*time.Second {
				backoff = 30 * time.Second
			}
			continue
		}
		// Non-429 error, don't retry.
		return err
	}
	return err
}

func (k *KiteAPI) waitForRateLimit(ctx context.Context) error {
	if k.rateLimiter == nil {
		return nil
	}
	return k.rateLimiter.Wait(ctx)
}

func (k *KiteAPI) authHeader() string {
	return "token " + k.apiKey + ":" + k.accessToken
}

func (k *KiteAPI) doRequest(ctx context.Context, method, path string, body url.Values, bodyJSON []byte) (*http.Response, error) {
	if err := k.waitForRateLimit(ctx); err != nil {
		return nil, err
	}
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

func (k *KiteAPI) instrumentsCachePath() string {
	// Keep it overrideable for containers.
	if p := strings.TrimSpace(os.Getenv("KITE_INSTRUMENTS_CACHE_PATH")); p != "" {
		return p
	}
	// Relative path is fine for this repo; services run from repo root.
	return ".cache/kite/instruments.csv"
}

func (k *KiteAPI) withInstrumentsCacheLock(fn func() error) error {
	lockPath := k.instrumentsCachePath() + ".lock"
	_ = os.MkdirAll(filepath.Dir(lockPath), 0o755)
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }()
	return fn()
}

func (k *KiteAPI) loadInstrumentsFromCache() ([]byte, time.Time, error) {
	path := k.instrumentsCachePath()
	fi, err := os.Stat(path)
	if err != nil {
		return nil, time.Time{}, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, time.Time{}, err
	}
	return b, fi.ModTime(), nil
}

func (k *KiteAPI) saveInstrumentsToCache(rawCSV []byte) error {
	path := k.instrumentsCachePath()
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, rawCSV, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (k *KiteAPI) parseInstrumentsCSV(rawCSV []byte) error {
	cr := csv.NewReader(bytes.NewReader(rawCSV))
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
	iName := col("name")
	iExp := col("expiry")
	if iTok < 0 || iSym < 0 || iExch < 0 || iTyp < 0 {
		return fmt.Errorf("kite instruments: missing columns")
	}

	newMap := make(map[string]*kiteInstrument)
	byName := make(map[string][]*kiteInstrument)
	today := time.Now().UTC().Truncate(24 * time.Hour)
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
		name := ""
		if iName >= 0 && iName < len(row) {
			name = strings.TrimSpace(row[iName])
		}
		var exp time.Time
		if iExp >= 0 && iExp < len(row) {
			// Kite instruments uses YYYY-MM-DD for expiry.
			if t, err := time.Parse("2006-01-02", strings.TrimSpace(row[iExp])); err == nil {
				exp = t
			}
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
			Name:          name,
			Expiry:        exp,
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

		// Track futures by underlying name too (for static config symbols like "NIFTY", "RELIANCE", etc.).
		// Keep even if expired for now; selection prefers nearest non-expired, else nearest overall.
		if name != "" {
			nk := strings.ToUpper(name)
			byName[nk] = append(byName[nk], ins)
		}
	}

	// Sort each underlying's contracts by expiry ascending, then prefer NFO over MCX on ties.
	for n, list := range byName {
		sort.Slice(list, func(i, j int) bool {
			ei := list[i].Expiry
			ej := list[j].Expiry
			if !ei.IsZero() && !ej.IsZero() && !ei.Equal(ej) {
				return ei.Before(ej)
			}
			if ei.IsZero() != ej.IsZero() {
				// unknown expiry goes last
				return !ei.IsZero()
			}
			if list[i].Exchange != list[j].Exchange {
				return list[i].Exchange == "NFO"
			}
			return list[i].Tradingsymbol < list[j].Tradingsymbol
		})

		// Also drop obviously expired contracts from the front if we can, to speed up lookup.
		// We still keep the full list in case expiry parsing failed; this is best-effort.
		_ = today
		byName[n] = list
	}

	k.instrumentMu.Lock()
	k.instrumentsByS = newMap
	k.futuresByName = byName
	k.instrumentMu.Unlock()
	return nil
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
	// Best-effort cache write (shared across service processes).
	_ = k.withInstrumentsCacheLock(func() error { return k.saveInstrumentsToCache(raw) })
	return k.parseInstrumentsCSV(raw)
}

// ensureInstrumentsLoaded refreshes instruments master at most once per refresh window,
// and prevents concurrent refresh storms across goroutines.
func (k *KiteAPI) ensureInstrumentsLoaded(ctx context.Context) error {
	// Fast path: already loaded recently.
	k.instrumentMu.RLock()
	loaded := len(k.instrumentsByS) > 0 && len(k.futuresByName) > 0
	lastRefresh := k.instrumentsLastRefresh
	k.instrumentMu.RUnlock()
	if loaded && time.Since(lastRefresh) < 6*time.Hour {
		return nil
	}

	k.instrumentsRefreshMu.Lock()
	// If someone else is refreshing, wait.
	if k.instrumentsRefreshInFlight {
		ch := make(chan struct{})
		k.instrumentsRefreshWaiters = append(k.instrumentsRefreshWaiters, ch)
		k.instrumentsRefreshMu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ch:
		}
		// After wait, return whatever state we have.
		k.instrumentMu.RLock()
		err := k.instrumentsLastErr
		k.instrumentMu.RUnlock()
		return err
	}

	// Try cache first (shared across processes).
	// Instruments only change once daily (new contracts at market open), so 24h TTL is safe.
	if !loaded {
		if raw, modTime, err := k.loadInstrumentsFromCache(); err == nil && len(raw) > 0 && time.Since(modTime) < 24*time.Hour {
			if err := k.parseInstrumentsCSV(raw); err == nil {
				k.instrumentMu.Lock()
				k.instrumentsLastRefresh = modTime
				k.instrumentsLastErr = nil
				k.instrumentsLastAttempt = time.Now()
				k.instrumentMu.Unlock()
				k.instrumentsRefreshMu.Unlock()
				return nil
			}
		}
	}

	// If the last attempt failed very recently, don't retry immediately (prevents 429 storm).
	k.instrumentMu.RLock()
	lastAttempt := k.instrumentsLastAttempt
	lastErr := k.instrumentsLastErr
	k.instrumentMu.RUnlock()
	if lastErr != nil && time.Since(lastAttempt) < 2*time.Minute {
		k.instrumentsRefreshMu.Unlock()
		return lastErr
	}

	k.instrumentsRefreshInFlight = true
	k.instrumentsRefreshMu.Unlock()

	// Do refresh outside lock.
	// Use a cross-process lock so only one service process downloads /instruments.
	err := k.withInstrumentsCacheLock(func() error {
		// Another process might have refreshed while we waited; re-check cache quickly.
		if raw, modTime, err := k.loadInstrumentsFromCache(); err == nil && len(raw) > 0 && time.Since(modTime) < 24*time.Hour {
			if err := k.parseInstrumentsCSV(raw); err == nil {
				k.instrumentMu.Lock()
				k.instrumentsLastRefresh = modTime
				k.instrumentsLastErr = nil
				k.instrumentsLastAttempt = time.Now()
				k.instrumentMu.Unlock()
				return nil
			}
		}
		return k.refreshInstruments(ctx)
	})

	k.instrumentMu.Lock()
	k.instrumentsLastAttempt = time.Now()
	if err == nil {
		k.instrumentsLastRefresh = time.Now()
		k.instrumentsLastErr = nil
	} else {
		k.instrumentsLastErr = err
	}
	k.instrumentMu.Unlock()

	k.instrumentsRefreshMu.Lock()
	k.instrumentsRefreshInFlight = false
	waiters := k.instrumentsRefreshWaiters
	k.instrumentsRefreshWaiters = nil
	k.instrumentsRefreshMu.Unlock()
	for _, ch := range waiters {
		close(ch)
	}
	return err
}

func (k *KiteAPI) lookupFutures(ctx context.Context, tradingsymbol string) (*kiteInstrument, error) {
	if !k.useFutures {
		return nil, fmt.Errorf("kite: futures disabled for this instance")
	}
	raw := strings.TrimSpace(tradingsymbol)
	key := strings.ToUpper(raw)

	// Try to load instruments from API/cache.
	err := k.ensureInstrumentsLoaded(ctx)

	// Check if we have the symbol in loaded instruments.
	k.instrumentMu.RLock()
	ins, ok := k.instrumentsByS[key]
	byName := k.futuresByName[key]
	k.instrumentMu.RUnlock()
	if ok && ins != nil {
		return ins, nil
	}
	if len(byName) > 0 {
		if picked := pickNearestNonExpired(byName); picked != nil {
			return picked, nil
		}
		return byName[0], nil
	}

	// Fallback to static tokens if instruments load failed or symbol not found.
	if st, ok := kiteStaticTokensBySymbol[key]; ok {
		return &kiteInstrument{
			Token:         st.Token,
			Exchange:      st.Exchange,
			Tradingsymbol: st.Tradingsymbol,
			LotSize:       st.LotSize,
			TickSize:      st.TickSize,
			InstrumentTyp: "FUT",
		}, nil
	}
	if st, ok := kiteStaticFUTTokens[key]; ok {
		return &kiteInstrument{
			Token:         st.Token,
			Exchange:      st.Exchange,
			Tradingsymbol: st.Tradingsymbol,
			LotSize:       st.LotSize,
			TickSize:      st.TickSize,
			InstrumentTyp: "FUT",
		}, nil
	}

	// If instruments load failed, return that error.
	if err != nil {
		return nil, fmt.Errorf("kite: instruments load failed and no static fallback for %q: %w", raw, err)
	}
	return nil, fmt.Errorf("kite: unknown FUT symbol %q (tradingsymbol or underlying name)", raw)
}

func pickNearestNonExpired(list []*kiteInstrument) *kiteInstrument {
	if len(list) == 0 {
		return nil
	}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	for _, ins := range list {
		if ins == nil {
			continue
		}
		if ins.Expiry.IsZero() {
			// If expiry is unknown, treat as acceptable fallback but keep looking for real expiry.
			continue
		}
		if !ins.Expiry.Before(today) {
			return ins
		}
	}
	// No non-expired with known expiry found; pick the first non-nil.
	for _, ins := range list {
		if ins != nil {
			return ins
		}
	}
	return nil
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
	if k.logger != nil {
		k.logger.Debug().Int64("token", token).Str("interval", kitePath).Int("count", len(wrap.Data.Candles)).Msg("kite: fetched candles")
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
	_ = k.ensureInstrumentsLoaded(context.Background())
	k.instrumentMu.RLock()
	ins := k.instrumentsByS[key]
	if ins == nil {
		if list := k.futuresByName[key]; len(list) > 0 {
			ins = pickNearestNonExpired(list)
			if ins == nil {
				ins = list[0]
			}
		}
	}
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

// ListFuturesUnderlyings returns all tradable FUT underlying names (NFO+MCX) seen in instruments master.
// These are stable names like "NIFTY", "BANKNIFTY", "RELIANCE", etc (no expiry code).
func (k *KiteAPI) ListFuturesUnderlyings(ctx context.Context) ([]string, error) {
	if !k.useFutures {
		return nil, fmt.Errorf("kite: futures disabled for this instance")
	}
	if err := k.ensureInstrumentsLoaded(ctx); err != nil {
		return nil, err
	}

	k.instrumentMu.RLock()
	defer k.instrumentMu.RUnlock()
	out := make([]string, 0, len(k.futuresByName))
	for name := range k.futuresByName {
		if name != "" {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out, nil
}

type KiteFuturesContract struct {
	Exchange      string
	Name          string
	Tradingsymbol string
	Expiry        string // YYYY-MM-DD (empty if unknown)
}

// ListFuturesContracts returns all FUT contracts (expiry-coded tradingsymbols) from instruments master.
func (k *KiteAPI) ListFuturesContracts(ctx context.Context) ([]KiteFuturesContract, error) {
	if !k.useFutures {
		return nil, fmt.Errorf("kite: futures disabled for this instance")
	}
	if err := k.ensureInstrumentsLoaded(ctx); err != nil {
		return nil, err
	}

	k.instrumentMu.RLock()
	defer k.instrumentMu.RUnlock()
	out := make([]KiteFuturesContract, 0, len(k.instrumentsByS))
	for _, ins := range k.instrumentsByS {
		if ins == nil {
			continue
		}
		exp := ""
		if !ins.Expiry.IsZero() {
			exp = ins.Expiry.Format("2006-01-02")
		}
		out = append(out, KiteFuturesContract{
			Exchange:      ins.Exchange,
			Name:          strings.ToUpper(strings.TrimSpace(ins.Name)),
			Tradingsymbol: strings.ToUpper(strings.TrimSpace(ins.Tradingsymbol)),
			Expiry:        exp,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Exchange != out[j].Exchange {
			return out[i].Exchange < out[j].Exchange
		}
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		if out[i].Expiry != out[j].Expiry {
			return out[i].Expiry < out[j].Expiry
		}
		return out[i].Tradingsymbol < out[j].Tradingsymbol
	})
	return out, nil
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
	copy(out, orders)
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
