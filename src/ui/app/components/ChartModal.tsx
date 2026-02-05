'use client';

import { useState, useEffect, useCallback, useMemo } from 'react';
import { X, TrendingUp, ArrowUpCircle, ArrowDownCircle, Minus } from 'lucide-react';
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

interface ChartModalProps {
  symbol: string;
  onClose: () => void;
}

// Helper functions for direction styling
const getDirectionColor = (direction: string) => {
  switch (direction) {
    case 'bullish': return 'text-green-400 bg-green-500/20 border-green-500/30';
    case 'bearish': return 'text-red-400 bg-red-500/20 border-red-500/30';
    case 'ranged': return 'text-yellow-400 bg-yellow-500/20 border-yellow-500/30';
    case 'unknown': return 'text-gray-400 bg-gray-500/20 border-gray-500/30';
    default: return 'text-slate-400 bg-slate-500/20 border-slate-500/30';
  }
};

const getDirectionIcon = (direction: string) => {
  switch (direction) {
    case 'bullish': return <ArrowUpCircle className="w-4 h-4" />;
    case 'bearish': return <ArrowDownCircle className="w-4 h-4" />;
    case 'ranged': return <Minus className="w-4 h-4" />;
    default: return <TrendingUp className="w-4 h-4" />;
  }
};

