// Package mocks provides mock implementations for testing.
package mocks

import (
	"context"
	"sync"
	"time"

	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/models"
)

// MockExchangeAPI is a mock implementation of the ExchangeAPI interface.
type MockExchangeAPI struct {
	mu sync.RWMutex

	// GetKlines mock
	GetKlinesFunc  func(ctx context.Context, symbol, interval string, limit int) (models.CandleSlice, error)
	GetKlinesCalls []GetKlinesCall

	// GetTicker mock
	GetTickerFunc  func(ctx context.Context, symbol string) (interfaces.TickerResult, error)
	GetTickerCalls []GetTickerCall

	// PlaceOrder mock
	PlaceOrderFunc  func(ctx context.Context, symbol string, price float64, side string, orderType string, quantity float64, stopLoss float64, takeProfit float64, leverage int) (interfaces.OrderResult, error)
	PlaceOrderCalls []PlaceOrderCall

	// GetFuturesOrders mock
	GetFuturesOrdersFunc  func(ctx context.Context, status, side string, page, size int) ([]interfaces.FuturesOrder, error)
	GetFuturesOrdersCalls []GetFuturesOrdersCall

	// CancelFuturesOrder mock
	CancelFuturesOrderFunc  func(ctx context.Context, orderID string) error
	CancelFuturesOrderCalls []CancelFuturesOrderCall

	// GetOpenPositions mock
	GetOpenPositionsFunc  func(ctx context.Context) ([]models.Position, error)
	GetOpenPositionsCalls int

	// GetFuturesWallets mock
	GetFuturesWalletsFunc  func(ctx context.Context) ([]models.FuturesWallet, error)
	GetFuturesWalletsCalls int

	// GetCrossMarginDetails mock
	GetCrossMarginDetailsFunc  func(ctx context.Context) (*models.CrossMarginDetails, error)
	GetCrossMarginDetailsCalls int

	// Symbol conversion
	ConvertSymbolToPairFunc func(symbol string) string
	ConvertPairToSymbolFunc func(pair string) string
}

// Call tracking structs
type GetKlinesCall struct {
	Symbol            string
	Interval          string
	Limit             int
	ExcludeDeveloping bool
}

type GetTickerCall struct {
	Symbol string
}

type PlaceOrderCall struct {
	Symbol     string
	Price      float64
	Side       string
	OrderType  string
	Quantity   float64
	StopLoss   float64
	TakeProfit float64
	Leverage   int
}

type GetFuturesOrdersCall struct {
	Status string
	Side   string
	Page   int
	Size   int
}

type CancelFuturesOrderCall struct {
	OrderID string
}

// GetKlines implements MarketDataProvider.
func (m *MockExchangeAPI) GetKlines(ctx context.Context, symbol, interval string, limit int, excludeDeveloping bool) (models.CandleSlice, error) {
	m.mu.Lock()
	m.GetKlinesCalls = append(m.GetKlinesCalls, GetKlinesCall{Symbol: symbol, Interval: interval, Limit: limit, ExcludeDeveloping: excludeDeveloping})
	m.mu.Unlock()

	if m.GetKlinesFunc != nil {
		return m.GetKlinesFunc(ctx, symbol, interval, limit)
	}
	return nil, nil
}

// GetTicker implements MarketDataProvider.
func (m *MockExchangeAPI) GetTicker(ctx context.Context, symbol string) (interfaces.TickerResult, error) {
	m.mu.Lock()
	m.GetTickerCalls = append(m.GetTickerCalls, GetTickerCall{Symbol: symbol})
	m.mu.Unlock()

	if m.GetTickerFunc != nil {
		return m.GetTickerFunc(ctx, symbol)
	}
	return &MockTickerResult{LastPrice: 100.0}, nil
}

// GetAllTickers implements MarketDataProvider.
func (m *MockExchangeAPI) GetAllTickers(ctx context.Context) (map[string]float64, error) {
	// Return a default map with common test symbols
	return map[string]float64{
		"BTCUSDT": 50000.0,
		"ETHUSDT": 3000.0,
	}, nil
}

