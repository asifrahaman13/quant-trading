package order_manager_test

import (
	"testing"
	"time"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/services/order_manager"
)

// createTestLogger creates a logger for testing
func createTestLogger() *logger.Logger {
	return logger.New(logger.Config{
		Name:    "test",
		Level:   "error",
		Console: false,
	})
}

// =============================================================================
// CHOCH Exit Calculator Tests
// =============================================================================

func TestCHOCHExitCalculator_LongPosition_NoCHOCH(t *testing.T) {
	cfg := config.CHOCHExitConfig{
		SwingLookback: 2,
	}
	log := createTestLogger()
	calc := order_manager.NewCHOCHExitCalculator(cfg, nil, nil, log)

	// Create candles with bullish structure (no CHOCH)
	candles := createBullishTrendCandles(30)
	entryTime := candles[5].Timestamp

	result, err := calc.CheckCHOCHExit(nil, "BTCUSDT", "BTCUSDT", models.TradeSideLong, 100.0, entryTime, candles)

	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	if result.ShouldExit {
		t.Error("Expected no exit signal in bullish trend")
	}
}

func TestCHOCHExitCalculator_LongPosition_WithCHOCH(t *testing.T) {
	cfg := config.CHOCHExitConfig{
		SwingLookback: 0, // Disable swing validation for test
	}
	log := createTestLogger()
	calc := order_manager.NewCHOCHExitCalculator(cfg, nil, nil, log)

	// Create candles with bullish structure then bearish CHOCH
	candles := createLongPositionWithCHOCH()
	entryTime := candles[5].Timestamp

	result, err := calc.CheckCHOCHExit(nil, "BTCUSDT", "BTCUSDT", models.TradeSideLong, 100.0, entryTime, candles)

	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	if !result.ShouldExit {
		t.Error("Expected exit signal when CHOCH occurs")
	}
	if result.InternalLevel == 0 {
		t.Error("Expected internal level to be set")
	}
}

func TestCHOCHExitCalculator_ShortPosition_NoCHOCH(t *testing.T) {
	cfg := config.CHOCHExitConfig{
		SwingLookback: 2,
	}
	log := createTestLogger()
	calc := order_manager.NewCHOCHExitCalculator(cfg, nil, nil, log)

	// Create candles with bearish structure (no CHOCH)
	candles := createBearishTrendCandles(30)
	entryTime := candles[5].Timestamp

	result, err := calc.CheckCHOCHExit(nil, "BTCUSDT", "BTCUSDT", models.TradeSideShort, 100.0, entryTime, candles)

	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	if result.ShouldExit {
		t.Error("Expected no exit signal in bearish trend")
	}
}

func TestCHOCHExitCalculator_ShortPosition_WithCHOCH(t *testing.T) {
	cfg := config.CHOCHExitConfig{
		SwingLookback: 0,
	}
	log := createTestLogger()
	calc := order_manager.NewCHOCHExitCalculator(cfg, nil, nil, log)

	// Create candles with bearish structure then bullish CHOCH
	candles := createShortPositionWithCHOCH()
	entryTime := candles[5].Timestamp

	result, err := calc.CheckCHOCHExit(nil, "BTCUSDT", "BTCUSDT", models.TradeSideShort, 100.0, entryTime, candles)

	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	if !result.ShouldExit {
		t.Error("Expected exit signal when CHOCH occurs")
	}
}

func TestCHOCHExitCalculator_InsufficientCandles(t *testing.T) {
	cfg := config.CHOCHExitConfig{}
	log := createTestLogger()
	calc := order_manager.NewCHOCHExitCalculator(cfg, nil, nil, log)

	candles := createTestCandles(5) // Too few
	entryTime := time.Now()

	result, err := calc.CheckCHOCHExit(nil, "BTCUSDT", "BTCUSDT", models.TradeSideLong, 100.0, entryTime, candles)

	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	if result.ShouldExit {
		t.Error("Expected no exit with insufficient candles")
	}
}

