package exchange

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// GenerateKiteAccessToken exchanges request_token for access_token using api_key + api_secret.
// This does NOT require Authorization header.
func GenerateKiteAccessToken(ctx context.Context, apiKey, apiSecret, requestToken, baseURL string) (string, error) {
	apiKey = strings.TrimSpace(apiKey)
	apiSecret = strings.TrimSpace(apiSecret)
	requestToken = strings.TrimSpace(requestToken)
	if baseURL == "" {
		baseURL = defaultKiteBaseURL
	}
	baseURL = strings.TrimSuffix(baseURL, "/")

	if apiKey == "" || apiSecret == "" || requestToken == "" {
		return "", fmt.Errorf("kite session: missing apiKey/apiSecret/requestToken")
	}

	sum := sha256.Sum256([]byte(apiKey + requestToken + apiSecret))
	checksum := hex.EncodeToString(sum[:])

	form := url.Values{}
	form.Set("api_key", apiKey)
	form.Set("request_token", requestToken)
	form.Set("checksum", checksum)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/session/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("X-Kite-Version", kiteAPIVersion)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("kite session: %d: %s", resp.StatusCode, string(body))
	}

	var wrap struct {
		Status string `json:"status"`
		Data   struct {
			AccessToken string `json:"access_token"`
		} `json:"data"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &wrap); err != nil {
		return "", err
	}
	if wrap.Data.AccessToken == "" {
		return "", fmt.Errorf("kite session: missing access_token: %s", string(body))
	}
	return wrap.Data.AccessToken, nil
}