export default function ChartModal({ symbol, onClose }: ChartModalProps) {
  const [candles, setCandles] = useState<CandleData[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [candleCount, setCandleCount] = useState(70);
  const [timeframe, setTimeframe] = useState('4h');
  const [currentDirection, setCurrentDirection] = useState<string>('');
  const [isLocked, setIsLocked] = useState(false);

  // Fetch candle data and direction
  useEffect(() => {
    const fetchData = async () => {
      try {
        setLoading(true);
        setError(null);
        
        console.log('Fetching direction chart data for:', symbol);
        
        // Fetch candles
        const candleResponse = await fetch(`http://localhost:8081/api/candles/${symbol}?limit=${candleCount}&timeframe=${timeframe}`);
        if (!candleResponse.ok) {
          throw new Error('Failed to fetch candles');
        }
        
        const candleData = await candleResponse.json();
        setCandles(candleData.candles || []);

        // Fetch current direction
        const directionResponse = await fetch(`/api/directions/${symbol}`);
        if (directionResponse.ok) {
          const directionData = await directionResponse.json();
          setCurrentDirection(directionData.direction || '');
          setIsLocked(directionData.locked || false);
        }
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
      data: candlestickData
    }];
  }, [candles, symbol]);

  // ApexCharts configuration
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
      }
    },
    theme: {
      mode: 'dark' as const
    },
    title: {
      text: `${symbol} - ${timeframe.toUpperCase()} Market Direction Chart`,
      align: 'left' as const,
      style: {
        fontSize: '18px',
        fontWeight: 'bold',
        color: '#ffffff'
      }
    },
    subtitle: {
      text: `Current Direction: ${currentDirection.toUpperCase()}`,
      align: 'left' as const,
      style: {
        fontSize: '14px',
        color: currentDirection === 'bullish' ? '#10b981' : 
               currentDirection === 'bearish' ? '#ef4444' :
               currentDirection === 'ranged' ? '#f59e0b' : '#6b7280'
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
    tooltip: {
      theme: 'dark',
      custom: function({ seriesIndex, dataPointIndex, w }) {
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
  }), [candles, symbol, timeframe, currentDirection]);

  // Update direction
  const updateDirection = useCallback(async (newDirection: string) => {
    try {
      const response = await fetch(`/api/directions/${symbol}`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ direction: newDirection, locked: isLocked }),
      });
      
      if (response.ok) {
        setCurrentDirection(newDirection);
      }
    } catch (err) {
      console.error('Error updating direction:', err);
    }
  }, [symbol, isLocked]);

  if (loading) {
    return (
      <div className="fixed inset-0 bg-black/60 backdrop-blur-sm flex items-center justify-center z-50 p-4">
        <div className="bg-slate-900 border border-slate-700 p-8 rounded-xl shadow-2xl">
          <div className="flex items-center gap-4">
            <div className="animate-spin rounded-full h-8 w-8 border-b-2 border-blue-500"></div>
            <div className="text-slate-300">Loading direction chart...</div>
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
      <div className="bg-slate-900 rounded-xl border border-slate-700 w-full max-w-6xl max-h-[95vh] overflow-hidden shadow-2xl">
        {/* Header */}
        <div className="p-6 border-b border-slate-700">
          <div className="flex justify-between items-start">
            <div>
              <h2 className="text-2xl font-bold bg-gradient-to-r from-white to-slate-400 bg-clip-text text-transparent flex items-center gap-2">
                <TrendingUp className="w-6 h-6 text-blue-500" />
                {symbol} - {timeframe.toUpperCase()} Direction Chart
              </h2>
              <p className="text-slate-400 text-sm">Market direction analysis • Professional candlestick chart</p>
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

            {/* Lock Toggle */}
            <div className="flex items-center gap-2">
              <label className="text-sm text-slate-400">Lock:</label>
              <button
                onClick={() => setIsLocked(!isLocked)}
                className={`px-3 py-1 text-xs rounded transition-colors cursor-pointer ${
                  isLocked 
                    ? 'bg-red-600 text-white' 
                    : 'bg-slate-700 hover:bg-slate-600 text-slate-300'
                }`}
              >
                {isLocked ? '🔒 Locked' : '🔓 Unlocked'}
              </button>
            </div>
          </div>
        </div>

        {/* Chart and Direction Controls */}
        <div className="p-6">
          <div className="grid grid-cols-4 gap-6 h-[calc(95vh-240px)]">
            {/* ApexCharts Chart */}
            <div className="col-span-3">
              <div className="bg-slate-950 rounded-xl border border-slate-800 shadow-inner overflow-hidden">
                {typeof window !== 'undefined' && chartSeries.length > 0 && (
                  <Chart
                    options={chartOptions}
                    series={chartSeries}
                    type="candlestick"
                    height={500}
                    width="100%"
                  />
                )}
                {candles.length === 0 && (
                  <div className="flex items-center justify-center h-[500px]">
                    <div className="text-slate-400 text-center">
                      <div className="text-4xl mb-2">📈</div>
                      <div>Loading chart data...</div>
                    </div>
                  </div>
                )}
              </div>
            </div>

            {/* Direction Controls */}
            <div className="bg-slate-800/50 border border-slate-700 rounded-xl p-4">
              <h3 className="text-lg font-semibold text-white mb-4">Market Direction</h3>
              
              {/* Current Direction Display */}
              <div className="mb-6 p-4 bg-slate-700/50 rounded-lg border border-slate-600">
                <div className="text-sm text-slate-400 mb-2">Current Direction:</div>
                <div className={`inline-flex items-center gap-2 px-3 py-2 rounded-lg border text-sm font-medium ${getDirectionColor(currentDirection)}`}>
                  {getDirectionIcon(currentDirection)}
                  {currentDirection.toUpperCase() || 'UNKNOWN'}
                </div>
                {isLocked && (
                  <div className="mt-2 text-xs text-red-400">🔒 Service A override disabled</div>
                )}
              </div>

              {/* Direction Buttons */}
              <div className="space-y-3">
                <button
                  onClick={() => updateDirection('bullish')}
                  className={`w-full px-4 py-3 rounded-lg border text-sm font-medium transition-colors cursor-pointer flex items-center justify-center gap-2 ${
                    currentDirection === 'bullish'
                      ? 'bg-green-600 text-white border-green-500 shadow-lg shadow-green-600/30'
                      : 'bg-green-500/20 text-green-400 border-green-500/30 hover:bg-green-500/30'
                  }`}
                >
                  <ArrowUpCircle className="w-4 h-4" />
                  Bullish
                </button>

                <button
                  onClick={() => updateDirection('bearish')}
                  className={`w-full px-4 py-3 rounded-lg border text-sm font-medium transition-colors cursor-pointer flex items-center justify-center gap-2 ${
                    currentDirection === 'bearish'
                      ? 'bg-red-600 text-white border-red-500 shadow-lg shadow-red-600/30'
                      : 'bg-red-500/20 text-red-400 border-red-500/30 hover:bg-red-500/30'
                  }`}
                >
                  <ArrowDownCircle className="w-4 h-4" />
                  Bearish
                </button>

                <button
                  onClick={() => updateDirection('ranged')}
                  className={`w-full px-4 py-3 rounded-lg border text-sm font-medium transition-colors cursor-pointer flex items-center justify-center gap-2 ${
                    currentDirection === 'ranged'
                      ? 'bg-yellow-600 text-white border-yellow-500 shadow-lg shadow-yellow-600/30'
                      : 'bg-yellow-500/20 text-yellow-400 border-yellow-500/30 hover:bg-yellow-500/30'
                  }`}
                >
                  <Minus className="w-4 h-4" />
                  Ranged
                </button>

                <button
                  onClick={() => updateDirection('unknown')}
                  className={`w-full px-4 py-3 rounded-lg border text-sm font-medium transition-colors cursor-pointer flex items-center justify-center gap-2 ${
                    currentDirection === 'unknown'
                      ? 'bg-gray-600 text-white border-gray-500 shadow-lg shadow-gray-600/30'
                      : 'bg-gray-500/20 text-gray-400 border-gray-500/30 hover:bg-gray-500/30'
                  }`}
                >
                  <TrendingUp className="w-4 h-4" />
                  Unknown
                </button>
              </div>

              {/* Chart Info */}
              <div className="mt-6 bg-blue-500/10 border border-blue-500/30 rounded-lg p-3">
                <div className="flex items-start gap-2">
                  <div className="text-blue-400 text-sm">📊</div>
                  <div>
                    <h4 className="font-medium text-blue-400 mb-2 text-sm">Chart Info:</h4>
                    <div className="text-xs text-blue-300 space-y-1">
                      <div>Candles: {candles.length}</div>
                      <div>Timeframe: {timeframe.toUpperCase()}</div>
                      <div>Status: {isLocked ? 'Locked' : 'Editable'}</div>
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