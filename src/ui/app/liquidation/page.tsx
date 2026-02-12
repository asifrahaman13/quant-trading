'use client';

import { Fragment, useEffect, useMemo, useState } from 'react';
import ChartModalLiquidation from '../components/ChartModalLiquidation';
import { ToastContainer, useToast } from '../components/Toast';
import { formatPriceWithPrecision, formatPercentage } from '../utils/precision';
import { getLiquidationData, runLiquidationAnalysis as apiRunLiquidationAnalysis } from '../lib/api';

interface LiquidationZone {
  low: number;
  high: number;
  raw_low?: number;
  raw_high?: number;
  type: string; // support | resistance
  size_percent?: number;
  confidence?: number;
  candles_analyzed?: number;
  last_price?: number;
  origin_candle?: {
    timestamp: string;
  };
}

interface DirectionInfo {
  candles_analyzed: number;
  direction: string;
  filtered_highs: Array<{ index: number; price: number }>;
  filtered_lows: Array<{ index: number; price: number }>;
  manual_override?: boolean;
  override_timestamp?: string;
}

interface LiquidationData {
  symbol: string;
  direction: DirectionInfo | string | null | undefined;
  timestamp: string;
  timeframe: string;
  liquidation_zones: LiquidationZone[];
  service_version?: string;
  current_price?: number;
  nearest_support?: ZoneDistance;
  nearest_resistance?: ZoneDistance;
}

interface ZoneDistance {
  type: string;           // support | resistance
  distance: number;       // absolute price distance
  distance_pct: number;   // percentage distance
  zone_low: number;
  zone_high: number;
}