func TestCHOCHExitCalculator_InsufficientBOS(t *testing.T) {
	cfg := config.CHOCHExitConfig{
		SwingLookback: 0,
	}
	log := createTestLogger()
	calc := order_manager.NewCHOCHExitCalculator(cfg, nil, nil, log)

	// Create flat candles with no BOS
	candles := createFlatCandles(20)
	entryTime := candles[0].Timestamp

	result, err := calc.CheckCHOCHExit(nil, "BTCUSDT", "BTCUSDT", models.TradeSideLong, 100.0, entryTime, candles)

	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	if result.ShouldExit {
		t.Error("Expected no exit with insufficient BOS")
	}
	if result.BOSCount >= 2 {
		t.Errorf("Expected less than 2 BOS, got %d", result.BOSCount)
	}
}

// =============================================================================
// BOS Chain Building Tests
// =============================================================================

func TestCHOCHExitCalculator_BOSChain_RequiresClose(t *testing.T) {
	cfg := config.CHOCHExitConfig{
		SwingLookback: 0,
	}
	log := createTestLogger()
	calc := order_manager.NewCHOCHExitCalculator(cfg, nil, nil, log)

	// Create candles where wick breaks level but close doesn't
	candles := createWickOnlyBreakCandles()
	entryTime := candles[0].Timestamp

	result, err := calc.CheckCHOCHExit(nil, "BTCUSDT", "BTCUSDT", models.TradeSideLong, 100.0, entryTime, candles)

	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	// BOS should require close, not just wick
	t.Logf("BOS count with wick-only breaks: %d", result.BOSCount)
}

func TestCHOCHExitCalculator_BOSChain_Extension(t *testing.T) {
	cfg := config.CHOCHExitConfig{
		SwingLookback: 0,
	}
	log := createTestLogger()
	calc := order_manager.NewCHOCHExitCalculator(cfg, nil, nil, log)

	// Create candles with extended BOS (consecutive higher highs)
	candles := createExtendedBOSCandles()
	entryTime := candles[0].Timestamp

	result, err := calc.CheckCHOCHExit(nil, "BTCUSDT", "BTCUSDT", models.TradeSideLong, 100.0, entryTime, candles)

	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	t.Logf("BOS count with extension: %d, Last BOS idx: %d", result.BOSCount, result.LastBOSIdx)
}

// =============================================================================
// Internal Level Tests
// =============================================================================

func TestCHOCHExitCalculator_InternalLevel_Long(t *testing.T) {
	cfg := config.CHOCHExitConfig{
		SwingLookback: 0,
	}
	log := createTestLogger()
	calc := order_manager.NewCHOCHExitCalculator(cfg, nil, nil, log)

	candles := createLongPositionWithCHOCH()
	entryTime := candles[5].Timestamp

	result, err := calc.CheckCHOCHExit(nil, "BTCUSDT", "BTCUSDT", models.TradeSideLong, 100.0, entryTime, candles)

	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	// For long position, internal level should be the LOW between BOS
	if result.InternalLevel <= 0 {
		t.Error("Expected positive internal level for long position")
	}
}

func TestCHOCHExitCalculator_InternalLevel_Short(t *testing.T) {
	cfg := config.CHOCHExitConfig{
		SwingLookback: 0,
	}
	log := createTestLogger()
	calc := order_manager.NewCHOCHExitCalculator(cfg, nil, nil, log)

	candles := createShortPositionWithCHOCH()
	entryTime := candles[5].Timestamp

	result, err := calc.CheckCHOCHExit(nil, "BTCUSDT", "BTCUSDT", models.TradeSideShort, 100.0, entryTime, candles)

	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	// For short position, internal level should be the HIGH between BOS
	if result.InternalLevel <= 0 {
		t.Error("Expected positive internal level for short position")
	}
}

// =============================================================================
// Swing Validation Tests
// =============================================================================

