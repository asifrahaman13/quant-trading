// Package logger provides Loki integration for centralized logging.
package logger

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// LokiConfig holds configuration for Loki logging.
type LokiConfig struct {
	Enabled     bool
	URL         string // Grafana Cloud Loki URL (e.g., https://logs-prod-us-central1.grafana.net)
	UserID      string // Grafana Cloud Loki User ID (found in Grafana Cloud > My Account > Loki)
	AccessToken string // Grafana Cloud access token
	BatchSize   int    // Number of log entries to batch before sending
	FlushPeriod time.Duration
}

// LokiWriter implements io.Writer for sending logs to Loki.
type LokiWriter struct {
	config     LokiConfig
	labels     map[string]string
	buffer     []lokiEntry
	mu         sync.Mutex
	httpClient *http.Client
	stopChan   chan struct{}
	wg         sync.WaitGroup
}

type lokiEntry struct {
	Timestamp time.Time
	Line      string
}

type lokiStream struct {
	Stream map[string]string `json:"stream"`
	Values [][]string        `json:"values"`
}

type lokiPushRequest struct {
	Streams []lokiStream `json:"streams"`
}

// NewLokiWriter creates a new Loki writer.
func NewLokiWriter(config LokiConfig, labels map[string]string) *LokiWriter {
	if config.BatchSize == 0 {
		config.BatchSize = 100
	}
	if config.FlushPeriod == 0 {
		config.FlushPeriod = 5 * time.Second
	}

	w := &LokiWriter{
		config:     config,
		labels:     labels,
		buffer:     make([]lokiEntry, 0, config.BatchSize),
		httpClient: &http.Client{Timeout: 10 * time.Second},
		stopChan:   make(chan struct{}),
	}

	w.wg.Add(1)
	go w.flushLoop()

	return w
}

// Write implements io.Writer.
func (w *LokiWriter) Write(p []byte) (n int, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	entry := lokiEntry{
		Timestamp: time.Now(),
		Line:      string(bytes.TrimSpace(p)),
	}
	w.buffer = append(w.buffer, entry)

	if len(w.buffer) >= w.config.BatchSize {
		w.flushLocked()
	}

	return len(p), nil
}

// flushLoop periodically flushes the buffer.
func (w *LokiWriter) flushLoop() {
	defer w.wg.Done()
	ticker := time.NewTicker(w.config.FlushPeriod)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			w.Flush()
		case <-w.stopChan:
			w.Flush()
			return
		}
	}
}

// Flush sends buffered logs to Loki.
func (w *LokiWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.flushLocked()
}

// flushLocked sends buffered logs to Loki (must be called with lock held).
func (w *LokiWriter) flushLocked() {
	if len(w.buffer) == 0 {
		return
	}

	values := make([][]string, len(w.buffer))
	for i, entry := range w.buffer {
		values[i] = []string{
			fmt.Sprintf("%d", entry.Timestamp.UnixNano()),
			entry.Line,
		}
	}

	req := lokiPushRequest{
		Streams: []lokiStream{
			{
				Stream: w.labels,
				Values: values,
			},
		},
	}

	w.buffer = w.buffer[:0]

	go w.sendToLoki(req)
}

// sendToLoki sends the push request to Loki.
func (w *LokiWriter) sendToLoki(req lokiPushRequest) {
	body, err := json.Marshal(req)
	if err != nil {
		fmt.Printf("Loki: failed to marshal request: %v\n", err)
		return
	}

	// Grafana Cloud Loki endpoint
	// The URL should be like: https://logs-prod-us-central1.grafana.net
	// We need to append /loki/api/v1/push
	url := w.config.URL + "/loki/api/v1/push"
	httpReq, err := http.NewRequest("POST", url, bytes.NewReader(body))
	if err != nil {
		fmt.Printf("Loki: failed to create request: %v\n", err)
		return
	}

	httpReq.Header.Set("Content-Type", "application/json")

	// Grafana Cloud uses Basic Auth with Loki user ID and access token
	userID := w.config.UserID
	if userID == "" {
		// Fallback: try to extract from token (org ID)
		userID = w.extractUserID()
	}
	if userID == "" {
		fmt.Printf("Loki: no user ID configured and failed to extract from token\n")
		return
	}
	auth := base64.StdEncoding.EncodeToString([]byte(userID + ":" + w.config.AccessToken))
	httpReq.Header.Set("Authorization", "Basic "+auth)

	resp, err := w.httpClient.Do(httpReq)
	if err != nil {
		fmt.Printf("Loki: failed to send request: %v\n", err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		bodyBytes, _ := io.ReadAll(resp.Body)
		fmt.Printf("Loki: error response %d: %s\n", resp.StatusCode, string(bodyBytes))
	}
}

// extractUserID extracts the user/org ID from the Grafana access token.
func (w *LokiWriter) extractUserID() string {
	token := w.config.AccessToken

	// Remove any surrounding quotes
	token = strings.Trim(token, "\"'")

	if len(token) < 4 || token[:4] != "glc_" {
		fmt.Printf("Loki: token doesn't start with glc_, got: %s\n", token[:min(20, len(token))])
		return ""
	}

	decoded, err := base64.StdEncoding.DecodeString(token[4:])
	if err != nil {
		fmt.Printf("Loki: failed to decode token: %v\n", err)
		return ""
	}

	// The "o" field can be either a string or number in the JSON
	var tokenData map[string]interface{}
	if err := json.Unmarshal(decoded, &tokenData); err != nil {
		fmt.Printf("Loki: failed to unmarshal token: %v\n", err)
		return ""
	}

	// Extract org ID - can be string or number
	if o, ok := tokenData["o"]; ok {
		switch v := o.(type) {
		case string:
			return v
		case float64:
			return fmt.Sprintf("%d", int64(v))
		case int:
			return fmt.Sprintf("%d", v)
		}
	}

	fmt.Printf("Loki: no 'o' field in token data: %v\n", tokenData)
	return ""
}

// Close stops the flush loop and sends remaining logs.
func (w *LokiWriter) Close() error {
	close(w.stopChan)
	w.wg.Wait()
	return nil
}
