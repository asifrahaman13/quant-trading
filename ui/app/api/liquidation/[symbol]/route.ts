import { NextRequest, NextResponse } from "next/server";
import Redis from "ioredis";

const REDIS_HOST = process.env.REDIS_HOST || "localhost";
const REDIS_PORT = parseInt(process.env.REDIS_PORT || "6379");
const REDIS_PASSWORD = process.env.REDIS_PASSWORD || undefined;
const REDIS_DB = parseInt(process.env.REDIS_DB || "0");
// Must match backend `redis.key_prefix` (configs/shared.yaml defaults to "smc_go").
const KEY_PREFIX = process.env.REDIS_KEY_PREFIX || "smc_go";

interface LiquidationZone {
  low: number;
  high: number;
  raw_low?: number;
  raw_high?: number;
  type: string;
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
  direction: any;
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

function getLiquidationKey(symbol: string): string {
  return `${KEY_PREFIX}:liquidation:${symbol}`;
}

function normalizeDirection(dir: any): string {
  if (!dir) return "unknown";
  if (typeof dir === "string") return dir;
  if (typeof dir === "object" && typeof dir.direction === "string")
    return dir.direction;
  return "unknown";
}

export async function GET(
  _request: NextRequest,
  { params }: { params: Promise<{ symbol: string }> }
) {
  const { symbol } = await params;
  const redis = getRedisClient();

  try {
    await redis.connect();

    const key = getLiquidationKey(symbol.toUpperCase());
    const data = await redis.get(key);

    await redis.quit();

    if (!data) {
      return NextResponse.json(
        { error: "Liquidation zones not found for symbol", symbol },
        { status: 404 }
      );
    }

    const parsed = JSON.parse(data) as LiquidationData;
    (parsed as any).direction = normalizeDirection(parsed.direction);
    if (!Array.isArray((parsed as any).liquidation_zones)) {
      (parsed as any).liquidation_zones = [];
    }

    return NextResponse.json(parsed);
  } catch (error) {
    console.error(`Error fetching liquidation for ${symbol}:`, error);
    try {
      await redis.quit();
    } catch {
      // ignore
    }
    return NextResponse.json(
      { error: "Failed to fetch liquidation zones", details: String(error) },
      { status: 500 }
    );
  }
}
