'use client';

import { useState, useEffect, useCallback, useMemo, useRef } from 'react';
import { X, TrendingUp, ArrowUpCircle, ArrowDownCircle, Minus, RotateCcw, Save, Maximize2 } from 'lucide-react';
import { 
  createChart, 
  ColorType, 
  LineStyle, 
  CrosshairMode, 
  IChartApi, 
  ISeriesApi, 
  CandlestickData, 
  UTCTimestamp,
  MouseEventParams,
  CandlestickSeries
} from 'lightweight-charts';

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
  onDirectionUpdate?: (direction: string, locked?: boolean) => void;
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

export default function ChartModal({ symbol, onClose, onDirectionUpdate }: ChartModalProps) {
  const [candles, setCandles] = useState<CandleData[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [candleCount, setCandleCount] = useState(70);
  const [timeframe, setTimeframe] = useState('4h');
  const [currentDirection, setCurrentDirection] = useState<string>('');
  const [selectedDirection, setSelectedDirection] = useState<string>('');
  const [isLocked, setIsLocked] = useState(false);
  
  // Chart refs
  const chartContainerRef = useRef<HTMLDivElement>(null);
  const chartRef = useRef<IChartApi | null>(null);
  const candlestickSeriesRef = useRef<any>(null);

  // Fetch candle data
  const fetchCandles = useCallback(async () => {
    setLoading(true);
    setError(null);
    
    try {
      console.log(`Fetching candles for ${symbol}, timeframe: ${timeframe}, count: ${candleCount}`);
      const response = await fetch(
        `http://localhost:8081/api/candles/${symbol}?timeframe=${timeframe}&limit=${candleCount}`
      );
      
      if (!response.ok) {
        throw new Error(`HTTP error! status: ${response.status}`);
      }
      
      const data: {
        symbol: string;
        candles: CandleData[];
        zones?: any[];
      } = await response.json();
      console.log('Received candle data:', data.candles?.length, 'candles');
      
      if (!Array.isArray(data.candles)) {
        throw new Error('Invalid response format');
      }
      
      setCandles(data.candles);
    } catch (err) {
      console.error('Error fetching candles:', err);
      setError(err instanceof Error ? err.message : 'Failed to fetch candles');
    } finally {
      setLoading(false);
    }
  }, [symbol, timeframe, candleCount]);

  // Fetch current direction from backend
  const fetchDirection = useCallback(async () => {
    try {
      console.log(`Fetching direction for ${symbol}`);
      const response = await fetch(`/api/directions/${symbol}`);
      
      if (response.ok) {
        const data = await response.json();
        console.log('Direction data:', data);
        setCurrentDirection(data.direction || '');
        setSelectedDirection(data.direction || '');
        setIsLocked(data.locked || false);
      }
    } catch (err) {
      console.error('Error fetching direction:', err);
    }
  }, [symbol]);

  // Save direction to backend
  const saveDirection = useCallback(async (direction: string) => {
    try {
      console.log(`Saving direction ${direction} for ${symbol}`);
      const response = await fetch(`/api/directions/${symbol}`, {
        method: 'PUT',
        headers: {
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({
          direction,
          locked: isLocked
        }),
      });
      
      if (response.ok) {
        console.log('Direction saved successfully');
        setCurrentDirection(direction);
      } else {
        throw new Error(`HTTP error! status: ${response.status}`);
      }
    } catch (err) {
      console.error('Error saving direction:', err);
      setError(err instanceof Error ? err.message : 'Failed to save direction');
    }
  }, [symbol, isLocked]);

  // Convert candle data for Lightweight Charts
  const chartData = useMemo((): CandlestickData[] => {
    return candles.map(candle => ({
      time: (candle.timestamp / 1000) as UTCTimestamp,
      open: candle.open,
      high: candle.high,
      low: candle.low,
      close: candle.close
    }));
  }, [candles]);

  // Initialize chart
  useEffect(() => {
    if (!chartContainerRef.current) return;

    const chart = createChart(chartContainerRef.current, {
      layout: {
        background: { type: ColorType.Solid, color: '#0f172a' },
        textColor: '#d1d5db',
      },
      grid: {
        vertLines: { color: '#374151' },
        horzLines: { color: '#374151' },
      },
      crosshair: {
        mode: CrosshairMode.Normal,
        vertLine: {
          color: '#9ca3af',
          width: 1,
          style: LineStyle.Solid,
        },
        horzLine: {
          color: '#9ca3af',
          width: 1,
          style: LineStyle.Solid,
        },
      },
      rightPriceScale: {
        borderColor: '#374151',
        textColor: '#9ca3af',
      },
      timeScale: {
        borderColor: '#374151',
      },
      width: chartContainerRef.current.clientWidth,
      height: 500,
    });

    const candlestickSeries = chart.addSeries(CandlestickSeries, {
      upColor: '#22c55e',
      downColor: '#ef4444',
      borderDownColor: '#ef4444',
      borderUpColor: '#22c55e',
      wickDownColor: '#ef4444',
      wickUpColor: '#22c55e',
    });

    chartRef.current = chart;
    candlestickSeriesRef.current = candlestickSeries;

    // Handle chart interactions
    chart.subscribeClick((param: MouseEventParams) => {
      if (!param.time || !param.point) return;
      
      const price = candlestickSeries.coordinateToPrice(param.point.y);
      const timeIndex = param.logical;
      
      if (price && timeIndex !== undefined && timeIndex !== null && timeIndex >= 0) {
        const candleIndex = Math.floor(timeIndex);
        const candle = candles[candleIndex];
        
        if (candle) {
          console.log('Clicked on candle:', {
            timestamp: new Date(candle.timestamp),
            price: price.toFixed(4),
            candle: {
              open: candle.open.toFixed(4),
              high: candle.high.toFixed(4),
              low: candle.low.toFixed(4),
              close: candle.close.toFixed(4),
              volume: candle.volume.toFixed(2)
            }
          });
          
          // Show candle details in a tooltip or sidebar
          // For now, we'll just log the information
          // You could add a setState here to show candle details in the UI
        }
      }
    });

    // Cleanup function
    return () => {
      chart.remove();
      chartRef.current = null;
      candlestickSeriesRef.current = null;
    };
  }, []);

  // Update chart data
  useEffect(() => {
    if (!candlestickSeriesRef.current || chartData.length === 0) return;

    candlestickSeriesRef.current.setData(chartData);
    
    // Fit content after data is loaded
    if (chartRef.current) {
      chartRef.current.timeScale().fitContent();
    }
  }, [chartData]);

  // Fetch data on component mount and when dependencies change
  useEffect(() => {
    fetchCandles();
    fetchDirection();
  }, [fetchCandles, fetchDirection]);

  // Handle window resize
  useEffect(() => {
    const handleResize = () => {
      if (chartRef.current && chartContainerRef.current) {
        chartRef.current.applyOptions({
          width: chartContainerRef.current.clientWidth,
        });
      }
    };

    window.addEventListener('resize', handleResize);
    return () => window.removeEventListener('resize', handleResize);
  }, []);

  const handleDirectionChange = (direction: string) => {
    setSelectedDirection(direction);
  };

  const handleSave = () => {
    saveDirection(selectedDirection);
    if (onDirectionUpdate) {
      onDirectionUpdate(selectedDirection, isLocked);
    }
  };

  const handleReset = () => {
    setSelectedDirection(currentDirection);
    fetchDirection();
  };

  const handleFitContent = () => {
    if (chartRef.current) {
      chartRef.current.timeScale().fitContent();
    }
  };

  return (
    <div className="fixed inset-0 bg-black bg-opacity-50 flex items-center justify-center z-50 p-4">
      <div className="bg-slate-900 rounded-lg w-full max-w-6xl h-[90vh] flex flex-col">
        {/* Header */}
        <div className="flex items-center justify-between p-4 border-b border-slate-700">
          <div className="flex items-center gap-4">
            <h2 className="text-xl font-bold text-white">
              {symbol} - {timeframe.toUpperCase()} Direction Chart
            </h2>
            <div className={`flex items-center gap-2 px-3 py-1 rounded-full border text-sm font-medium ${getDirectionColor(currentDirection)}`}>
              {getDirectionIcon(currentDirection)}
              <span>Current: {currentDirection.charAt(0).toUpperCase() + currentDirection.slice(1) || 'Unknown'}</span>
            </div>
          </div>
          <button
            onClick={onClose}
            className="p-2 hover:bg-slate-700 rounded-lg transition-colors"
          >
            <X className="w-5 h-5 text-slate-300" />
          </button>
        </div>

        {/* Controls */}
        <div className="flex items-center justify-between p-4 border-b border-slate-700">
          <div className="flex items-center gap-4">
            {/* Candle Count Input */}
            <div className="flex items-center gap-2">
              <label className="text-sm text-slate-300">Candles:</label>
              <input
                type="number"
                min="10"
                max="500"
                value={candleCount}
                onChange={(e) => setCandleCount(parseInt(e.target.value) || 70)}
                className="w-20 px-2 py-1 bg-slate-700 border border-slate-600 rounded text-white text-sm"
              />
            </div>

            {/* Timeframe Selector */}
            <div className="flex items-center gap-2">
              <label className="text-sm text-slate-300">Timeframe:</label>
              <select
                value={timeframe}
                onChange={(e) => setTimeframe(e.target.value)}
                className="px-2 py-1 bg-slate-700 border border-slate-600 rounded text-white text-sm"
              >
                <option value="1m">1m</option>
                <option value="5m">5m</option>
                <option value="15m">15m</option>
                <option value="1h">1h</option>
                <option value="4h">4h</option>
                <option value="1d">1d</option>
              </select>
            </div>

            {/* Lock Toggle */}
            <div className="flex items-center gap-2">
              <label className="text-sm text-slate-300">Lock:</label>
              <button
                onClick={() => setIsLocked(!isLocked)}
                className={`px-3 py-1 rounded text-sm font-medium transition-colors ${
                  isLocked 
                    ? 'bg-red-600 hover:bg-red-700 text-white' 
                    : 'bg-green-600 hover:bg-green-700 text-white'
                }`}
              >
                {isLocked ? 'Locked' : 'Unlocked'}
              </button>
            </div>
          </div>

          {/* Action Buttons */}
          <div className="flex items-center gap-2">
            <button
              onClick={handleFitContent}
              className="p-1 hover:bg-slate-700 rounded transition-colors"
              title="Fit Content"
            >
              <Maximize2 className="w-4 h-4 text-slate-300" />
            </button>
            
            <button
              onClick={handleReset}
              className="flex items-center gap-2 px-3 py-1 bg-slate-600 hover:bg-slate-700 text-white rounded text-sm transition-colors"
            >
              <RotateCcw className="w-4 h-4" />
              Reset
            </button>
            
            <button
              onClick={handleSave}
              disabled={selectedDirection === currentDirection}
              className="flex items-center gap-2 px-3 py-1 bg-green-600 hover:bg-green-700 disabled:bg-slate-600 disabled:cursor-not-allowed text-white rounded text-sm transition-colors"
            >
              <Save className="w-4 h-4" />
              Save
            </button>
          </div>
        </div>

        {/* Direction Selection */}
        <div className="p-4 border-b border-slate-700">
          <div className="flex items-center gap-2 mb-2">
            <span className="text-sm text-slate-300">Market Direction:</span>
          </div>
          <div className="flex gap-2">
            {['bullish', 'bearish', 'ranged', 'unknown'].map((direction) => (
              <button
                key={direction}
                onClick={() => handleDirectionChange(direction)}
                className={`flex items-center gap-2 px-4 py-2 rounded-lg border transition-colors ${
                  selectedDirection === direction
                    ? getDirectionColor(direction)
                    : 'text-slate-300 bg-slate-700 border-slate-600 hover:bg-slate-600'
                }`}
              >
                {getDirectionIcon(direction)}
                <span className="font-medium">{direction.charAt(0).toUpperCase() + direction.slice(1)}</span>
              </button>
            ))}
          </div>
        </div>

        {/* Instructions */}
        <div className="p-4 border-b border-slate-700 bg-slate-800/50">
          <div className="text-xs text-slate-400">
            <span className="font-medium text-slate-300">Instructions:</span>
            <span className="ml-2">Click on candlesticks to view detailed OHLC information</span>
            <span className="ml-4">•</span>
            <span className="ml-2">Select market direction using buttons above</span>
            <span className="ml-4">•</span>
            <span className="ml-2">Check console (F12) for detailed candle data</span>
          </div>
        </div>

        {/* Chart Container */}
        <div className="flex-1 p-4">
          {error && (
            <div className="mb-4 p-3 bg-red-900/50 border border-red-700 rounded-lg text-red-200 text-sm">
              Error: {error}
            </div>
          )}
          
          {loading ? (
            <div className="flex items-center justify-center h-full">
              <div className="animate-spin rounded-full h-8 w-8 border-b-2 border-blue-500"></div>
              <span className="ml-2 text-slate-300">Loading chart data...</span>
            </div>
          ) : (
            <div ref={chartContainerRef} className="w-full h-full bg-slate-800 rounded-lg" />
          )}
        </div>
      </div>
    </div>
  );
}