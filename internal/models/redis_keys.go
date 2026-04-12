package models

// Redis key namespaces used with RedisRepository.BuildKey(...).
// Keep these centralized to avoid hardcoded strings across services.
const (
	RedisNSDirection       = "direction"
	RedisNSLiquidation     = "liquidation"
	RedisNSWatchlist       = "watchlist"
	RedisNSExecution       = "execution"
	RedisNSExecutionVP     = "execution_vp"
	RedisNSTrade           = "trade"
	RedisNSWatcherCooldown = "watcher_cooldown"
)
