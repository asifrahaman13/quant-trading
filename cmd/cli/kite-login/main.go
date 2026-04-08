// Command kite-login starts a local callback server to capture Kite's request_token,
// exchange it for an access_token using the official gokiteconnect client,
// and cache the access_token for the services to use.
//
// Prereqs (in Zerodha developer console):
//   - Set your app Redirect URL to: http://localhost:7777/kite/callback
//
// Env:
//   - ZERODHA_API_KEY (required)
//   - ZERODHA_API_SECRET (required)
//   - ZERODHA_ACCESS_TOKEN_CACHE_PATH (optional; defaults to .cache/kite/access_token.json)
//   - KITE_CALLBACK_ADDR (optional; defaults to :7777)
//   - KITE_CALLBACK_PATH (optional; defaults to /kite/callback)
//
// Usage:
//
//	export ZERODHA_API_KEY=...
//	export ZERODHA_API_SECRET=...
//	go run ./cmd/cli/kite-login
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/joho/godotenv"
	kiteconnect "github.com/zerodha/gokiteconnect/v4"
)

func init() {
	// Auto-load .env from common locations so user doesn't need to source it.
	for _, p := range []string{".env", "../.env", "../../.env"} {
		if _, err := os.Stat(p); err == nil {
			_ = godotenv.Load(p)
			break
		}
	}
}

func main() {
	timeout := flag.Duration("timeout", 3*time.Minute, "max time to wait for callback")
	flag.Parse()

	apiKey := strings.TrimSpace(os.Getenv("ZERODHA_API_KEY"))
	apiSecret := strings.TrimSpace(os.Getenv("ZERODHA_API_SECRET"))
	if apiKey == "" || apiSecret == "" {
		fmt.Fprintln(os.Stderr, "Missing env vars: ZERODHA_API_KEY and/or ZERODHA_API_SECRET")
		os.Exit(2)
	}

	addr := strings.TrimSpace(os.Getenv("KITE_CALLBACK_ADDR"))
	if addr == "" {
		addr = ":5050"
	}
	path := strings.TrimSpace(os.Getenv("KITE_CALLBACK_PATH"))
	if path == "" {
		path = "/kite/callback"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}

	kc := kiteconnect.New(apiKey)
	loginURL := kc.GetLoginURL()
	fmt.Println("Open this URL and login (redirect must point to your callback):")
	fmt.Println(loginURL)
	fmt.Println()
	fmt.Printf("Waiting for callback on http://localhost%s%s (timeout %s)\n", addr, path, timeout.String())

	tokenCh := make(chan string, 1)
	mux := http.NewServeMux()
	mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if errMsg := strings.TrimSpace(q.Get("error")); errMsg != "" {
			http.Error(w, "kite login error: "+errMsg, http.StatusBadRequest)
			return
		}
		reqTok := strings.TrimSpace(q.Get("request_token"))
		if reqTok == "" {
			http.Error(w, "missing request_token", http.StatusBadRequest)
			return
		}
		select {
		case tokenCh <- reqTok:
		default:
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html><body><h3>OK</h3><p>Captured request_token. You can close this tab.</p></body></html>"))
	})

	srv := &http.Server{Addr: addr, Handler: mux}
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Fprintln(os.Stderr, "callback server error:", err)
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var reqTok string
	select {
	case <-ctx.Done():
		fmt.Fprintln(os.Stderr, "cancelled")
		_ = srv.Shutdown(context.Background())
		os.Exit(1)
	case <-time.After(*timeout):
		fmt.Fprintln(os.Stderr, "timed out waiting for callback")
		_ = srv.Shutdown(context.Background())
		os.Exit(1)
	case reqTok = <-tokenCh:
	}

	// Exchange request_token -> access_token (official client).
	data, err := kc.GenerateSession(reqTok, apiSecret)
	if err != nil {
		fmt.Fprintln(os.Stderr, "GenerateSession failed:", err)
		_ = srv.Shutdown(context.Background())
		os.Exit(1)
	}
	if strings.TrimSpace(data.AccessToken) == "" {
		fmt.Fprintln(os.Stderr, "GenerateSession returned empty access_token")
		_ = srv.Shutdown(context.Background())
		os.Exit(1)
	}

	if err := config.SaveKiteAccessTokenToCache(data.AccessToken); err != nil {
		fmt.Fprintln(os.Stderr, "failed to save access token cache:", err)
		_ = srv.Shutdown(context.Background())
		os.Exit(1)
	}

	fmt.Println("Saved Zerodha access token to cache:", config.KiteAccessTokenCachePath())
	fmt.Println("Now start services (they will read from cache; no env access token needed).")

	_ = srv.Shutdown(context.Background())
}
