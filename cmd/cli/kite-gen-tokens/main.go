// Command kite-gen-tokens downloads Kite instruments and generates a static Go map
// of FUT instrument tokens. Run this once when rate limit resets, then the generated
// file serves as a fallback when /instruments is unavailable.
//
// Usage:
//
//	go run ./cmd/cli/kite-gen-tokens
//
// Output: internal/exchange/kite_static_tokens.go
package main

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

func init() {
	for _, p := range []string{".env", "../.env", "../../.env"} {
		if _, err := os.Stat(p); err == nil {
			_ = godotenv.Load(p)
			break
		}
	}
}

func main() {
	apiKey := strings.TrimSpace(os.Getenv("ZERODHA_API_KEY"))
	accessToken := ""

	// Try to load access token from cache
	if b, err := os.ReadFile(".cache/kite/access_token.json"); err == nil {
		// Simple JSON parse for access_token field
		s := string(b)
		if idx := strings.Index(s, `"access_token"`); idx >= 0 {
			rest := s[idx+len(`"access_token"`):]
			if idx2 := strings.Index(rest, `"`); idx2 >= 0 {
				rest = rest[idx2+1:]
				if idx3 := strings.Index(rest, `"`); idx3 >= 0 {
					accessToken = rest[:idx3]
				}
			}
		}
	}

	if apiKey == "" || accessToken == "" {
		fmt.Fprintln(os.Stderr, "Missing ZERODHA_API_KEY or access token cache")
		fmt.Fprintln(os.Stderr, "Run: go run ./cmd/cli/kite-login first")
		os.Exit(2)
	}

	fmt.Println("Downloading instruments from Kite...")

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	var body []byte
	var err error
	for attempt := 0; attempt < 10; attempt++ {
		body, err = fetchInstruments(ctx, apiKey, accessToken)
		if err == nil {
			break
		}
		if strings.Contains(err.Error(), "429") || strings.Contains(err.Error(), "Too many") {
			wait := time.Duration(5*(attempt+1)) * time.Second
			fmt.Printf("Rate limited, waiting %s (attempt %d/10)...\n", wait, attempt+1)
			time.Sleep(wait)
			continue
		}
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Failed after retries:", err)
		os.Exit(1)
	}

	// Also save to cache
	_ = os.MkdirAll(".cache/kite", 0o755)
	_ = os.WriteFile(".cache/kite/instruments.csv", body, 0o644)
	fmt.Println("Saved instruments to .cache/kite/instruments.csv")

	// Parse CSV and extract FUT tokens
	tokens, err := parseFUTTokens(body)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Parse error:", err)
		os.Exit(1)
	}

	fmt.Printf("Found %d FUT instruments\n", len(tokens))

	// Generate Go file
	if err := generateGoFile(tokens); err != nil {
		fmt.Fprintln(os.Stderr, "Generate error:", err)
		os.Exit(1)
	}

	fmt.Println("Generated internal/exchange/kite_static_tokens.go")
	fmt.Println("Run: go build ./... to verify")
}

func fetchInstruments(ctx context.Context, apiKey, accessToken string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", "https://api.kite.trade/instruments", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Kite-Version", "3")
	req.Header.Set("Authorization", "token "+apiKey+":"+accessToken)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("status %d: %s", resp.StatusCode, string(body[:min(200, len(body))]))
	}

	return body, nil
}

type futToken struct {
	Name          string // underlying name (e.g., "NIFTY")
	Tradingsymbol string // full symbol (e.g., "NIFTY26APRFUT")
	Token         int64
	Exchange      string
	Expiry        string
	LotSize       int
	TickSize      float64
}

func parseFUTTokens(data []byte) ([]futToken, error) {
	r := csv.NewReader(strings.NewReader(string(data)))
	r.FieldsPerRecord = -1

	records, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(records) < 2 {
		return nil, fmt.Errorf("empty CSV")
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
	iTyp := col("instrument_type")
	iExch := col("exchange")
	iName := col("name")
	iExp := col("expiry")
	iLot := col("lot_size")
	iTick := col("tick_size")

	if iTok < 0 || iSym < 0 || iTyp < 0 || iExch < 0 {
		return nil, fmt.Errorf("missing required columns")
	}

	var tokens []futToken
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

		expiry := ""
		if iExp >= 0 && iExp < len(row) {
			expiry = strings.TrimSpace(row[iExp])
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

		tokens = append(tokens, futToken{
			Name:          strings.ToUpper(name),
			Tradingsymbol: strings.ToUpper(sym),
			Token:         tok,
			Exchange:      exch,
			Expiry:        expiry,
			LotSize:       lot,
			TickSize:      tick,
		})
	}

	// Sort by name, then expiry
	sort.Slice(tokens, func(i, j int) bool {
		if tokens[i].Name != tokens[j].Name {
			return tokens[i].Name < tokens[j].Name
		}
		return tokens[i].Expiry < tokens[j].Expiry
	})

	return tokens, nil
}

func generateGoFile(tokens []futToken) error {
	var sb strings.Builder

	sb.WriteString(`// Code generated by kite-gen-tokens. DO NOT EDIT.
// Generated: ` + time.Now().Format("2006-01-02 15:04:05") + `

package exchange

// kiteStaticFUTTokens maps underlying names to their nearest FUT contract info.
// This is a fallback when /instruments endpoint is rate-limited.
// Regenerate with: go run ./cmd/cli/kite-gen-tokens
var kiteStaticFUTTokens = map[string]kiteStaticToken{
`)

	// Group by underlying name, pick the nearest expiry for each
	byName := make(map[string][]futToken)
	for _, t := range tokens {
		if t.Name != "" {
			byName[t.Name] = append(byName[t.Name], t)
		}
	}

	// Sort names
	var names []string
	for n := range byName {
		names = append(names, n)
	}
	sort.Strings(names)

	for _, name := range names {
		list := byName[name]
		// Already sorted by expiry, pick first (nearest)
		t := list[0]
		sb.WriteString(fmt.Sprintf("\t%q: {Token: %d, Exchange: %q, Tradingsymbol: %q, LotSize: %d, TickSize: %g},\n",
			name, t.Token, t.Exchange, t.Tradingsymbol, t.LotSize, t.TickSize))
	}

	sb.WriteString(`}

// kiteStaticTokensBySymbol maps full tradingsymbols to tokens.
var kiteStaticTokensBySymbol = map[string]kiteStaticToken{
`)

	for _, t := range tokens {
		sb.WriteString(fmt.Sprintf("\t%q: {Token: %d, Exchange: %q, Tradingsymbol: %q, LotSize: %d, TickSize: %g},\n",
			t.Tradingsymbol, t.Token, t.Exchange, t.Tradingsymbol, t.LotSize, t.TickSize))
	}

	sb.WriteString(`}

type kiteStaticToken struct {
	Token         int64
	Exchange      string
	Tradingsymbol string
	LotSize       int
	TickSize      float64
}
`)

	return os.WriteFile("internal/exchange/kite_static_tokens.go", []byte(sb.String()), 0o644)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
