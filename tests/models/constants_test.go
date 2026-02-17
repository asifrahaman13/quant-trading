package models_test

import (
	"testing"

	"github.com/asifr/quant-trading/internal/models"
)

func TestIsValidDirection(t *testing.T) {
	tests := []struct {
		name      string
		direction string
		expected  bool
	}{
		{
			name:      "bullish is valid",
			direction: models.DirectionBullish,
			expected:  true,
		},
		{
			name:      "bearish is valid",
			direction: models.DirectionBearish,
			expected:  true,
		},
		{
			name:      "ranged is valid",
			direction: models.DirectionRanged,
			expected:  true,
		},
		{
			name:      "unknown is invalid",
			direction: models.DirectionUnknown,
			expected:  false,
		},
		{
			name:      "empty string is invalid",
			direction: "",
			expected:  false,
		},
		{
			name:      "random string is invalid",
			direction: "sideways",
			expected:  false,
		},
		{
			name:      "case sensitive - BULLISH is invalid",
			direction: "BULLISH",
			expected:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := models.IsValidDirection(tt.direction)
			if result != tt.expected {
				t.Errorf("IsValidDirection(%q) = %v, want %v", tt.direction, result, tt.expected)
			}
		})
	}
}

func TestIsValidZoneType(t *testing.T) {
	tests := []struct {
		name     string
		zoneType string
		expected bool
	}{
		{
			name:     "support is valid",
			zoneType: models.ZoneTypeSupport,
			expected: true,
		},
		{
			name:     "resistance is valid",
			zoneType: models.ZoneTypeResistance,
			expected: true,
		},
		{
			name:     "demand is valid",
			zoneType: models.ZoneTypeDemand,
			expected: true,
		},
		{
			name:     "supply is valid",
			zoneType: models.ZoneTypeSupply,
			expected: true,
		},
		{
			name:     "empty string is invalid",
			zoneType: "",
			expected: false,
		},
		{
			name:     "random string is invalid",
			zoneType: "neutral",
			expected: false,
		},
		{
			name:     "case sensitive - SUPPORT is invalid",
			zoneType: "SUPPORT",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := models.IsValidZoneType(tt.zoneType)
			if result != tt.expected {
				t.Errorf("IsValidZoneType(%q) = %v, want %v", tt.zoneType, result, tt.expected)
			}
		})
	}
}

func TestIsBullishZone(t *testing.T) {
	tests := []struct {
		name     string
		zoneType string
		expected bool
	}{
		{
			name:     "support is bullish",
			zoneType: models.ZoneTypeSupport,
			expected: true,
		},
		{
			name:     "demand is bullish",
			zoneType: models.ZoneTypeDemand,
			expected: true,
		},
		{
			name:     "resistance is not bullish",
			zoneType: models.ZoneTypeResistance,
			expected: false,
		},
		{
			name:     "supply is not bullish",
			zoneType: models.ZoneTypeSupply,
			expected: false,
		},
		{
			name:     "empty string is not bullish",
			zoneType: "",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := models.IsBullishZone(tt.zoneType)
			if result != tt.expected {
				t.Errorf("IsBullishZone(%q) = %v, want %v", tt.zoneType, result, tt.expected)
			}
		})
	}
}

func TestIsBearishZone(t *testing.T) {
	tests := []struct {
		name     string
		zoneType string
		expected bool
	}{
		{
			name:     "resistance is bearish",
			zoneType: models.ZoneTypeResistance,
			expected: true,
		},
		{
			name:     "supply is bearish",
			zoneType: models.ZoneTypeSupply,
			expected: true,
		},
		{
			name:     "support is not bearish",
			zoneType: models.ZoneTypeSupport,
			expected: false,
		},
		{
			name:     "demand is not bearish",
			zoneType: models.ZoneTypeDemand,
			expected: false,
		},
		{
			name:     "empty string is not bearish",
			zoneType: "",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := models.IsBearishZone(tt.zoneType)
			if result != tt.expected {
				t.Errorf("IsBearishZone(%q) = %v, want %v", tt.zoneType, result, tt.expected)
			}
		})
	}
}

// Test constants values
func TestDirectionConstants(t *testing.T) {
	if models.DirectionBullish != "bullish" {
		t.Errorf("DirectionBullish = %q, want %q", models.DirectionBullish, "bullish")
	}
	if models.DirectionBearish != "bearish" {
		t.Errorf("DirectionBearish = %q, want %q", models.DirectionBearish, "bearish")
	}
	if models.DirectionRanged != "ranged" {
		t.Errorf("DirectionRanged = %q, want %q", models.DirectionRanged, "ranged")
	}
	if models.DirectionUnknown != "unknown" {
		t.Errorf("DirectionUnknown = %q, want %q", models.DirectionUnknown, "unknown")
	}
}

func TestTradeSideConstants(t *testing.T) {
	if models.TradeSideLong != "long" {
		t.Errorf("TradeSideLong = %q, want %q", models.TradeSideLong, "long")
	}
	if models.TradeSideShort != "short" {
		t.Errorf("TradeSideShort = %q, want %q", models.TradeSideShort, "short")
	}
}

func TestOrderSideConstants(t *testing.T) {
	if models.OrderSideBuy != "buy" {
		t.Errorf("OrderSideBuy = %q, want %q", models.OrderSideBuy, "buy")
	}
	if models.OrderSideSell != "sell" {
		t.Errorf("OrderSideSell = %q, want %q", models.OrderSideSell, "sell")
	}
}

func TestZoneTypeConstants(t *testing.T) {
	if models.ZoneTypeSupport != "support" {
		t.Errorf("ZoneTypeSupport = %q, want %q", models.ZoneTypeSupport, "support")
	}
	if models.ZoneTypeResistance != "resistance" {
		t.Errorf("ZoneTypeResistance = %q, want %q", models.ZoneTypeResistance, "resistance")
	}
	if models.ZoneTypeDemand != "demand" {
		t.Errorf("ZoneTypeDemand = %q, want %q", models.ZoneTypeDemand, "demand")
	}
	if models.ZoneTypeSupply != "supply" {
		t.Errorf("ZoneTypeSupply = %q, want %q", models.ZoneTypeSupply, "supply")
	}
}

func TestFVGTypeConstants(t *testing.T) {
	if models.FVGTypeBullish != "bullish" {
		t.Errorf("FVGTypeBullish = %q, want %q", models.FVGTypeBullish, "bullish")
	}
	if models.FVGTypeBearish != "bearish" {
		t.Errorf("FVGTypeBearish = %q, want %q", models.FVGTypeBearish, "bearish")
	}
}

func TestBreakTypeConstants(t *testing.T) {
	if models.BreakTypeHigherHighBreak != "higher_high_break" {
		t.Errorf("BreakTypeHigherHighBreak = %q, want %q", models.BreakTypeHigherHighBreak, "higher_high_break")
	}
	if models.BreakTypeLowerLowBreak != "lower_low_break" {
		t.Errorf("BreakTypeLowerLowBreak = %q, want %q", models.BreakTypeLowerLowBreak, "lower_low_break")
	}
}