func TestCHOCHExitCalculator_SwingValidation(t *testing.T) {
	cfg := config.CHOCHExitConfig{
		SwingLookback: 3, // Enable swing validation
	}
	log := createTestLogger()
	calc := order_manager.NewCHOCHExitCalculator(cfg, nil, nil, log)

	candles := createBullishTrendCandles(50)
	entryTime := candles[5].Timestamp

	result, err := calc.CheckCHOCHExit(nil, "BTCUSDT", "BTCUSDT", models.TradeSideLong, 100.0, entryTime, candles)

	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	// With swing validation, BOS count may be lower
	t.Logf("BOS count with swing validation: %d", result.BOSCount)
}

// =============================================================================
// Edge Cases
// =============================================================================

func TestCHOCHExitCalculator_EntryAtStart(t *testing.T) {
	cfg := config.CHOCHExitConfig{
		SwingLookback: 0,
	}
	log := createTestLogger()
	calc := order_manager.NewCHOCHExitCalculator(cfg, nil, nil, log)

	candles := createBullishTrendCandles(20)
	entryTime := candles[0].Timestamp // Entry at first candle

	result, err := calc.CheckCHOCHExit(nil, "BTCUSDT", "BTCUSDT", models.TradeSideLong, 100.0, entryTime, candles)

	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	t.Logf("Result with entry at start: ShouldExit=%v, BOSCount=%d", result.ShouldExit, result.BOSCount)
}

func TestCHOCHExitCalculator_EntryNotFound(t *testing.T) {
	cfg := config.CHOCHExitConfig{
		SwingLookback: 0,
	}
	log := createTestLogger()
	calc := order_manager.NewCHOCHExitCalculator(cfg, nil, nil, log)

	candles := createBullishTrendCandles(20)
	entryTime := time.Now().Add(-24 * time.Hour) // Entry time before all candles

	result, err := calc.CheckCHOCHExit(nil, "BTCUSDT", "BTCUSDT", models.TradeSideLong, 100.0, entryTime, candles)

	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	// Should still work with fallback to closest candle
	t.Logf("Result with entry not found: ShouldExit=%v, BOSCount=%d", result.ShouldExit, result.BOSCount)
}

func TestCHOCHExitCalculator_NoBOSBetweenPair(t *testing.T) {
	cfg := config.CHOCHExitConfig{
		SwingLookback: 0,
	}
	log := createTestLogger()
	calc := order_manager.NewCHOCHExitCalculator(cfg, nil, nil, log)

	// Create candles where BOS are adjacent (no candles between)
	candles := createAdjacentBOSCandles()
	entryTime := candles[0].Timestamp

	result, err := calc.CheckCHOCHExit(nil, "BTCUSDT", "BTCUSDT", models.TradeSideLong, 100.0, entryTime, candles)

	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	// Should handle gracefully
	t.Logf("Result with adjacent BOS: ShouldExit=%v, BOSCount=%d", result.ShouldExit, result.BOSCount)
}

// =============================================================================
// Helper Functions
// =============================================================================

func createTestCandles(n int) []models.Candle {
	candles := make([]models.Candle, n)
	baseTime := time.Now()
	price := 100.0

	for i := 0; i < n; i++ {
		candles[i] = models.Candle{
			Timestamp: baseTime.Add(time.Duration(i) * 5 * time.Minute),
			Open:      price,
			High:      price + 1,
			Low:       price - 1,
			Close:     price + 0.5,
			Volume:    1000,
		}
		price += 0.5
	}
	return candles
}

func createBullishTrendCandles(n int) []models.Candle {
	candles := make([]models.Candle, n)
	baseTime := time.Now()
	price := 100.0

	for i := 0; i < n; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * 5 * time.Minute)
		candles[i].Volume = 1000

		// Create higher highs
		if i > 0 && i%5 == 0 {
			price += 3.0 // BOS - new high
		} else {
			price += 0.5
		}

		candles[i].Open = price - 0.5
		candles[i].High = price + 1.0
		candles[i].Low = price - 1.5
		candles[i].Close = price
	}
	return candles
}

