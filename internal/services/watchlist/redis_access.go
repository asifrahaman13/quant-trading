package watchlist

import (
	"context"
	"encoding/json"

	"github.com/asifr/quant-trading/internal/models"
)

// getLiquidationFull retrieves liquidation data from Redis.
func (s *Service) getLiquidationFull(ctx context.Context, symbol string) (*models.LiquidationCacheDataFull, error) {
	key := s.redis.BuildKey(models.RedisNSLiquidation, symbol)
	data, err := s.redis.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	if data == "" {
		return nil, nil
	}
	var result models.LiquidationCacheDataFull
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// getActiveLiquidationSymbols returns all symbols with active liquidation zones.
func (s *Service) getActiveLiquidationSymbols(ctx context.Context) ([]string, error) {
	pattern := s.redis.BuildKey(models.RedisNSLiquidation, "*")
	keys, err := s.redis.Keys(ctx, pattern)
	if err != nil {
		return nil, err
	}

	prefix := s.redis.BuildKey(models.RedisNSLiquidation) + ":"
	var symbols []string
	for _, key := range keys {
		if len(key) > len(prefix) {
			symbols = append(symbols, key[len(prefix):])
		}
	}
	return symbols, nil
}
