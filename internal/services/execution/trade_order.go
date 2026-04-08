package execution

import (
	"context"

	"github.com/asifr/quant-trading/internal/models"
)

func (s *Service) directionToOrderSide(direction string) string {
	if direction == models.TradeSideShort || direction == models.DirectionBearish {
		return "sell"
	}
	return "buy"
}

func (s *Service) orderPriceForType(entry float64) float64 {
	if s.config.OrderType == "market" {
		return 0
	}
	return entry
}

func (s *Service) placeOrder(ctx context.Context, symbol string, plan tradePlan) (orderID string, err error) {
	price := s.orderPriceForType(plan.Entry)
	resp, err := s.api.PlaceOrder(ctx, symbol, price, plan.Side, s.config.OrderType, plan.Quantity, plan.StopLoss, plan.TakeProfit, s.config.Leverage)
	if err != nil {
		return "", err
	}
	return resp.GetOrderID(), nil
}