func createBearishTrendCandles(n int) []models.Candle {
	candles := make([]models.Candle, n)
	baseTime := time.Now()
	price := 150.0

	for i := 0; i < n; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * 5 * time.Minute)
		candles[i].Volume = 1000

		// Create lower lows
		if i > 0 && i%5 == 0 {
			price -= 3.0 // BOS - new low
		} else {
			price -= 0.5
		}

		candles[i].Open = price + 0.5
		candles[i].High = price + 1.5
		candles[i].Low = price - 1.0
		candles[i].Close = price
	}
	return candles
}

func createLongPositionWithCHOCH() []models.Candle {
	baseTime := time.Now()
	candles := make([]models.Candle, 40)
	price := 100.0

	for i := 0; i < 40; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * 5 * time.Minute)
		candles[i].Volume = 1000

		if i < 10 {
			// Initial bullish structure
			price += 1.0
			candles[i].Open = price - 0.5
			candles[i].High = price + 0.5
			candles[i].Low = price - 1.0
			candles[i].Close = price
		} else if i < 15 {
			// First BOS - higher high
			price += 2.0
			candles[i].Open = price - 1.5
			candles[i].High = price + 0.5
			candles[i].Low = price - 2.0
			candles[i].Close = price
		} else if i < 20 {
			// Pullback (internal level forms here)
			price -= 0.8
			candles[i].Open = price + 0.5
			candles[i].High = price + 1.0
			candles[i].Low = price - 0.5
			candles[i].Close = price
		} else if i < 25 {
			// Second BOS - higher high
			price += 2.5
			candles[i].Open = price - 2.0
			candles[i].High = price + 0.5
			candles[i].Low = price - 2.5
			candles[i].Close = price
		} else if i < 30 {
			// Another pullback
			price -= 0.5
			candles[i].Open = price + 0.3
			candles[i].High = price + 0.8
			candles[i].Low = price - 0.3
			candles[i].Close = price
		} else {
			// CHOCH - break below internal low
			price -= 2.0
			candles[i].Open = price + 1.5
			candles[i].High = price + 2.0
			candles[i].Low = price - 0.5
			candles[i].Close = price // Close below internal low
		}
	}
	return candles
}

func createShortPositionWithCHOCH() []models.Candle {
	baseTime := time.Now()
	candles := make([]models.Candle, 40)
	price := 150.0

	for i := 0; i < 40; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * 5 * time.Minute)
		candles[i].Volume = 1000

		if i < 10 {
			// Initial bearish structure
			price -= 1.0
			candles[i].Open = price + 0.5
			candles[i].High = price + 1.0
			candles[i].Low = price - 0.5
			candles[i].Close = price
		} else if i < 15 {
			// First BOS - lower low
			price -= 2.0
			candles[i].Open = price + 1.5
			candles[i].High = price + 2.0
			candles[i].Low = price - 0.5
			candles[i].Close = price
		} else if i < 20 {
			// Pullback (internal level forms here)
			price += 0.8
			candles[i].Open = price - 0.5
			candles[i].High = price + 0.5
			candles[i].Low = price - 1.0
			candles[i].Close = price
		} else if i < 25 {
			// Second BOS - lower low
			price -= 2.5
			candles[i].Open = price + 2.0
			candles[i].High = price + 2.5
			candles[i].Low = price - 0.5
			candles[i].Close = price
		} else if i < 30 {
			// Another pullback
			price += 0.5
			candles[i].Open = price - 0.3
			candles[i].High = price + 0.3
			candles[i].Low = price - 0.8
			candles[i].Close = price
		} else {
			// CHOCH - break above internal high
			price += 2.0
			candles[i].Open = price - 1.5
			candles[i].High = price + 0.5
			candles[i].Low = price - 2.0
			candles[i].Close = price // Close above internal high
		}
	}
	return candles
}

