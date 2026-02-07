# Smart Money Trading UI (Next.js)

The UI lives under `go-scalping/src/ui` and reads:

- **Redis**: directions (Service A) and liquidation/POI zones (Service B)
- **MongoDB**: trade history and analytics (written by Service C when mongodb is enabled)

## Local development

From `go-scalping/src/ui`:

```bash
bun install
bun run dev
```

Then open `http://localhost:3000`.

## Required environment variables

Create `src/ui/.env.local`:

```bash
REDIS_HOST=localhost
REDIS_PORT=6379
REDIS_DB=0

# IMPORTANT: must match `configs/shared.yaml` -> `redis.key_prefix`
# Go default is "smc_go"
REDIS_KEY_PREFIX=smc_go

# MongoDB (used by Trades/Analytics; can still run without it if you avoid those pages)
MONGODB_URI=mongodb://localhost:27017
MONGODB_DB=smart_money_trading
```

## Pages

- `/analytics`: performance/balance
- `/directions`: market direction (bias) per symbol
- `/liquidation`: liquidation/POI zones per symbol
- `/trades`: trade history

## API routes

- `GET /api/directions`: list all `*:direction:*` keys (Redis)
- `GET /api/directions/[symbol]`: direction for a symbol (Redis)
- `GET /api/liquidation`: list all `*:liquidation:*` keys (Redis)
- `GET /api/liquidation/[symbol]`: liquidation zones for a symbol (Redis)
- `GET /api/trades`: trade history (MongoDB, with derived fields for UI)
