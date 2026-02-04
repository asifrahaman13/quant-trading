package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/asifr/go-scalping/internal/config"
)

type fetchResult struct {
	Symbol string
	Data   any
	Err    error
}

func main() {
	configPath := flag.String("config", "", "Path to service/shared config YAML (merged with configs/shared.yaml if present)")
	outPath := flag.String("out", "markets_details.json", "Output JSON file")
	timeoutSec := flag.Int("timeout", 30, "HTTP timeout seconds")
	flag.Parse()

	cfgPath := *configPath
	if cfgPath == "" {
		cwd, _ := os.Getwd()
		candidate := filepath.Join(cwd, "configs", "shared.yaml")
		if _, err := os.Stat(candidate); err == nil {
			cfgPath = candidate
		} else {
			cfgPath = config.FindConfigPath(cwd)
		}
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		fmt.Println("❌ Failed to load config:", err)
		os.Exit(1)
	}
	if len(cfg.Market.Symbols) == 0 {
		fmt.Println("⚠️ No symbols in config.market.symbols")
		os.Exit(0)
	}

	client := &http.Client{Timeout: time.Duration(*timeoutSec) * time.Second}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(*timeoutSec)*time.Second)
	defer cancel()

	results := make([]fetchResult, 0, len(cfg.Market.Symbols))
	resultsCh := make(chan fetchResult, len(cfg.Market.Symbols))

	var wg sync.WaitGroup
	sem := make(chan struct{}, cfg.Redis.MaxWorkers)

	for _, sym := range cfg.Market.Symbols {
		wg.Add(1)
		symbol := strings.ToUpper(sym)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			data, err := fetchInstrument(ctx, client, symbol)
			resultsCh <- fetchResult{Symbol: symbol, Data: data, Err: err}
		}()
	}

	go func() {
		wg.Wait()
		close(resultsCh)
	}()

	for r := range resultsCh {
		results = append(results, r)
	}

	combined := make([]any, 0, len(results))
	okCount := 0
	for _, r := range results {
		if r.Err != nil {
			fmt.Printf("❌ %s: %v\n", r.Symbol, r.Err)
			continue
		}
		m, ok := r.Data.(map[string]any)
		if ok {
			m["symbol"] = r.Symbol
			combined = append(combined, m)
		} else {
			combined = append(combined, map[string]any{"symbol": r.Symbol, "data": r.Data})
		}
		okCount++
	}

	b, err := json.MarshalIndent(combined, "", "  ")
	if err != nil {
		fmt.Println("❌ Failed to marshal:", err)
		os.Exit(1)
	}
	if err := os.WriteFile(*outPath, b, 0o644); err != nil {
		fmt.Println("❌ Failed to write:", err)
		os.Exit(1)
	}

	fmt.Printf("✅ Saved %d/%d symbols to %s\n", okCount, len(cfg.Market.Symbols), *outPath)
}

func fetchInstrument(ctx context.Context, client *http.Client, symbol string) (any, error) {
	// Convert BTCUSDT -> BTC
	base := strings.TrimSuffix(symbol, "USDT")
	url := fmt.Sprintf("https://api.coindcx.com/exchange/v1/derivatives/futures/data/instrument?pair=B-%s_USDT&margin_currency_short_name=USDT", base)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("http %d", resp.StatusCode)
	}

	var data any
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, err
	}
	return data, nil
}