func createFlatCandles(n int) []models.Candle {
	candles := make([]models.Candle, n)
	baseTime := time.Now()
	price := 100.0

	for i := 0; i < n; i++ {
		candles[i] = models.Candle{
			Timestamp: baseTime.Add(time.Duration(i) * 5 * time.Minute),
			Open:      price,
			High:      price + 0.1,
			Low:       price - 0.1,
			Close:     price,
			Volume:    1000,
		}
	}
	return candles
}

func createWickOnlyBreakCandles() []models.Candle {
	baseTime := time.Now()
	candles := make([]models.Candle, 30)
	price := 100.0

	for i := 0; i < 30; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * 5 * time.Minute)
		candles[i].Volume = 1000

		if i == 15 {
			// Wick breaks above but close doesn't
			candles[i].Open = price
			candles[i].High = price + 10 // Wick breaks
			candles[i].Low = price - 1
			candles[i].Close = price + 0.5 // Close doesn't break
		} else {
			candles[i].Open = price
			candles[i].High = price + 1
			candles[i].Low = price - 1
			candles[i].Close = price + 0.5
			price += 0.3
		}
	}
	return candles
}

func createExtendedBOSCandles() []models.Candle {
	baseTime := time.Now()
	candles := make([]models.Candle, 30)
	price := 100.0

	for i := 0; i < 30; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * 5 * time.Minute)
		candles[i].Volume = 1000

		if i >= 10 && i <= 15 {
			// Consecutive higher highs (extended BOS)
			price += 2.0
			candles[i].Open = price - 1.5
			candles[i].High = price + 0.5
			candles[i].Low = price - 2.0
			candles[i].Close = price
		} else {
			candles[i].Open = price
			candles[i].High = price + 1
			candles[i].Low = price - 1
			candles[i].Close = price + 0.5
			price += 0.3
		}
	}
	return candles
}

func createAdjacentBOSCandles() []models.Candle {
	baseTime := time.Now()
	candles := make([]models.Candle, 20)
	price := 100.0

	for i := 0; i < 20; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * 5 * time.Minute)
		candles[i].Volume = 1000

		if i == 10 || i == 11 {
			// Adjacent BOS (no candles between)
			price += 3.0
			candles[i].Open = price - 2.5
			candles[i].High = price + 0.5
			candles[i].Low = price - 3.0
			candles[i].Close = price
		} else {
			candles[i].Open = price
			candles[i].High = price + 1
			candles[i].Low = price - 1
			candles[i].Close = price + 0.5
			price += 0.3
		}
	}
	return candles
}

// =============================================================================
// Benchmark Tests
// =============================================================================

func BenchmarkCHOCHExitCalculator(b *testing.B) {
	cfg := config.CHOCHExitConfig{
		SwingLookback: 2,
	}
	log := logger.New(logger.Config{
		Name:    "bench",
		Level:   "error",
		Console: false,
	})
	calc := order_manager.NewCHOCHExitCalculator(cfg, nil, nil, log)

	candles := createBullishTrendCandles(100)
	entryTime := candles[5].Timestamp

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		calc.CheckCHOCHExit(nil, "BTCUSDT", "BTCUSDT", models.TradeSideLong, 100.0, entryTime, candles)
	}
}

func BenchmarkCHOCHExitCalculator_LargeDataset(b *testing.B) {
	cfg := config.CHOCHExitConfig{
		SwingLookback: 3,
	}
	log := logger.New(logger.Config{
		Name:    "bench",
		Level:   "error",
		Console: false,
	})
	calc := order_manager.NewCHOCHExitCalculator(cfg, nil, nil, log)

	candles := createBullishTrendCandles(500)
	entryTime := candles[5].Timestamp

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		calc.CheckCHOCHExit(nil, "BTCUSDT", "BTCUSDT", models.TradeSideLong, 100.0, entryTime, candles)
	}
}
