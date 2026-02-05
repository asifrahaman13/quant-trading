'use client';

import { useState, useEffect, useCallback, useMemo } from 'react';
import { X, Plus, Trash2, RotateCcw, ArrowUpDown, TrendingUp } from 'lucide-react';
import dynamic from 'next/dynamic';

// Dynamic import to avoid SSR issues
const Chart = dynamic(() => import('react-apexcharts'), { ssr: false });

interface CandleData {
  timestamp: number;
  open: number;
  high: number;
  low: number;
  close: number;
  volume: number;
}

interface ZoneData {
  id: string;
  type: 'support' | 'resistance';
  high: number;
  low: number;
  strength: number;
  size_percent: number;
}

interface ChartModalLiquidationProps {
  symbol: string;
  onClose: () => void;
  onZonesUpdate?: (zones: ZoneData[]) => void;
}

export default function ChartModalLiquidation({ symbol, onClose, onZonesUpdate }: ChartModalLiquidationProps) {
  const [candles, setCandles] = useState<CandleData[]>([]);
  const [zones, setZones] = useState<ZoneData[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [candleCount, setCandleCount] = useState(70);
  const [timeframe, setTimeframe] = useState('4h');
  const [selectedZone, setSelectedZone] = useState<string | null>(null);

  // Fetch data from chart server
  useEffect(() => {
    const fetchData = async () => {
      try {
        setLoading(true);
        setError(null);
        
        console.log('Fetching data for symbol:', symbol, 'candleCount:', candleCount, 'timeframe:', timeframe);
        
        const response = await fetch(`http://localhost:8081/api/candles/${symbol}?limit=${candleCount}&timeframe=${timeframe}`);
        console.log('API Response status:', response.status);
        
        if (!response.ok) {
          throw new Error('Failed to fetch candles');
        }
        
        const data = await response.json();
        console.log('Fetched chart data:', data.candles?.length, 'candles', data.zones?.length, 'zones');
        
        setCandles(data.candles || []);
        setZones(data.zones || []);
      } catch (err) {
        console.error('Error fetching data:', err);
        setError(err instanceof Error ? err.message : 'Failed to fetch chart data');
      } finally {
        setLoading(false);
      }
    };

    fetchData();
  }, [symbol, candleCount, timeframe]);

  // Convert candle data to ApexCharts format
  const chartSeries = useMemo(() => {
    if (candles.length === 0) return [];

    const candlestickData = candles.map(candle => ({
      x: new Date(candle.timestamp),
      y: [candle.open, candle.high, candle.low, candle.close]
    }));

    return [{
      name: symbol,
      type: 'candlestick' as const,
      data: candlestickData
    }];
  }, [candles, symbol]);

  // ApexCharts configuration with filled zone rectangles
  const chartOptions = useMemo(() => ({
    chart: {
      type: 'candlestick' as const,
      height: 500,
      background: '#0f172a',
      foreColor: '#d1d5db',
      toolbar: {
        show: true,
        tools: {
          download: true,
          selection: true,
          zoom: true,
          zoomin: true,
          zoomout: true,
          pan: true,
          reset: true
        }
      },
      zoom: {
        enabled: true,
        type: 'x' as const,
        autoScaleYaxis: true
      },
      animations: {
        enabled: true,
        easing: 'easeinout' as const,
        speed: 300
      },
      events: {
        dataPointSelection: function(event: any, chartContext: any, config: any) {
          // Handle zone selection for editing
          console.log('Data point selected:', config);
        }
      }
    },
    theme: {
      mode: 'dark' as const
    },
    title: {
      text: `${symbol} - ${timeframe.toUpperCase()} Liquidation Chart`,
      align: 'left' as const,
      style: {
        fontSize: '18px',
        fontWeight: 'bold',
        color: '#ffffff'
      }
    },
    subtitle: {
      text: `${zones.filter(z => z.type === 'support').length} Support Zones • ${zones.filter(z => z.type === 'resistance').length} Resistance Zones`,
      align: 'left' as const,
      style: {
        fontSize: '12px',
        color: '#9ca3af'
      }
    },
    xaxis: {
      type: 'datetime' as const,
      labels: {
        style: {
          colors: '#9ca3af'
        }
      },
      axisBorder: {
        color: '#374151'
      },
      axisTicks: {
        color: '#374151'
      }
    },
    yaxis: {
      tooltip: {
        enabled: true
      },
      labels: {
        style: {
          colors: '#9ca3af'
        },
        formatter: (value: number) => value.toFixed(4)
      },
      axisBorder: {
        color: '#374151'
      }
    },
    grid: {
      borderColor: '#374151',
      strokeDashArray: 3
    },
    plotOptions: {
      candlestick: {
        colors: {
          upward: '#10b981',    // green-500
          downward: '#ef4444'   // red-500
        },
        wick: {
          useFillColor: true
        }
      }
    },
    // Use annotations for filled rectangle zones
    annotations: {
      yaxis: zones.map(zone => ({
        y: zone.low,
        y2: zone.high,
        fillColor: zone.type === 'support' ? '#22c55e' : '#ef4444', // Green for support, Red for resistance
        opacity: 0.25,
        borderColor: zone.type === 'support' ? '#16a34a' : '#dc2626', // Darker border
        borderWidth: 1,
        label: {
          text: `${zone.type.charAt(0).toUpperCase() + zone.type.slice(1)}: ${zone.low.toFixed(4)}-${zone.high.toFixed(4)}`,
          position: 'left',
          offsetX: 5,
          style: {
            color: '#ffffff',
            background: zone.type === 'support' ? '#16a34a' : '#dc2626',
            fontSize: '10px',
            fontWeight: 'bold',
            padding: {
              left: 4,
              right: 4,
              top: 2,
              bottom: 2
            }
          }
        }
      }))
    },
    legend: {
      show: true,
      position: 'top' as const,
      horizontalAlign: 'right' as const,
      labels: {
        colors: '#d1d5db'
      }
    },
    tooltip: {
      theme: 'dark',
      custom: function({ series, seriesIndex, dataPointIndex, w }: { 
        series: any; 
        seriesIndex: number; 
        dataPointIndex: number; 
        w: any; 
      }) {
        const candle = candles[dataPointIndex];
        if (!candle) return '';
        
        const date = new Date(candle.timestamp);
        const change = candle.close - candle.open;
        const changePercent = (change / candle.open * 100);
        
        return `
          <div class="bg-slate-800 border border-slate-600 rounded-lg p-3 text-white">
            <div class="font-medium mb-1">${date.toLocaleString()}</div>
            <div class="space-y-1 text-sm">
              <div>Open: <span class="font-mono">${candle.open.toFixed(4)}</span></div>
              <div>High: <span class="font-mono text-green-400">${candle.high.toFixed(4)}</span></div>
              <div>Low: <span class="font-mono text-red-400">${candle.low.toFixed(4)}</span></div>
              <div>Close: <span class="font-mono">${candle.close.toFixed(4)}</span></div>
              <div>Change: <span class="font-mono ${change >= 0 ? 'text-green-400' : 'text-red-400'}">${change >= 0 ? '+' : ''}${change.toFixed(4)} (${changePercent >= 0 ? '+' : ''}${changePercent.toFixed(2)}%)</span></div>
              <div>Volume: <span class="font-mono text-blue-400">${candle.volume.toFixed(2)}</span></div>
            </div>
          </div>
        `;
      }
    },
    responsive: [{
      breakpoint: 768,
      options: {
        chart: {
          height: 400
        }
      }
    }]
  }), [candles, zones, symbol, timeframe]);

  // Zone management functions
  const addZone = useCallback(() => {
    if (candles.length === 0) return;

    const prices = candles.flatMap(c => [c.high, c.low]);
    const maxPrice = Math.max(...prices);
    const minPrice = Math.min(...prices);
    const priceRange = maxPrice - minPrice;

    const newZone: ZoneData = {
      id: Date.now().toString(),
      type: 'support',
      high: maxPrice - priceRange * 0.3,
      low: maxPrice - priceRange * 0.35,
      strength: 1,
      size_percent: 0.1,
    };
    
    const updatedZones = [...zones, newZone];
    setZones(updatedZones);
    onZonesUpdate?.(updatedZones);
  }, [candles, zones, onZonesUpdate]);

  const deleteZone = useCallback((zoneId: string) => {
    const updatedZones = zones.filter(zone => zone.id !== zoneId);
    setZones(updatedZones);
    onZonesUpdate?.(updatedZones);
  }, [zones, onZonesUpdate]);

  const toggleZoneType = useCallback((zoneId: string) => {
    const updatedZones = zones.map(zone =>
      zone.id === zoneId
        ? { ...zone, type: zone.type === 'support' ? 'resistance' as const : 'support' as const }
        : zone
    );
    setZones(updatedZones);
    onZonesUpdate?.(updatedZones);
  }, [zones, onZonesUpdate]);

  const updateZone = useCallback((zoneId: string, field: 'high' | 'low', value: string) => {
    const numValue = parseFloat(value);
    if (isNaN(numValue)) return;

    const updatedZones = zones.map(zone => {
      if (zone.id === zoneId) {
        const updated = { ...zone, [field]: numValue };
        // Ensure high is always greater than low
        if (field === 'high' && numValue <= zone.low) {
          updated.low = numValue - 0.001;
        } else if (field === 'low' && numValue >= zone.high) {
          updated.high = numValue + 0.001;
        }
        return updated;
      }
      return zone;
    });
    setZones(updatedZones);
    onZonesUpdate?.(updatedZones);
  }, [zones, onZonesUpdate]);

  const saveZones = useCallback(async () => {
    try {
      const response = await fetch(`http://localhost:8081/api/zones/${symbol}`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(zones),
      });
      
      if (!response.ok) {
        throw new Error('Failed to save zones');
      }
    } catch (err) {
      console.error('Error saving zones:', err);
    }
  }, [zones, symbol]);

  if (loading) {
    return (
      <div className="fixed inset-0 bg-black/60 backdrop-blur-sm flex items-center justify-center z-50 p-4">
        <div className="bg-slate-900 border border-slate-700 p-8 rounded-xl shadow-2xl">
          <div className="flex items-center gap-4">
            <div className="animate-spin rounded-full h-8 w-8 border-b-2 border-blue-500"></div>
            <div className="text-slate-300">Loading professional chart...</div>
          </div>
        </div>
      </div>
    );
  }

  if (error) {
    return (
      <div className="fixed inset-0 bg-black/60 backdrop-blur-sm flex items-center justify-center z-50 p-4">
        <div className="bg-slate-900 rounded-xl border border-slate-700 p-8 max-w-md mx-auto shadow-2xl">
          <div className="text-center">
            <div className="text-red-400 text-5xl mb-4">⚠️</div>
            <h3 className="text-xl font-semibold text-white mb-2">Error Loading Chart</h3>
            <div className="text-slate-400">{error}</div>
            <button
              onClick={() => window.location.reload()}
              className="mt-4 px-4 py-2 bg-red-600 hover:bg-red-700 text-white rounded-lg text-sm transition-colors cursor-pointer"
            >
              Retry
            </button>
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className="fixed inset-0 bg-black/60 backdrop-blur-sm flex items-center justify-center z-50 p-4">
      <div className="bg-slate-900 rounded-xl border border-slate-700 w-full max-w-7xl max-h-[95vh] overflow-hidden shadow-2xl">
        {/* Header */}
        <div className="p-6 border-b border-slate-700">
          <div className="flex justify-between items-start">
            <div>
              <h2 className="text-2xl font-bold bg-gradient-to-r from-white to-slate-400 bg-clip-text text-transparent flex items-center gap-2">
                <TrendingUp className="w-6 h-6 text-blue-500" />
                {symbol} - {timeframe.toUpperCase()} ApexCharts Pro
              </h2>
              <p className="text-slate-400 text-sm">Professional trading chart • Interactive liquidation zones • Optimized performance</p>
            </div>
            <button 
              onClick={onClose}
              className="text-slate-400 hover:text-white text-3xl transition-colors hover:bg-slate-800 rounded-lg w-10 h-10 flex items-center justify-center cursor-pointer"
            >
              <X className="w-6 h-6" />
            </button>
          </div>

          {/* Controls Row */}
          <div className="flex items-center justify-between mt-4 gap-6">
            {/* Timeframe Control */}
            <div className="flex items-center gap-3">
              <label className="text-sm text-slate-400 font-medium">Timeframe:</label>
              <div className="flex gap-1">
                {['1m', '5m', '15m', '1h', '4h', '1d'].map((tf) => (
                  <button
                    key={tf}
                    onClick={() => setTimeframe(tf)}
                    className={`px-3 py-1 text-sm rounded transition-colors cursor-pointer ${
                      timeframe === tf
                        ? 'bg-blue-600 text-white shadow-lg shadow-blue-600/30'
                        : 'bg-slate-700 hover:bg-slate-600 text-slate-300'
                    }`}
                  >
                    {tf.toUpperCase()}
                  </button>
                ))}
              </div>
            </div>

            {/* Candle Count Control */}
            <div className="flex items-center gap-3">
              <label className="text-sm text-slate-400 font-medium">Candles:</label>
              <div className="flex items-center gap-2">
                <button
                  onClick={() => setCandleCount(Math.max(10, candleCount - 10))}
                  className="px-2 py-1 bg-slate-700 hover:bg-slate-600 text-white rounded text-sm transition-colors cursor-pointer disabled:opacity-50"
                  disabled={candleCount <= 10}
                >
                  -10
                </button>
                <input
                  type="number"
                  value={candleCount}
                  onChange={(e) => setCandleCount(Math.max(10, Math.min(500, parseInt(e.target.value) || 10)))}
                  className="w-16 px-2 py-1 bg-slate-800 border border-slate-600 rounded text-sm text-white text-center focus:outline-none focus:border-blue-500"
                  min="10"
                  max="500"
                />
                <button
                  onClick={() => setCandleCount(Math.min(500, candleCount + 10))}
                  className="px-2 py-1 bg-slate-700 hover:bg-slate-600 text-white rounded text-sm transition-colors cursor-pointer disabled:opacity-50"
                  disabled={candleCount >= 500}
                >
                  +10
                </button>
              </div>
            </div>

            {/* Action Buttons */}
            <div className="flex gap-3">
              <button
                onClick={addZone}
                className="px-4 py-2 bg-green-600 hover:bg-green-700 text-white rounded-lg text-sm font-medium transition-colors cursor-pointer flex items-center gap-2 shadow-lg shadow-green-600/30"
              >
                <Plus className="w-4 h-4" />
                Add Zone
              </button>
              <button
                onClick={saveZones}
                className="px-4 py-2 bg-blue-600 hover:bg-blue-700 text-white rounded-lg text-sm font-medium transition-colors cursor-pointer shadow-lg shadow-blue-600/30"
              >
                💾 Save Zones
              </button>
            </div>
          </div>
        </div>

        {/* Chart Content */}
        <div className="p-6">
          <div className="grid grid-cols-3 gap-6 h-[calc(95vh-240px)]">
            {/* ApexCharts Chart */}
            <div className="col-span-2">
              <div className="bg-slate-950 rounded-xl border border-slate-800 shadow-inner overflow-hidden">
                {typeof window !== 'undefined' && chartSeries.length > 0 && (
                  <Chart
                    options={chartOptions}
                    series={chartSeries}
                    type="line" // Use line for mixed series support
                    height={500}
                    width="100%"
                  />
                )}
                {candles.length === 0 && (
                  <div className="flex items-center justify-center h-[500px]">
                    <div className="text-slate-400 text-center">
                      <div className="text-4xl mb-2">📈</div>
                      <div>Loading filled zone chart...</div>
                      <div className="text-sm text-slate-500 mt-2">
                        Candles: {candles.length} | Zones: {zones.length}
                      </div>
                    </div>
                  </div>
                )}
              </div>
            </div>

            {/* Zone List */}
            <div className="bg-slate-800/50 border border-slate-700 rounded-xl p-4 overflow-y-auto">
              <div className="flex items-center justify-between mb-4">
                <h3 className="text-lg font-semibold text-white">Liquidation Zones</h3>
                {zones.length > 0 && (
                  <div className="text-slate-400 text-sm">
                    {zones.filter(z => z.type === 'support').length}S • {zones.filter(z => z.type === 'resistance').length}R
                  </div>
                )}
              </div>
              
              {zones.length === 0 ? (
                <div className="text-center py-8">
                  <div className="text-slate-400 text-4xl mb-3">🎯</div>
                  <div className="text-slate-400 mb-2">No zones defined</div>
                  <div className="text-slate-500 text-sm">Click "Add Zone" to create liquidation zones</div>
                </div>
              ) : (
                  <div className="space-y-3">
                    {zones.map(zone => (
                      <div 
                        key={zone.id} 
                        className={`bg-slate-700/50 border rounded-lg p-3 transition-colors cursor-pointer ${
                          selectedZone === zone.id 
                            ? 'border-blue-500 bg-blue-500/10' 
                            : 'border-slate-600 hover:bg-slate-700/70'
                        }`}
                        onClick={() => setSelectedZone(selectedZone === zone.id ? null : zone.id)}
                      >
                        <div className="flex items-center justify-between mb-3">
                          <span className={`px-2 py-1 rounded text-xs font-medium ${
                            zone.type === 'resistance' 
                              ? 'bg-red-500/20 text-red-400 border border-red-500/30' 
                              : 'bg-green-500/20 text-green-400 border border-green-500/30'
                          }`}>
                            {zone.type === 'resistance' ? '🔴 RESISTANCE' : '🟢 SUPPORT'}
                          </span>
                          <div className="flex gap-1">
                            <button
                              onClick={(e) => {
                                e.stopPropagation();
                                toggleZoneType(zone.id);
                              }}
                              className="px-2 py-1 text-xs bg-slate-600 hover:bg-slate-500 text-slate-300 rounded transition-colors cursor-pointer"
                              title="Toggle Support/Resistance"
                            >
                              <ArrowUpDown className="w-3 h-3" />
                            </button>
                            <button
                              onClick={(e) => {
                                e.stopPropagation();
                                deleteZone(zone.id);
                              }}
                              className="px-2 py-1 text-xs bg-red-600/20 hover:bg-red-600/30 text-red-400 rounded transition-colors cursor-pointer"
                              title="Delete Zone"
                            >
                              <Trash2 className="w-3 h-3" />
                            </button>
                          </div>
                        </div>
                        
                        <div className="space-y-2">
                          {/* Zone Range Display */}
                          <div className="text-sm font-mono text-slate-300">
                            {zone.high.toFixed(4)} - {zone.low.toFixed(4)}
                          </div>
                          <div className="text-xs text-slate-500">
                            Range: {((zone.high - zone.low) / zone.low * 100).toFixed(2)}% • Strength: {zone.strength}
                          </div>
                          
                          {/* Expandable Controls */}
                          {selectedZone === zone.id && (
                            <div className="mt-3 pt-3 border-t border-slate-600 space-y-3">
                              {/* Precise Edit Controls */}
                              <div className="grid grid-cols-2 gap-2">
                                <div>
                                  <label className="text-xs text-slate-400">High:</label>
                                  <input
                                    type="number"
                                    step="0.0001"
                                    value={zone.high}
                                    onChange={(e) => updateZone(zone.id, 'high', e.target.value)}
                                    className="w-full px-2 py-1 bg-slate-800 border border-slate-600 rounded text-xs text-white focus:outline-none focus:border-blue-500"
                                  />
                                </div>
                                <div>
                                  <label className="text-xs text-slate-400">Low:</label>
                                  <input
                                    type="number"
                                    step="0.0001"
                                    value={zone.low}
                                    onChange={(e) => updateZone(zone.id, 'low', e.target.value)}
                                    className="w-full px-2 py-1 bg-slate-800 border border-slate-600 rounded text-xs text-white focus:outline-none focus:border-blue-500"
                                  />
                                </div>
                              </div>
                              
                              {/* Quick Expand/Contract Controls */}
                              <div className="space-y-2">
                                <div className="text-xs text-slate-400 font-medium">Quick Adjust:</div>
                                <div className="grid grid-cols-2 gap-2">
                                  <button
                                    onClick={(e) => {
                                      e.stopPropagation();
                                      const range = zone.high - zone.low;
                                      const expansion = range * 0.1; // 10% expansion
                                      updateZone(zone.id, 'high', (zone.high + expansion).toString());
                                      updateZone(zone.id, 'low', (zone.low - expansion).toString());
                                    }}
                                    className="px-2 py-1 text-xs bg-blue-600/20 hover:bg-blue-600/30 text-blue-400 rounded transition-colors cursor-pointer border border-blue-500/30"
                                  >
                                    ↕️ Expand 10%
                                  </button>
                                  <button
                                    onClick={(e) => {
                                      e.stopPropagation();
                                      const range = zone.high - zone.low;
                                      const contraction = range * 0.1; // 10% contraction
                                      updateZone(zone.id, 'high', (zone.high - contraction).toString());
                                      updateZone(zone.id, 'low', (zone.low + contraction).toString());
                                    }}
                                    className="px-2 py-1 text-xs bg-purple-600/20 hover:bg-purple-600/30 text-purple-400 rounded transition-colors cursor-pointer border border-purple-500/30"
                                  >
                                    ↕️ Contract 10%
                                  </button>
                                </div>
                                <div className="grid grid-cols-2 gap-2">
                                  <button
                                    onClick={(e) => {
                                      e.stopPropagation();
                                      const range = zone.high - zone.low;
                                      const shift = range * 0.05; // 5% shift up
                                      updateZone(zone.id, 'high', (zone.high + shift).toString());
                                      updateZone(zone.id, 'low', (zone.low + shift).toString());
                                    }}
                                    className="px-2 py-1 text-xs bg-green-600/20 hover:bg-green-600/30 text-green-400 rounded transition-colors cursor-pointer border border-green-500/30"
                                  >
                                    ⬆️ Shift Up 5%
                                  </button>
                                  <button
                                    onClick={(e) => {
                                      e.stopPropagation();
                                      const range = zone.high - zone.low;
                                      const shift = range * 0.05; // 5% shift down
                                      updateZone(zone.id, 'high', (zone.high - shift).toString());
                                      updateZone(zone.id, 'low', (zone.low - shift).toString());
                                    }}
                                    className="px-2 py-1 text-xs bg-red-600/20 hover:bg-red-600/30 text-red-400 rounded transition-colors cursor-pointer border border-red-500/30"
                                  >
                                    ⬇️ Shift Down 5%
                                  </button>
                                </div>
                              </div>
                              
                              {/* Zone Properties */}
                              <div className="grid grid-cols-2 gap-2">
                                <div>
                                  <label className="text-xs text-slate-400">Strength:</label>
                                  <select
                                    value={zone.strength}
                                    onChange={(e) => {
                                      const updatedZones = zones.map(z =>
                                        z.id === zone.id ? { ...z, strength: parseInt(e.target.value) } : z
                                      );
                                      setZones(updatedZones);
                                      onZonesUpdate?.(updatedZones);
                                    }}
                                    className="w-full px-2 py-1 bg-slate-800 border border-slate-600 rounded text-xs text-white focus:outline-none focus:border-blue-500"
                                  >
                                    <option value={1}>Weak (1)</option>
                                    <option value={2}>Medium (2)</option>
                                    <option value={3}>Strong (3)</option>
                                    <option value={4}>Very Strong (4)</option>
                                    <option value={5}>Critical (5)</option>
                                  </select>
                                </div>
                                <div>
                                  <label className="text-xs text-slate-400">Size %:</label>
                                  <input
                                    type="number"
                                    step="0.01"
                                    value={zone.size_percent}
                                    onChange={(e) => {
                                      const updatedZones = zones.map(z =>
                                        z.id === zone.id ? { ...z, size_percent: parseFloat(e.target.value) || 0 } : z
                                      );
                                      setZones(updatedZones);
                                      onZonesUpdate?.(updatedZones);
                                    }}
                                    className="w-full px-2 py-1 bg-slate-800 border border-slate-600 rounded text-xs text-white focus:outline-none focus:border-blue-500"
                                  />
                                </div>
                              </div>
                            </div>
                          )}
                        </div>
                      </div>
                    ))}
                  </div>
              )}

              {/* Enhanced Features List */}
              <div className="mt-6 bg-blue-500/10 border border-blue-500/30 rounded-lg p-3">
                <div className="flex items-start gap-2">
                  <div className="text-blue-400 text-sm">⚡</div>
                  <div>
                    <h4 className="font-medium text-blue-400 mb-2 text-sm">Interactive Zone Features:</h4>
                    <div className="text-xs text-blue-300 space-y-1">
                      <div>• Filled resistance/support zones</div>
                      <div>• Click zones to expand/contract</div>
                      <div>• Quick 10% expand/contract buttons</div>
                      <div>• Shift zones up/down by 5%</div>
                      <div>• Precise price level editing</div>
                      <div>• Zone strength & size adjustment</div>
                      <div>• Professional tooltips</div>
                      <div>• Real-time visual updates</div>
                    </div>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}