// GetKlinesWithEndTime implements MarketDataProvider.
func (m *MockExchangeAPI) GetKlinesWithEndTime(ctx context.Context, symbol, interval string, limit int, endTime int64) (models.CandleSlice, error) {
	// Reuse GetKlines logic for mocking
	if m.GetKlinesFunc != nil {
		return m.GetKlinesFunc(ctx, symbol, interval, limit)
	}
	return nil, nil
}

// PlaceOrder implements TradingOperations.
func (m *MockExchangeAPI) PlaceOrder(ctx context.Context, symbol string, price float64, side string, orderType string, quantity float64, stopLoss float64, takeProfit float64, leverage int) (interfaces.OrderResult, error) {
	m.mu.Lock()
	m.PlaceOrderCalls = append(m.PlaceOrderCalls, PlaceOrderCall{
		Symbol:     symbol,
		Price:      price,
		Side:       side,
		OrderType:  orderType,
		Quantity:   quantity,
		StopLoss:   stopLoss,
		TakeProfit: takeProfit,
		Leverage:   leverage,
	})
	m.mu.Unlock()

	if m.PlaceOrderFunc != nil {
		return m.PlaceOrderFunc(ctx, symbol, price, side, orderType, quantity, stopLoss, takeProfit, leverage)
	}
	return &MockOrderResult{OrderID: "mock-order-123"}, nil
}

// GetFuturesOrders implements TradingOperations.
func (m *MockExchangeAPI) GetFuturesOrders(ctx context.Context, status, side string, page, size int) ([]interfaces.FuturesOrder, error) {
	m.mu.Lock()
	m.GetFuturesOrdersCalls = append(m.GetFuturesOrdersCalls, GetFuturesOrdersCall{Status: status, Side: side, Page: page, Size: size})
	m.mu.Unlock()

	if m.GetFuturesOrdersFunc != nil {
		return m.GetFuturesOrdersFunc(ctx, status, side, page, size)
	}
	return nil, nil
}

// CancelFuturesOrder implements TradingOperations.
func (m *MockExchangeAPI) CancelFuturesOrder(ctx context.Context, orderID string) error {
	m.mu.Lock()
	m.CancelFuturesOrderCalls = append(m.CancelFuturesOrderCalls, CancelFuturesOrderCall{OrderID: orderID})
	m.mu.Unlock()

	if m.CancelFuturesOrderFunc != nil {
		return m.CancelFuturesOrderFunc(ctx, orderID)
	}
	return nil
}

// GetOpenPositions implements AccountOperations.
func (m *MockExchangeAPI) GetOpenPositions(ctx context.Context) ([]models.Position, error) {
	m.mu.Lock()
	m.GetOpenPositionsCalls++
	m.mu.Unlock()

	if m.GetOpenPositionsFunc != nil {
		return m.GetOpenPositionsFunc(ctx)
	}
	return nil, nil
}

// GetFuturesWallets implements AccountOperations.
func (m *MockExchangeAPI) GetFuturesWallets(ctx context.Context) ([]models.FuturesWallet, error) {
	m.mu.Lock()
	m.GetFuturesWalletsCalls++
	m.mu.Unlock()

	if m.GetFuturesWalletsFunc != nil {
		return m.GetFuturesWalletsFunc(ctx)
	}
	return nil, nil
}

// GetCrossMarginDetails implements AccountOperations.
func (m *MockExchangeAPI) GetCrossMarginDetails(ctx context.Context) (*models.CrossMarginDetails, error) {
	m.mu.Lock()
	m.GetCrossMarginDetailsCalls++
	m.mu.Unlock()

	if m.GetCrossMarginDetailsFunc != nil {
		return m.GetCrossMarginDetailsFunc(ctx)
	}
	return &models.CrossMarginDetails{}, nil
}

// ConvertSymbolToPair implements SymbolConverter.
func (m *MockExchangeAPI) ConvertSymbolToPair(symbol string) string {
	if m.ConvertSymbolToPairFunc != nil {
		return m.ConvertSymbolToPairFunc(symbol)
	}
	return "B-" + symbol[:len(symbol)-4] + "_" + symbol[len(symbol)-4:]
}

// ConvertPairToSymbol implements SymbolConverter.
func (m *MockExchangeAPI) ConvertPairToSymbol(pair string) string {
	if m.ConvertPairToSymbolFunc != nil {
		return m.ConvertPairToSymbolFunc(pair)
	}
	return pair
}

