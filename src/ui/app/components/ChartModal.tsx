'use client';

import { useState, useEffect } from 'react';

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
  onDirectionUpdate: (direction: string, locked?: boolean) => void;
}

export default function ChartModal({ symbol, onClose, onDirectionUpdate }: ChartModalProps) {
  const [candles, setCandles] = useState<CandleData[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [candleCount, setCandleCount] = useState(70);
  const [isLocked, setIsLocked] = useState(false);
  const [timeframe, setTimeframe] = useState('4h');
  const [currentDirection, setCurrentDirection] = useState<string>('');

  const getDirectionColor = (direction: string) => {
    switch (direction.toLowerCase()) {
      case 'bullish':
        return 'text-emerald-400 bg-emerald-500/10 border-emerald-500/30';
      case 'bearish':
        return 'text-red-400 bg-red-500/10 border-red-500/30';
      case 'ranged':
        return 'text-amber-400 bg-amber-500/10 border-amber-500/30';
      default:
        return 'text-slate-400 bg-slate-500/10 border-slate-500/30';
    }
  };

  const getDirectionIcon = (direction: string) => {
    switch (direction.toLowerCase()) {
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

  useEffect(() => {
    const fetchCandles = async () => {
      try {
        setLoading(true);
        setError(null);
        
        // Fetch from our chart server
        const response = await fetch(`http://localhost:8088/api/candles/${symbol}?limit=${candleCount}&timeframe=${timeframe}`);
        if (!response.ok) {
          throw new Error('Failed to fetch candles');
        }
        
        const data = await response.json();
        setCandles(data.candles || []);
      } catch (err) {
        setError(err instanceof Error ? err.message : 'Failed to fetch chart data');
      } finally {
        setLoading(false);
      }
    };

    const fetchCurrentDirection = async () => {
      try {
        // Fetch current direction for this symbol
        const response = await fetch(`/api/directions/${symbol}`);
        if (response.ok) {
          const data = await response.json();
          setCurrentDirection(data.direction || '');
          setIsLocked(data.locked || false);
        }
      } catch (err) {
        console.error('Failed to fetch current direction:', err);
      }
    };

    fetchCandles();
    fetchCurrentDirection();
  }, [symbol, candleCount, timeframe]); // Re-fetch when candleCount or timeframe changes

  const renderCandle = (candle: CandleData, index: number) => {
    const isBullish = candle.close > candle.open;
    const bodyTop = Math.max(candle.open, candle.close);
    const bodyBottom = Math.min(candle.open, candle.close);
    const bodyHeight = Math.abs(candle.close - candle.open);
    
    // Calculate relative heights for proper scaling
    const maxPrice = Math.max(...candles.map(c => c.high));
    const minPrice = Math.min(...candles.map(c => c.low));
    const priceRange = maxPrice - minPrice;
    
    // Calculate positions as percentages from bottom (0% = minPrice, 100% = maxPrice)
    const highPct = ((candle.high - minPrice) / priceRange) * 100;
    const lowPct = ((candle.low - minPrice) / priceRange) * 100;
    const bodyTopPct = ((bodyTop - minPrice) / priceRange) * 100;
    const bodyBottomPct = ((bodyBottom - minPrice) / priceRange) * 100;
    const bodyHeightPct = Math.max(((bodyHeight) / priceRange) * 100, 0.5); // Minimum height for visibility

    const formatTime = (timestamp: number) => {
      const date = new Date(timestamp);
      return date.toLocaleDateString('en-US', { 
        month: 'short', 
        day: 'numeric',
        hour: '2-digit',
        minute: '2-digit'
      });
    };

    return (
      <div 
        key={index} 
        className="flex flex-col items-center relative group cursor-crosshair min-w-[12px]"
        style={{ height: '400px' }}
        title={`${formatTime(candle.timestamp)} - O:${candle.open.toFixed(4)} H:${candle.high.toFixed(4)} L:${candle.low.toFixed(4)} C:${candle.close.toFixed(4)}`}
      >
        {/* Hover overlay */}
        <div className="absolute inset-0 bg-blue-500/5 opacity-0 group-hover:opacity-100 transition-opacity duration-200 rounded-sm" />
        
        {/* Full wick line from high to low */}
        <div 
          className={`w-px transition-colors duration-200 ${
            isBullish ? 'bg-green-400 group-hover:bg-green-300' : 'bg-red-400 group-hover:bg-red-300'
          }`}
          style={{
            position: 'absolute',
            bottom: `${lowPct}%`,
            height: `${highPct - lowPct}%`,
          }}
        />
        
        {/* Candle body */}
        <div
          className={`w-4 transition-all duration-200 border cursor-pointer relative z-10 ${
            isBullish 
              ? 'bg-green-500 border-green-400 group-hover:bg-green-400 group-hover:border-green-300 group-hover:shadow-md group-hover:shadow-green-500/50' 
              : 'bg-red-500 border-red-400 group-hover:bg-red-400 group-hover:border-red-300 group-hover:shadow-md group-hover:shadow-red-500/50'
          }`}
          style={{
            position: 'absolute',
            bottom: `${bodyBottomPct}%`,
            height: `${bodyHeightPct}%`,
          }}
        />
        
        {/* Price label - show close price */}
        <div 
          className="absolute text-xs font-mono transition-all duration-200 opacity-0 group-hover:opacity-100 pointer-events-none"
          style={{
            bottom: `${bodyTopPct}%`,
            transform: 'translateY(-100%)',
            marginBottom: '4px'
          }}
        >
          <span className={`px-1 py-0.5 rounded text-white text-[10px] ${
            isBullish ? 'bg-green-600' : 'bg-red-600'
          }`}>
            {candle.close.toFixed(4)}
          </span>
        </div>
        
        {/* Hover tooltip with detailed info */}
        <div className="absolute left-1/2 transform -translate-x-1/2 bg-slate-800 border border-slate-600 rounded-lg px-3 py-2 text-xs text-white opacity-0 group-hover:opacity-100 transition-opacity duration-200 pointer-events-none z-20 whitespace-nowrap shadow-lg"
             style={{ bottom: `${Math.max(highPct + 2, 95)}%` }}>
          <div className="font-mono space-y-0.5">
            <div className="text-slate-300 text-center border-b border-slate-600 pb-1 mb-1">
              {formatTime(candle.timestamp)}
            </div>
            <div className="flex justify-between gap-3">
              <span className="text-slate-400">O:</span>
              <span className={isBullish ? 'text-green-400' : 'text-red-400'}>
                {candle.open.toFixed(4)}
              </span>
            </div>
            <div className="flex justify-between gap-3">
              <span className="text-slate-400">H:</span>
              <span className="text-green-400">{candle.high.toFixed(4)}</span>
            </div>
            <div className="flex justify-between gap-3">
              <span className="text-slate-400">L:</span>
              <span className="text-red-400">{candle.low.toFixed(4)}</span>
            </div>
            <div className="flex justify-between gap-3">
              <span className="text-slate-400">C:</span>
              <span className={isBullish ? 'text-green-400' : 'text-red-400'}>
                {candle.close.toFixed(4)}
              </span>
            </div>
            <div className="text-center pt-1 border-t border-slate-600">
              <span className={`text-xs font-semibold ${isBullish ? 'text-green-400' : 'text-red-400'}`}>
                {isBullish ? '📈 BULL' : '📉 BEAR'}
              </span>
            </div>
          </div>
          {/* Tooltip arrow */}
          <div className="absolute top-full left-1/2 transform -translate-x-1/2 border-4 border-transparent border-t-slate-800"></div>
        </div>
      </div>
    );
  };

  return (
    <div className="fixed inset-0 bg-black/60 backdrop-blur-sm flex items-center justify-center z-50 p-4">
      <div className="bg-slate-900 rounded-xl border border-slate-700 w-full max-w-[95vw] max-h-[95vh] overflow-hidden shadow-2xl">
        {/* Header */}
        <div className="p-6 border-b border-slate-700">
          <div className="flex justify-between items-start">
            <div>
              <h2 className="text-2xl font-bold bg-gradient-to-r from-white to-slate-400 bg-clip-text text-transparent">
                {symbol} - {timeframe.toUpperCase()} Chart
              </h2>
              <p className="text-slate-400 text-sm">Last {candleCount} candles • Click and drag to pan</p>
            </div>
            <button
              onClick={onClose}
              className="text-slate-400 hover:text-white text-3xl transition-colors hover:bg-slate-800 rounded-lg w-10 h-10 flex items-center justify-center cursor-pointer"
            >
              ×
            </button>
          </div>

          {/* Controls Row */}
          <div className="flex items-center justify-between mt-4 gap-6">
            {/* Timeframe Control */}
            <div className="flex items-center gap-3">
              <label className="text-sm text-slate-400 font-medium">Timeframe:</label>
              <div className="flex gap-1">
                {['1h', '4h', '1d'].map((tf) => (
                  <button
                    key={tf}
                    onClick={() => setTimeframe(tf)}
                    className={`px-3 py-1 text-sm rounded transition-colors cursor-pointer ${
                      timeframe === tf
                        ? 'bg-blue-600 text-white'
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
                  className="px-2 py-1 bg-slate-700 hover:bg-slate-600 text-white rounded text-sm transition-colors cursor-pointer"
                  disabled={candleCount <= 10}
                >
                  -10
                </button>
                <input
                  type="number"
                  value={candleCount}
                  onChange={(e) => setCandleCount(Math.max(10, Math.min(500, parseInt(e.target.value) || 10)))}
                  className="w-16 px-2 py-1 bg-slate-800 border border-slate-600 rounded text-sm text-white text-center focus:outline-none focus:border-blue-500 cursor-text"
                  min="10"
                  max="500"
                />
                <button
                  onClick={() => setCandleCount(Math.min(500, candleCount + 10))}
                  className="px-2 py-1 bg-slate-700 hover:bg-slate-600 text-white rounded text-sm transition-colors cursor-pointer"
                  disabled={candleCount >= 500}
                >
                  +10
                </button>
              </div>
              <div className="flex gap-1">
                {[50, 100, 200].map((count) => (
                  <button
                    key={count}
                    onClick={() => setCandleCount(count)}
                    className={`px-2 py-1 text-xs rounded transition-colors cursor-pointer ${
                      candleCount === count
                        ? 'bg-blue-600 text-white'
                        : 'bg-slate-700 hover:bg-slate-600 text-slate-300'
                    }`}
                  >
                    {count}
                  </button>
                ))}
              </div>
            </div>

            {/* Lock/Unlock Toggle */}
            <div className="flex items-center gap-3">
              <label className="text-sm text-slate-400 font-medium">Service A Override:</label>
              <button
                onClick={() => setIsLocked(!isLocked)}
                className={`flex items-center gap-2 px-3 py-2 rounded-lg transition-all duration-200 cursor-pointer ${
                  isLocked
                    ? 'bg-red-600/20 border border-red-500/50 text-red-400 hover:bg-red-600/30'
                    : 'bg-green-600/20 border border-green-500/50 text-green-400 hover:bg-green-600/30'
                }`}
              >
                <span className="text-lg">
                  {isLocked ? '🔒' : '🔓'}
                </span>
                <span className="text-sm font-medium">
                  {isLocked ? 'Locked' : 'Unlocked'}
                </span>
              </button>
              <div className="text-xs text-slate-500 max-w-48">
                {isLocked 
                  ? 'Service A cannot override your direction' 
                  : 'Service A can override your direction'
                }
              </div>
            </div>
          </div>
        </div>

        {/* Chart Content */}
        <div className="p-6 max-h-[calc(95vh-140px)] overflow-auto">
          {loading ? (
            <div className="flex items-center justify-center h-96">
              <div className="flex flex-col items-center gap-4">
                <div className="animate-spin rounded-full h-8 w-8 border-b-2 border-blue-500"></div>
                <div className="text-slate-400">Loading chart data...</div>
              </div>
            </div>
          ) : error ? (
            <div className="flex items-center justify-center h-96">
              <div className="text-center">
                <div className="text-red-400 text-lg mb-2">⚠️ Error</div>
                <div className="text-slate-400">{error}</div>
                <button
                  onClick={() => window.location.reload()}
                  className="mt-4 px-4 py-2 bg-red-600 hover:bg-red-700 text-white rounded-lg text-sm transition-colors cursor-pointer"
                >
                  Retry
                </button>
              </div>
            </div>
          ) : candles.length === 0 ? (
            <div className="flex items-center justify-center h-96">
              <div className="text-center">
                <div className="text-slate-400 text-lg mb-2">📊</div>
                <div className="text-slate-400">No chart data available</div>
              </div>
            </div>
          ) : (
            <>
              {/* Chart Area */}
              <div className="bg-slate-950 rounded-xl p-6 mb-6 border border-slate-800">
                <div 
                  className="flex gap-2 overflow-x-auto pb-4" 
                  style={{ 
                    scrollbarWidth: 'thin',
                    scrollbarColor: '#475569 #1e293b',
                    minHeight: '420px'
                  }}
                >
                  {candles.map((candle, index) => renderCandle(candle, index))}
                </div>
                
                {/* Chart bottom axis */}
                <div className="flex gap-2 mt-2 text-xs text-slate-500">
                  {candles.map((candle, index) => (
                    index % 10 === 0 ? (
                      <div key={`axis-${index}`} className="min-w-[12px] text-center" style={{ width: '20px' }}>
                        {new Date(candle.timestamp).toLocaleDateString('en-US', { month: 'short', day: 'numeric' })}
                      </div>
                    ) : (
                      <div key={`axis-${index}`} className="min-w-[12px]" style={{ width: '20px' }}></div>
                    )
                  ))}
                </div>
              </div>

              {/* Price Information Grid */}
              <div className="grid grid-cols-2 md:grid-cols-4 gap-4 mb-6">
                <div className="bg-slate-800 rounded-lg p-4 border border-slate-700 hover:border-slate-600 transition-colors">
                  <div className="text-slate-400 text-sm mb-1">Open</div>
                  <div className="text-white font-mono text-lg">{candles[0]?.open.toFixed(4)}</div>
                  <div className="text-slate-500 text-xs">First candle</div>
                </div>
                <div className="bg-slate-800 rounded-lg p-4 border border-slate-700 hover:border-green-800/50 transition-colors">
                  <div className="text-slate-400 text-sm mb-1">High</div>
                  <div className="text-green-400 font-mono text-lg">{Math.max(...candles.map(c => c.high)).toFixed(4)}</div>
                  <div className="text-slate-500 text-xs">Period high</div>
                </div>
                <div className="bg-slate-800 rounded-lg p-4 border border-slate-700 hover:border-red-800/50 transition-colors">
                  <div className="text-slate-400 text-sm mb-1">Low</div>
                  <div className="text-red-400 font-mono text-lg">{Math.min(...candles.map(c => c.low)).toFixed(4)}</div>
                  <div className="text-slate-500 text-xs">Period low</div>
                </div>
                <div className="bg-slate-800 rounded-lg p-4 border border-slate-700 hover:border-slate-600 transition-colors">
                  <div className="text-slate-400 text-sm mb-1">Close</div>
                  <div className="text-white font-mono text-lg">{candles[candles.length - 1]?.close.toFixed(4)}</div>
                  <div className="text-slate-500 text-xs">Latest candle</div>
                </div>
              </div>

              {/* Direction Override Buttons */}
              <div className="border-t border-slate-700 pt-6">
                <div className="flex items-center gap-4 mb-4">
                  <div className="text-lg font-semibold text-white">Override Market Direction</div>
                  <div className={`flex items-center gap-2 px-3 py-1 rounded-lg text-sm ${
                    isLocked 
                      ? 'bg-red-600/20 border border-red-500/50 text-red-400'
                      : 'bg-green-600/20 border border-green-500/50 text-green-400'
                  }`}>
                    <span>{isLocked ? '🔒' : '🔓'}</span>
                    <span>{isLocked ? 'Protected from Service A' : 'Can be overridden by Service A'}</span>
                  </div>
                </div>
                <div className="text-sm text-slate-400 mb-4">
                  Based on your analysis of the {candleCount} candles, select the correct market direction:
                </div>
                <div className="flex flex-wrap gap-4">
                  {['bullish', 'bearish', 'ranged'].map((dir) => (
                    <button
                      key={dir}
                      onClick={() => {
                        onDirectionUpdate(dir, isLocked);
                        setCurrentDirection(dir);
                      }}
                      className={`px-6 py-3 rounded-lg font-medium border transition-all duration-200 flex items-center gap-2 hover:shadow-lg hover:-translate-y-0.5 cursor-pointer ${
                        currentDirection === dir
                          ? getDirectionColor(dir)
                          : 'text-slate-500 bg-slate-500/10 border-slate-700/50 hover:border-slate-500 hover:text-slate-300'
                      }`}
                    >
                      <span className="text-lg">{getDirectionIcon(dir)}</span>
                      <span className="capitalize">{dir}</span>
                    </button>
                  ))}
                  <button
                    onClick={onClose}
                    className="px-6 py-3 bg-slate-600 hover:bg-slate-700 active:bg-slate-800 text-white rounded-lg font-medium transition-all duration-200 flex items-center gap-2 hover:shadow-lg hover:shadow-slate-600/30 cursor-pointer"
                  >
                    <span>Cancel</span>
                  </button>
                </div>
              </div>
            </>
          )}
        </div>
      </div>
    </div>
  );
}