export default function LiquidationPage() {
  const [items, setItems] = useState<LiquidationData[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const [query, setQuery] = useState('');
  const [selectedSymbol, setSelectedSymbol] = useState<string | null>(null);
  
  // Service control states
  const [runningLiquidation, setRunningLiquidation] = useState(false);

  // Toast system
  const { toasts, showSuccess, showError, hideToast } = useToast();

  const fetchLiquidations = async () => {
    try {
      setLoading(true);
      const data = await getLiquidationData();
      setItems(data.liquidations || []);
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Unknown error');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    fetchLiquidations();
    const interval = setInterval(fetchLiquidations, 30000);
    return () => clearInterval(interval);
  }, []);

  const filtered = useMemo(() => {
    const q = query.trim().toUpperCase();
    if (!q) return items;
    return items.filter((x) => x.symbol.toUpperCase().includes(q));
  }, [items, query]);

  const totals = useMemo(() => {
    const totalSymbols = filtered.length;
    const totalZones = filtered.reduce((acc, x) => acc + (x.liquidation_zones?.length || 0), 0);
    const supportZones = filtered.reduce(
      (acc, x) => acc + (x.liquidation_zones || []).filter((z) => z.type === 'support').length,
      0
    );
    const resistanceZones = filtered.reduce(
      (acc, x) => acc + (x.liquidation_zones || []).filter((z) => z.type === 'resistance').length,
      0
    );
    
    // Calculate average distance to nearest zones
    const symbolsWithDistances = filtered.filter(x => 
      x.current_price && (x.nearest_support || x.nearest_resistance)
    );
    
    let avgDistance = 0;
    if (symbolsWithDistances.length > 0) {
      const totalDistance = symbolsWithDistances.reduce((acc, x) => {
        // Get the minimum distance between support and resistance
        const supportDist = x.nearest_support?.distance_pct || Infinity;
        const resistanceDist = x.nearest_resistance?.distance_pct || Infinity;
        const minDistance = Math.min(supportDist, resistanceDist);
        return acc + (minDistance === Infinity ? 0 : minDistance);
      }, 0);
      avgDistance = totalDistance / symbolsWithDistances.length;
    }
    
    return { 
      totalSymbols, 
      totalZones, 
      supportZones, 
      resistanceZones, 
      avgDistance: avgDistance > 0 ? avgDistance : null,
      symbolsWithPrice: symbolsWithDistances.length 
    };
  }, [filtered]);

  const formatTimestamp = (timestamp: string) => {
    try {
      return new Date(timestamp).toLocaleString();
    } catch {
      return timestamp;
    }
  };

  const timeSince = (timestamp: string) => {
    try {
      const d = new Date(timestamp);
      const diffMs = Date.now() - d.getTime();
      const mins = Math.floor(diffMs / 60000);
      const hrs = Math.floor(mins / 60);
      const days = Math.floor(hrs / 24);
      if (days > 0) return `${days}d ago`;
      if (hrs > 0) return `${hrs}h ago`;
      if (mins > 0) return `${mins}m ago`;
      return 'just now';
    } catch {
      return '';
    }
  };

  const zoneBadge = (type: string) => {
    const t = (type || '').toLowerCase();
    if (t === 'support') return 'text-emerald-400 bg-emerald-500/10 border-emerald-500/30';
    if (t === 'resistance') return 'text-red-400 bg-red-500/10 border-red-500/30';
    return 'text-slate-400 bg-slate-500/10 border-slate-500/30';
  };

  const getDirectionString = (direction: DirectionInfo | string | null | undefined): string => {
    if (typeof direction === 'string') {
      return direction;
    } else if (direction && typeof direction === 'object' && direction.direction) {
      return direction.direction;
    }
    return 'unknown';
  };

  const getDirectionIcon = (direction: DirectionInfo | string | null | undefined): string => {
    const directionStr = getDirectionString(direction);
    
    switch (directionStr.toLowerCase()) {
      case 'bullish':
        return '↑';
      case 'bearish':
        return '↓';
      case 'ranged':
        return '↔';
      default:
        return '?';
    }
  };

  const getDirectionColor = (direction: DirectionInfo | string | null | undefined) => {
    const directionStr = getDirectionString(direction);
    
    switch (directionStr.toLowerCase()) {
      case 'bullish':
        return 'text-emerald-400 bg-emerald-500/10 border-emerald-500/30';
      case 'bearish':
        return 'text-red-400 bg-red-500/10 border-red-500/30';
      case 'ranged':
        return 'text-amber-400 bg-amber-500/10 border-amber-500/30';
      case 'unknown':
        return 'text-purple-400 bg-purple-500/10 border-purple-500/30';
      default:
        return 'text-slate-400 bg-slate-500/10 border-slate-500/30';
    }
  };

  // Service control function
  const runLiquidationAnalysis = async () => {
    try {
      setRunningLiquidation(true);
      const result = await apiRunLiquidationAnalysis();
      
      if (result.success) {
        // Refresh liquidations after analysis
        await fetchLiquidations();
        showSuccess('Liquidation analysis completed successfully! 💧');
      } else {
        showError(`Liquidation analysis failed: ${result.message}`);
      }
    } catch (error) {
      console.error('Liquidation analysis error:', error);
      showError('Failed to run liquidation analysis');
    } finally {
      setRunningLiquidation(false);
    }
  };

  return (
    <div className="min-h-screen bg-slate-950">
      <div className="fixed inset-0 bg-gradient-to-br from-blue-600/5 via-transparent to-purple-600/5 pointer-events-none" />

      <div className="relative w-full px-6 py-6">
        <div className="mb-8">
          <h1 className="text-3xl font-bold bg-gradient-to-r from-white to-slate-400 bg-clip-text text-transparent mb-2">
            Liquidation Zones
          </h1>
          <p className="text-slate-500">
            Zones published by Service B (support/resistance POIs). Auto-refreshes every 30s.
          </p>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-5 gap-4 mb-8">
          <div className="bg-slate-900/50 border border-slate-800 rounded-xl p-4">
            <div className="text-slate-400 text-sm mb-1">Symbols</div>
            <div className="text-2xl font-bold text-white">{totals.totalSymbols}</div>
          </div>
          <div className="bg-slate-900/50 border border-slate-800 rounded-xl p-4">
            <div className="text-slate-400 text-sm mb-1">Total Zones</div>
            <div className="text-2xl font-bold text-white">{totals.totalZones}</div>
          </div>
          <div className="bg-slate-900/50 border border-emerald-800/30 rounded-xl p-4">
            <div className="text-emerald-400 text-sm mb-1">Support</div>
            <div className="text-2xl font-bold text-emerald-400">{totals.supportZones}</div>
          </div>
          <div className="bg-slate-900/50 border border-red-800/30 rounded-xl p-4">
            <div className="text-red-400 text-sm mb-1">Resistance</div>
            <div className="text-2xl font-bold text-red-400">{totals.resistanceZones}</div>
          </div>
          <div className="bg-slate-900/50 border border-blue-800/30 rounded-xl p-4">
            <div className="text-blue-400 text-sm mb-1">Avg Distance</div>
            <div className="text-lg font-bold text-blue-400">
              {totals.avgDistance ? `${totals.avgDistance.toFixed(2)}%` : '—'}
            </div>
            <div className="text-xs text-slate-500 mt-1">
              {totals.symbolsWithPrice || 0} symbols
            </div>
          </div>
        </div>

        <div className="mb-4 flex flex-col md:flex-row md:items-center md:justify-between gap-3">
          <div className="flex flex-wrap gap-3 items-center">
            <button
              onClick={fetchLiquidations}
              disabled={loading}
              className="px-4 py-2 bg-blue-600 hover:bg-blue-700 disabled:bg-slate-700 text-white rounded-lg text-sm font-medium transition-colors cursor-pointer disabled:cursor-not-allowed"
            >
              {loading ? 'Loading...' : 'Refresh'}
            </button>

            <button
              onClick={runLiquidationAnalysis}
              disabled={runningLiquidation}
              className="px-4 py-2 bg-purple-600 hover:bg-purple-700 disabled:bg-slate-700 text-white rounded-lg text-sm font-medium transition-colors cursor-pointer disabled:cursor-not-allowed flex items-center gap-2"
            >
              {runningLiquidation ? (
                <>
                  <div className="animate-spin w-4 h-4 border-2 border-white border-t-transparent rounded-full"></div>
                  Running Analysis...
                </>
              ) : (
                <>
                  🔄 Run Liquidation Analysis
                </>
              )}
            </button>

            <div className="text-slate-500 text-sm">Auto-refreshes every 30s</div>
          </div>

          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Filter by symbol (e.g. BTC)"
            className="w-full md:w-80 px-3 py-2 bg-slate-900/60 border border-slate-800 rounded-lg text-slate-200 placeholder:text-slate-500 focus:outline-none focus:ring-2 focus:ring-blue-600/40"
          />
        </div>

        {error && (
          <div className="mb-4 p-4 bg-red-500/10 border border-red-500/30 rounded-xl text-red-400">
            {error}
          </div>
        )}

        <div className="bg-slate-900/50 border border-slate-800 rounded-xl overflow-hidden">
          <div className="overflow-x-auto">
            <table className="w-full">
              <thead>
                <tr className="border-b border-slate-800">
                  <th className="text-left px-4 py-3 text-slate-400 font-medium text-sm w-44">
                    Symbol
                  </th>
                  <th className="text-left px-4 py-3 text-slate-400 font-medium text-sm w-28">
                    Direction
                  </th>
                  <th className="text-left px-4 py-3 text-slate-400 font-medium text-sm w-24">
                    TF
                  </th>
                  <th className="text-left px-4 py-3 text-slate-400 font-medium text-sm w-24">
                    Zones
                  </th>
                  <th className="text-left px-4 py-3 text-slate-400 font-medium text-sm w-28">
                    Status
                  </th>
                  <th className="text-left px-4 py-3 text-slate-400 font-medium text-sm w-32">
                    Distance
                  </th>
                  <th className="text-left px-4 py-3 text-slate-400 font-medium text-sm w-48">
                    Last Updated
                  </th>
                  <th className="text-center px-4 py-3 text-slate-400 font-medium text-sm w-20">
                    Chart
                  </th>
                  <th className="text-right px-4 py-3 text-slate-400 font-medium text-sm w-24">
                    Details
                  </th>
                </tr>
              </thead>
              <tbody>
                {loading && filtered.length === 0 ? (
                  <tr>
                    <td colSpan={9} className="px-4 py-8 text-center text-slate-500">
                      Loading zones...
                    </td>
                  </tr>
                ) : filtered.length === 0 ? (
                  <tr>
                    <td colSpan={9} className="px-4 py-8 text-center text-slate-500">
                      No liquidation zones found. Make sure Service B is running and publishing zones.
                    </td>
                  </tr>
                ) : (
                  filtered.map((x) => {
                    const zones = x.liquidation_zones || [];
                    const isOpen = !!expanded[x.symbol];
                    return (
                      <Fragment key={x.symbol}>
                        <tr
                          className="border-b border-slate-800/50 hover:bg-slate-800/30 transition-colors"
                        >
                          <td className="px-4 py-3">
                            <span className="font-mono text-white font-medium">{x.symbol}</span>
                          </td>
                          <td className="px-4 py-3">
                            <span 
                              className={`px-3 py-1 rounded-lg text-xs font-medium border whitespace-nowrap ${getDirectionColor(x.direction)}`}
                            >
                              {getDirectionIcon(x.direction)} {getDirectionString(x.direction).toLowerCase()}
                            </span>
                          </td>
                          <td className="px-4 py-3 text-slate-400">{x.timeframe}</td>
                          <td className="px-4 py-3 text-slate-400">
                            <div className="flex items-center gap-2">
                              <span>{zones.length}</span>
                              {(x as any).manual_override && (
                                <span className="px-1 py-0.5 bg-blue-600/20 border border-blue-500/30 text-blue-400 rounded text-xs font-medium">
                                  Manual
                                </span>
                              )}
                              {(x as any).service_version === "Manual_Edit" && (
                                <span className="px-1 py-0.5 bg-green-600/20 border border-green-500/30 text-green-400 rounded text-xs font-medium">
                                  Edited
                                </span>
                              )}
                            </div>
                          </td>
                          <td className="px-4 py-3">
                            <div className="flex items-center gap-2">
                              {(x as any).locked ? (
                                <span className="px-2 py-1 bg-green-600/20 border border-green-500/30 text-green-400 rounded text-xs font-medium flex items-center gap-1">
                                  🔒 Verified
                                </span>
                              ) : (
                                <span className="px-2 py-1 bg-yellow-600/20 border border-yellow-500/30 text-yellow-400 rounded text-xs font-medium flex items-center gap-1">
                                  🔓 Unverified
                                </span>
                              )}
                            </div>
                          </td>
                          <td className="px-4 py-3">
                            <div className="space-y-1">
                              {/* Current Price */}
                              {x.current_price && (
                                <div className="text-xs text-slate-400">
                                  Current: {formatPriceWithPrecision(x.current_price, x.symbol)}
                                </div>
                              )}
                              {/* Nearest Support Distance */}
                              {x.nearest_support && (
                                <div className="flex items-center gap-1">
                                  <span className="text-xs text-emerald-400">S:</span>
                                  <span className="text-xs text-slate-300">
                                    {x.nearest_support.distance_pct.toFixed(2)}%
                                  </span>
                                  <span className="text-xs text-slate-500">
                                    ({formatPriceWithPrecision(x.nearest_support.distance, x.symbol)})
                                  </span>
                                </div>
                              )}
                              {/* Nearest Resistance Distance */}
                              {x.nearest_resistance && (
                                <div className="flex items-center gap-1">
                                  <span className="text-xs text-red-400">R:</span>
                                  <span className="text-xs text-slate-300">
                                    {x.nearest_resistance.distance_pct.toFixed(2)}%
                                  </span>
                                  <span className="text-xs text-slate-500">
                                    ({formatPriceWithPrecision(x.nearest_resistance.distance, x.symbol)})
                                  </span>
                                </div>
                              )}
                              {/* No distances available */}
                              {!x.nearest_support && !x.nearest_resistance && (
                                <div className="text-xs text-slate-500">No zones</div>
                              )}
                            </div>
                          </td>
                          <td className="px-4 py-3">
                            <div className="text-slate-400 text-sm">{timeSince(x.timestamp)}</div>
                            <div className="text-slate-600 text-xs">{formatTimestamp(x.timestamp)}</div>
                          </td>
                          <td className="px-4 py-3 text-center">
                            <button
                              onClick={() => setSelectedSymbol(x.symbol)}
                              className="px-3 py-1 bg-blue-600 hover:bg-blue-700 text-white rounded-lg text-xs font-medium transition-colors cursor-pointer"
                            >
                              Chart
                            </button>
                          </td>
                          <td className="px-4 py-3 text-right">
                            <button
                              onClick={() =>
                                setExpanded((p) => ({ ...p, [x.symbol]: !p[x.symbol] }))
                              }
                              className="px-3 py-1 rounded-lg text-xs font-medium border border-slate-700/50 text-slate-300 hover:border-slate-500 hover:text-white transition-colors cursor-pointer"
                            >
                              {isOpen ? 'Hide' : 'Show'}
                            </button>
                          </td>
                        </tr>

                        {isOpen && (
                          <tr className="border-b border-slate-800/50">
                            <td colSpan={9} className="px-4 py-4 bg-slate-950/20">
                              <div className="grid grid-cols-1 lg:grid-cols-2 gap-3">
                                {zones.length === 0 ? (
                                  <div className="text-slate-500 text-sm">No zones for this symbol.</div>
                                ) : (
                                  zones.map((z, idx) => (
                                    <div
                                      key={`${x.symbol}-${idx}`}
                                      className="bg-slate-900/60 border border-slate-800 rounded-xl p-4"
                                    >
                                      <div className="flex items-center justify-between mb-3">
                                        <span
                                          className={`px-2 py-1 rounded-lg text-xs font-medium border ${zoneBadge(
                                            z.type
                                          )}`}
                                        >
                                          {z.type?.toUpperCase() || 'ZONE'}
                                        </span>
                                        <span className="text-slate-500 text-xs">
                                          {z.origin_candle?.timestamp ? `origin: ${z.origin_candle.timestamp}` : ''}
                                        </span>
                                      </div>

                                      <div className="grid grid-cols-2 gap-3">
                                        <div>
                                          <div className="text-slate-500 text-xs mb-1">Low</div>
                                          <div className="font-mono text-white">
                                            {formatPriceWithPrecision(z.low, x.symbol)}
                                          </div>
                                        </div>
                                        <div>
                                          <div className="text-slate-500 text-xs mb-1">High</div>
                                          <div className="font-mono text-white">
                                            {formatPriceWithPrecision(z.high, x.symbol)}
                                          </div>
                                        </div>
                                        <div>
                                          <div className="text-slate-500 text-xs mb-1">Size %</div>
                                          <div className="text-slate-300">
                                            {typeof z.size_percent === 'number' ? formatPercentage(z.size_percent) : '—'}
                                          </div>
                                        </div>
                                        <div>
                                          <div className="text-slate-500 text-xs mb-1">Confidence</div>
                                          <div className="text-slate-300">
                                            {typeof z.confidence === 'number' ? z.confidence.toFixed(2) : '—'}
                                          </div>
                                        </div>
                                      </div>

                                      {/* Zone Status - Show if symbol has locked status info */}
                                      {typeof (x as any).locked === 'boolean' && (
                                        <div className="mt-3 pt-3 border-t border-slate-700">
                                          <div className="flex items-center gap-2">
                                            <div className="text-slate-500 text-xs">Status:</div>
                                            {(x as any).locked ? (
                                              <span className="px-2 py-1 bg-green-600/20 border border-green-500/30 text-green-400 rounded text-xs font-medium flex items-center gap-1">
                                                🔒 Verified (Locked)
                                              </span>
                                            ) : (
                                              <span className="px-2 py-1 bg-yellow-600/20 border border-yellow-500/30 text-yellow-400 rounded text-xs font-medium flex items-center gap-1">
                                                🔓 Unverified (Unlocked)
                                              </span>
                                            )}
                                          </div>
                                        </div>
                                      )}
                                    </div>
                                  ))
                                )}
                              </div>
                              
                              {/* Distance Summary - Show current price and nearest zones */}
                              {(x.current_price || x.nearest_support || x.nearest_resistance) && (
                                <div className="mt-4 p-4 bg-slate-900/40 border border-slate-700 rounded-xl">
                                  <h4 className="text-sm font-medium text-slate-300 mb-3">Distance Analysis</h4>
                                  
                                  <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
                                    {/* Current Price */}
                                    {x.current_price && (
                                      <div>
                                        <div className="text-slate-500 text-xs mb-1">Current Price</div>
                                        <div className="font-mono text-white text-lg">
                                          {formatPriceWithPrecision(x.current_price, x.symbol)}
                                        </div>
                                      </div>
                                    )}
                                    
                                    {/* Nearest Support */}
                                    {x.nearest_support && (
                                      <div>
                                        <div className="text-emerald-400 text-xs mb-1">Nearest Support</div>
                                        <div className="space-y-1">
                                          <div className="flex items-center gap-2">
                                            <span className="text-emerald-400 font-medium">
                                              {x.nearest_support.distance_pct.toFixed(2)}%
                                            </span>
                                            <span className="text-slate-500 text-xs">away</span>
                                          </div>
                                          <div className="text-slate-400 text-xs">
                                            Zone: {formatPriceWithPrecision(x.nearest_support.zone_low, x.symbol)} - {formatPriceWithPrecision(x.nearest_support.zone_high, x.symbol)}
                                          </div>
                                          <div className="text-slate-500 text-xs">
                                            Distance: {formatPriceWithPrecision(x.nearest_support.distance, x.symbol)}
                                          </div>
                                        </div>
                                      </div>
                                    )}
                                    
                                    {/* Nearest Resistance */}
                                    {x.nearest_resistance && (
                                      <div>
                                        <div className="text-red-400 text-xs mb-1">Nearest Resistance</div>
                                        <div className="space-y-1">
                                          <div className="flex items-center gap-2">
                                            <span className="text-red-400 font-medium">
                                              {x.nearest_resistance.distance_pct.toFixed(2)}%
                                            </span>
                                            <span className="text-slate-500 text-xs">away</span>
                                          </div>
                                          <div className="text-slate-400 text-xs">
                                            Zone: {formatPriceWithPrecision(x.nearest_resistance.zone_low, x.symbol)} - {formatPriceWithPrecision(x.nearest_resistance.zone_high, x.symbol)}
                                          </div>
                                          <div className="text-slate-500 text-xs">
                                            Distance: {formatPriceWithPrecision(x.nearest_resistance.distance, x.symbol)}
                                          </div>
                                        </div>
                                      </div>
                                    )}
                                  </div>
                                </div>
                              )}
                            </td>
                          </tr>
                        )}
                      </Fragment>
                    );
                  })
                )}
              </tbody>
            </table>
          </div>
        </div>
      </div>

      {/* Chart Modal */}
      {selectedSymbol && (
        <ChartModalLiquidation
          symbol={selectedSymbol}
          timeframe="4h"
          onClose={() => setSelectedSymbol(null)}
          onZonesUpdate={() => {
            // Optionally refresh liquidation data when zones are updated
            fetchLiquidations();
          }}
        />
      )}

      {/* Toast Container */}
      <ToastContainer toasts={toasts} onClose={hideToast} />
    </div>
  );
}

