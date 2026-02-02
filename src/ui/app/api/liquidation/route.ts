import { NextRequest, NextResponse } from 'next/server';
import Redis from 'ioredis';

const REDIS_HOST = process.env.REDIS_HOST || 'localhost';
const REDIS_PORT = parseInt(process.env.REDIS_PORT || '6379');
const REDIS_PASSWORD = process.env.REDIS_PASSWORD || undefined;
const REDIS_DB = parseInt(process.env.REDIS_DB || '0');
// Must match backend `redis.key_prefix` (configs/shared.yaml defaults to "smc_go").
const KEY_PREFIX = process.env.REDIS_KEY_PREFIX || 'smc_go';

interface LiquidationZone {
  low: number;
  high: number;
  raw_low?: number;
  raw_high?: number;
  type: string; // support | resistance
  size_percent?: number;
  direction?: string;
  confidence?: number;
  candles_analyzed?: number;
  last_price?: number;
  origin_candle?: {
    timestamp: string;
    open: number;
    high: number;
    low: number;
    close: number;
    volume: number;
  };
}

interface LiquidationData {
  symbol: string;
  direction: any; // string or { direction: string, ... }
  timestamp: string;
  timeframe: string;
  liquidation_zones: LiquidationZone[];
  service_version?: string;
}

function getRedisClient(): Redis {
  return new Redis({
    host: REDIS_HOST,
    port: REDIS_PORT,
    password: REDIS_PASSWORD,
    db: REDIS_DB,
    lazyConnect: true,
  });
}

function normalizeDirection(dir: any): string {
  if (!dir) return 'unknown';
  if (typeof dir === 'string') return dir;
  if (typeof dir === 'object' && typeof dir.direction === 'string') return dir.direction;
  return 'unknown';
}

export async function GET(_request: NextRequest) {
  const redis = getRedisClient();

  try {
    await redis.connect();

    const pattern = `${KEY_PREFIX}:liquidation:*`;
    const keys = await redis.keys(pattern);

    if (keys.length === 0) {
      await redis.quit();
      return NextResponse.json({ liquidations: [], count: 0 });
    }

    const liquidations: LiquidationData[] = [];

    for (const key of keys) {
      const data = await redis.get(key);
      if (!data) continue;
      try {
        const parsed = JSON.parse(data) as LiquidationData;
        // Normalize direction for UI convenience
        (parsed as any).direction = normalizeDirection(parsed.direction);
        // Ensure zones is an array
        if (!Array.isArray((parsed as any).liquidation_zones)) {
          (parsed as any).liquidation_zones = [];
        }
        liquidations.push(parsed);
      } catch (e) {
        console.error(`Failed to parse liquidation data for key ${key}:`, e);
      }
    }

    liquidations.sort((a, b) => a.symbol.localeCompare(b.symbol));

    await redis.quit();

    return NextResponse.json({
      liquidations,
      count: liquidations.length,
    });
  } catch (error) {
    console.error('Error fetching liquidation zones:', error);
    try {
      await redis.quit();
    } catch {
      // ignore
    }
    return NextResponse.json(
      { error: 'Failed to fetch liquidation zones', details: String(error) },
      { status: 500 }
    );
  }
}

