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
	GetOpenPositionsFunc  func(ctx context.Context) ([]map[string]interface{}, error)
	GetOpenPositionsCalls int

	// GetFuturesWallets mock
	GetFuturesWalletsFunc  func(ctx context.Context) ([]map[string]interface{}, error)
	GetFuturesWalletsCalls int

	// Symbol conversion
	ConvertSymbolToPairFunc func(symbol string) string
	ConvertPairToSymbolFunc func(pair string) string
}

// Call tracking structs
type GetKlinesCall struct {
	Symbol   string
	Interval string
	Limit    int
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
func (m *MockExchangeAPI) GetKlines(ctx context.Context, symbol, interval string, limit int) (models.CandleSlice, error) {
	m.mu.Lock()
	m.GetKlinesCalls = append(m.GetKlinesCalls, GetKlinesCall{Symbol: symbol, Interval: interval, Limit: limit})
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
func (m *MockExchangeAPI) GetOpenPositions(ctx context.Context) ([]map[string]interface{}, error) {
	m.mu.Lock()
	m.GetOpenPositionsCalls++
	m.mu.Unlock()

	if m.GetOpenPositionsFunc != nil {
		return m.GetOpenPositionsFunc(ctx)
	}
	return nil, nil
}

// GetFuturesWallets implements AccountOperations.
func (m *MockExchangeAPI) GetFuturesWallets(ctx context.Context) ([]map[string]interface{}, error) {
	m.mu.Lock()
	m.GetFuturesWalletsCalls++
	m.mu.Unlock()

	if m.GetFuturesWalletsFunc != nil {
		return m.GetFuturesWalletsFunc(ctx)
	}
	return nil, nil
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

// MockRepository is a mock implementation of the Repository interface.
type MockRepository struct {
	mu sync.RWMutex

	// Direction data storage
	DirectionData map[string]*interfaces.DirectionData

	// Liquidation data storage
	LiquidationData     map[string]*interfaces.LiquidationData
	LiquidationDataFull map[string]*interfaces.LiquidationDataFull

	// Execution data storage
	ExecutionData map[string]*interfaces.ExecutionData

	// Trade cooldown storage
	TradeCooldowns map[string]time.Time

	// Error injection
	GetDirectionError   error
	SetDirectionError   error
	GetLiquidationError error
	SetLiquidationError error
	GetExecutionError   error
	SetExecutionError   error
	CooldownError       error
	PingError           error
}

// NewMockRepository creates a new mock repository.
func NewMockRepository() *MockRepository {
	return &MockRepository{
		DirectionData:       make(map[string]*interfaces.DirectionData),
		LiquidationData:     make(map[string]*interfaces.LiquidationData),
		LiquidationDataFull: make(map[string]*interfaces.LiquidationDataFull),
		ExecutionData:       make(map[string]*interfaces.ExecutionData),
		TradeCooldowns:      make(map[string]time.Time),
	}
}

// GetDirection implements DirectionRepository.
func (m *MockRepository) GetDirection(ctx context.Context, symbol string) (*interfaces.DirectionData, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if m.GetDirectionError != nil {
		return nil, m.GetDirectionError
	}
	return m.DirectionData[symbol], nil
}

// SetDirection implements DirectionRepository.
func (m *MockRepository) SetDirection(ctx context.Context, symbol string, data *interfaces.DirectionData, ttlSeconds int) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.SetDirectionError != nil {
		return m.SetDirectionError
	}
	m.DirectionData[symbol] = data
	return nil
}

// GetAllDirections implements DirectionRepository.
func (m *MockRepository) GetAllDirections(ctx context.Context) ([]interfaces.DirectionData, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var result []interfaces.DirectionData
	for _, data := range m.DirectionData {
		if data != nil {
			result = append(result, *data)
		}
	}
	return result, nil
}

// GetActiveDirectionSymbols implements DirectionRepository.
func (m *MockRepository) GetActiveDirectionSymbols(ctx context.Context) ([]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var symbols []string
	for symbol := range m.DirectionData {
		symbols = append(symbols, symbol)
	}
	return symbols, nil
}

// GetLiquidation implements LiquidationRepository.
func (m *MockRepository) GetLiquidation(ctx context.Context, symbol string) (*interfaces.LiquidationData, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if m.GetLiquidationError != nil {
		return nil, m.GetLiquidationError
	}
	return m.LiquidationData[symbol], nil
}

// SetLiquidation implements LiquidationRepository.
func (m *MockRepository) SetLiquidation(ctx context.Context, symbol string, data *interfaces.LiquidationData, ttlSeconds int) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.SetLiquidationError != nil {
		return m.SetLiquidationError
	}
	m.LiquidationData[symbol] = data
	return nil
}

// GetLiquidationFull implements LiquidationRepository.
func (m *MockRepository) GetLiquidationFull(ctx context.Context, symbol string) (*interfaces.LiquidationDataFull, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if m.GetLiquidationError != nil {
		return nil, m.GetLiquidationError
	}
	return m.LiquidationDataFull[symbol], nil
}

// GetActiveLiquidationSymbols implements LiquidationRepository.
func (m *MockRepository) GetActiveLiquidationSymbols(ctx context.Context) ([]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var symbols []string
	for symbol := range m.LiquidationData {
		symbols = append(symbols, symbol)
	}
	return symbols, nil
}

// GetExecution implements ExecutionRepository.
func (m *MockRepository) GetExecution(ctx context.Context, symbol string) (*interfaces.ExecutionData, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if m.GetExecutionError != nil {
		return nil, m.GetExecutionError
	}
	return m.ExecutionData[symbol], nil
}

// SetExecution implements ExecutionRepository.
func (m *MockRepository) SetExecution(ctx context.Context, symbol string, data *interfaces.ExecutionData, ttlSeconds int) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.SetExecutionError != nil {
		return m.SetExecutionError
	}
	m.ExecutionData[symbol] = data
	return nil
}

// GetActiveExecutionSymbols implements ExecutionRepository.
func (m *MockRepository) GetActiveExecutionSymbols(ctx context.Context) ([]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var symbols []string
	for symbol := range m.ExecutionData {
		symbols = append(symbols, symbol)
	}
	return symbols, nil
}

// IsTradeCooldownActive implements TradeCooldownRepository.
func (m *MockRepository) IsTradeCooldownActive(ctx context.Context, symbol string) (bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if m.CooldownError != nil {
		return false, m.CooldownError
	}

	expiry, exists := m.TradeCooldowns[symbol]
	if !exists {
		return false, nil
	}
	return time.Now().Before(expiry), nil
}

// SetTradeCooldown implements TradeCooldownRepository.
func (m *MockRepository) SetTradeCooldown(ctx context.Context, symbol string, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.CooldownError != nil {
		return m.CooldownError
	}

	m.TradeCooldowns[symbol] = time.Now().Add(ttl)
	return nil
}

// Close implements Repository.
func (m *MockRepository) Close() error {
	return nil
}

// Ping implements Repository.
func (m *MockRepository) Ping(ctx context.Context) error {
	return m.PingError
}

// Reset clears all stored data.
func (m *MockRepository) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.DirectionData = make(map[string]*interfaces.DirectionData)
	m.LiquidationData = make(map[string]*interfaces.LiquidationData)
	m.LiquidationDataFull = make(map[string]*interfaces.LiquidationDataFull)
	m.ExecutionData = make(map[string]*interfaces.ExecutionData)
	m.TradeCooldowns = make(map[string]time.Time)
}