// Reset clears all call tracking.
func (m *MockExchangeAPI) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.GetKlinesCalls = nil
	m.GetTickerCalls = nil
	m.PlaceOrderCalls = nil
	m.GetFuturesOrdersCalls = nil
	m.CancelFuturesOrderCalls = nil
	m.GetOpenPositionsCalls = 0
	m.GetFuturesWalletsCalls = 0
	m.GetCrossMarginDetailsCalls = 0
}

// MockTickerResult implements interfaces.TickerResult.
type MockTickerResult struct {
	LastPrice float64
}

func (m *MockTickerResult) GetLastPrice() float64 {
	return m.LastPrice
}

// MockOrderResult implements interfaces.OrderResult.
type MockOrderResult struct {
	OrderID  string
	Symbol   string
	Price    float64
	Quantity float64
	Side     string
	Status   string
	Raw      interface{}
}

func (m *MockOrderResult) GetOrderID() string   { return m.OrderID }
func (m *MockOrderResult) GetSymbol() string    { return m.Symbol }
func (m *MockOrderResult) GetPrice() float64    { return m.Price }
func (m *MockOrderResult) GetQuantity() float64 { return m.Quantity }
func (m *MockOrderResult) GetSide() string      { return m.Side }
func (m *MockOrderResult) GetStatus() string    { return m.Status }
func (m *MockOrderResult) GetRaw() interface{}  { return m.Raw }

// MockFuturesOrder implements interfaces.FuturesOrder.
type MockFuturesOrder struct {
	ID        string
	Pair      string
	Side      string
	Status    string
	OrderType string
	CreatedAt interface{}
	UpdatedAt interface{}
}

func (m *MockFuturesOrder) GetID() string             { return m.ID }
func (m *MockFuturesOrder) GetPair() string           { return m.Pair }
func (m *MockFuturesOrder) GetSide() string           { return m.Side }
func (m *MockFuturesOrder) GetStatus() string         { return m.Status }
func (m *MockFuturesOrder) GetOrderType() string      { return m.OrderType }
func (m *MockFuturesOrder) GetCreatedAt() interface{} { return m.CreatedAt }
func (m *MockFuturesOrder) GetUpdatedAt() interface{} { return m.UpdatedAt }

// MockRedisRepository is a mock implementation of the KeyValueRepository interface.
type MockRedisRepository struct {
	mu        sync.RWMutex
	data      map[string]string
	keyPrefix string

	// Error injection
	GetError    error
	SetError    error
	DeleteError error
	ExistsError error
	KeysError   error
	PingError   error
}

// NewMockRedisRepository creates a new mock Redis repository.
func NewMockRedisRepository(keyPrefix string) *MockRedisRepository {
	return &MockRedisRepository{
		data:      make(map[string]string),
		keyPrefix: keyPrefix,
	}
}

func (m *MockRedisRepository) Get(ctx context.Context, key string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.GetError != nil {
		return "", m.GetError
	}
	return m.data[key], nil
}

func (m *MockRedisRepository) Set(ctx context.Context, key string, value string, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.SetError != nil {
		return m.SetError
	}
	m.data[key] = value
	return nil
}

func (m *MockRedisRepository) Delete(ctx context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.DeleteError != nil {
		return m.DeleteError
	}
	delete(m.data, key)
	return nil
}

func (m *MockRedisRepository) Exists(ctx context.Context, key string) (bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.ExistsError != nil {
		return false, m.ExistsError
	}
	_, exists := m.data[key]
	return exists, nil
}

func (m *MockRedisRepository) Keys(ctx context.Context, pattern string) ([]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.KeysError != nil {
		return nil, m.KeysError
	}
	var keys []string
	for k := range m.data {
		keys = append(keys, k)
	}
	return keys, nil
}

func (m *MockRedisRepository) BuildKey(parts ...string) string {
	key := m.keyPrefix
	for _, part := range parts {
		key = key + ":" + part
	}
	return key
}

func (m *MockRedisRepository) GetKeyPrefix() string {
	return m.keyPrefix
}

func (m *MockRedisRepository) Close() error {
	return nil
}

func (m *MockRedisRepository) Ping(ctx context.Context) error {
	return m.PingError
}

// Reset clears all stored data.
func (m *MockRedisRepository) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data = make(map[string]string)
}
