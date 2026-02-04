'use client';

import { useState, useEffect, useRef, useCallback } from 'react';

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
  onZonesUpdate: () => void;
}

export default function ChartModalLiquidation({ symbol, onClose, onZonesUpdate }: ChartModalLiquidationProps) {
  const [candles, setCandles] = useState<CandleData[]>([]);
  const [zones, setZones] = useState<ZoneData[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [candleCount, setCandleCount] = useState(70);
  const [timeframe, setTimeframe] = useState('4h');
  const [dragState, setDragState] = useState<{
    isDrawing: boolean;
    dragType: 'move' | 'resize' | null;
    zoneId: string | null;
    startY: number;
    initialHigh?: number;
    initialLow?: number;
  }>({
    isDrawing: false,
    dragType: null,
    zoneId: null,
    startY: 0,
  });
  
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const chartContainerRef = useRef<HTMLDivElement>(null);
  const animationFrameRef = useRef<number | undefined>(undefined);
  const lastDrawTimeRef = useRef<number>(0);
  const tempZonesRef = useRef<ZoneData[]>([]);
  const isDraggingRef = useRef(false);

  useEffect(() => {
    const fetchData = async () => {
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
        setZones(data.zones || []);
      } catch (err) {
        setError(err instanceof Error ? err.message : 'Failed to fetch chart data');
      } finally {
        setLoading(false);
      }
    };

    fetchData();
  }, [symbol, candleCount, timeframe]);

  useEffect(() => {
    if (candles.length > 0) {
      tempZonesRef.current = zones;
      drawChart();
    }
  }, [candles, zones]);

  // Cleanup animation frame on unmount
  useEffect(() => {
    return () => {
      if (animationFrameRef.current !== undefined) {
        cancelAnimationFrame(animationFrameRef.current);
      }
    };
  }, []);

  const drawChart = useCallback(() => {
    const canvas = canvasRef.current;
    if (!canvas || candles.length === 0) return;

    const ctx = canvas.getContext('2d');
    if (!ctx) return;

    const zonesToRender = isDraggingRef.current ? tempZonesRef.current : zones;

    // Clear canvas with dark background
    ctx.fillStyle = '#0f172a'; // slate-900
    ctx.fillRect(0, 0, canvas.width, canvas.height);

    // Calculate chart dimensions
    const padding = 40;
    const chartWidth = canvas.width - 2 * padding;
    const chartHeight = canvas.height - 2 * padding;

    // Find min/max prices
    const prices = candles.flatMap(c => [c.high, c.low, c.open, c.close]);
    const minPrice = Math.min(...prices);
    const maxPrice = Math.max(...prices);
    const priceRange = maxPrice - minPrice;
    
    // Add some padding to price range
    const paddedMin = minPrice - priceRange * 0.05;
    const paddedMax = maxPrice + priceRange * 0.05;
    const paddedRange = paddedMax - paddedMin;

    // Helper functions
    const priceToY = (price: number) => padding + ((paddedMax - price) / paddedRange) * chartHeight;
    
    // Draw price grid lines (reduce grid density for performance)
    ctx.strokeStyle = '#475569'; // slate-600
    ctx.lineWidth = 0.5;
    ctx.beginPath();
    for (let i = 0; i <= 5; i++) { // Reduced from 10 to 5 grid lines
      const price = paddedMin + (paddedRange * i) / 5;
      const y = priceToY(price);
      
      ctx.moveTo(padding, y);
      ctx.lineTo(canvas.width - padding, y);
      
      // Price labels
      ctx.fillStyle = '#94a3b8'; // slate-400
      ctx.font = '10px monospace';
      ctx.textAlign = 'right';
      ctx.fillText(price.toFixed(4), padding - 5, y + 3);
    }
    ctx.stroke();

    // Draw liquidation zones first (behind candles)
    zonesToRender.forEach(zone => {
      const topY = priceToY(zone.high);
      const bottomY = priceToY(zone.low);
      const zoneHeight = bottomY - topY;

      // Zone background
      ctx.fillStyle = zone.type === 'resistance' 
        ? 'rgba(239, 68, 68, 0.2)' // red-500 with opacity
        : 'rgba(34, 197, 94, 0.2)'; // green-500 with opacity
      ctx.fillRect(padding, topY, chartWidth, zoneHeight);

      // Zone borders
      ctx.strokeStyle = zone.type === 'resistance' 
        ? 'rgba(239, 68, 68, 0.8)' // red-500
        : 'rgba(34, 197, 94, 0.8)'; // green-500
      ctx.lineWidth = 1;
      ctx.setLineDash([5, 5]);
      
      // Top line
      ctx.beginPath();
      ctx.moveTo(padding, topY);
      ctx.lineTo(canvas.width - padding, topY);
      ctx.stroke();
      
      // Bottom line
      ctx.beginPath();
      ctx.moveTo(padding, bottomY);
      ctx.lineTo(canvas.width - padding, bottomY);
      ctx.stroke();
      
      ctx.setLineDash([]);

      // Zone label (only if zone is large enough)
      if (zoneHeight > 20) {
        ctx.fillStyle = zone.type === 'resistance' ? '#ef4444' : '#22c55e'; // red-500 : green-500
        ctx.font = '12px Inter, sans-serif';
        ctx.textAlign = 'left';
        ctx.fillText(
          `${zone.type.toUpperCase()} ${zone.high.toFixed(4)}-${zone.low.toFixed(4)}`,
          padding + 5,
          topY + 15
        );
      }
    });

    // Draw candles (optimized)
    const candleWidth = Math.max(2, chartWidth / candles.length * 0.8);
    const candleSpacing = chartWidth / candles.length;
    
    candles.forEach((candle, index) => {
      const x = padding + (index + 0.5) * candleSpacing;
      
      const openY = priceToY(candle.open);
      const closeY = priceToY(candle.close);
      const highY = priceToY(candle.high);
      const lowY = priceToY(candle.low);

      const isBullish = candle.close >= candle.open;
      
      // Draw wick (thin line from high to low)
      ctx.strokeStyle = isBullish ? '#10b981' : '#ef4444'; // green-500 : red-500
      ctx.lineWidth = 1;
      ctx.beginPath();
      ctx.moveTo(x, highY);
      ctx.lineTo(x, lowY);
      ctx.stroke();

      // Draw body (rectangle from open to close)
      const bodyTop = Math.min(openY, closeY);
      const bodyHeight = Math.abs(closeY - openY);
      
      if (isBullish) {
        ctx.fillStyle = '#10b981'; // green-500
        ctx.strokeStyle = '#10b981';
      } else {
        ctx.fillStyle = '#ef4444'; // red-500
        ctx.strokeStyle = '#ef4444';
      }
      
      ctx.lineWidth = 1;
      
      if (bodyHeight < 1) {
        // For doji candles, draw a thin line
        ctx.beginPath();
        ctx.moveTo(x - candleWidth/2, bodyTop);
        ctx.lineTo(x + candleWidth/2, bodyTop);
        ctx.stroke();
      } else {
        // Draw filled rectangle for the body
        ctx.fillRect(x - candleWidth/2, bodyTop, candleWidth, bodyHeight);
      }
    });

    // Draw timestamp labels (reduced frequency)
    ctx.fillStyle = '#94a3b8'; // slate-400
    ctx.font = '10px monospace';
    ctx.textAlign = 'center';
    const labelCount = Math.min(3, candles.length); // Reduced from 5 to 3 labels
    for (let i = 0; i < labelCount; i++) {
      const candleIndex = Math.floor(i * (candles.length - 1) / Math.max(1, labelCount - 1));
      const candle = candles[candleIndex];
      const x = padding + (candleIndex + 0.5) * candleSpacing;
      const date = new Date(candle.timestamp);
      ctx.fillText(
        date.toLocaleDateString(),
        x,
        canvas.height - 20
      );
    }
  }, [candles]); // Remove zones from dependencies

  const handleMouseDown = (e: React.MouseEvent<HTMLCanvasElement>) => {
    const canvas = canvasRef.current;
    if (!canvas) return;

    const rect = canvas.getBoundingClientRect();
    const y = e.clientY - rect.top;
    
    isDraggingRef.current = true;
    
    // Check if clicking on existing zone
    const clickedZone = getZoneAtY(y);
    
    if (clickedZone) {
      // Start moving existing zone
      tempZonesRef.current = [...zones]; // Copy current zones
      setDragState({
        isDrawing: false,
        dragType: 'move',
        zoneId: clickedZone.id,
        startY: y,
        initialHigh: clickedZone.high,
        initialLow: clickedZone.low,
      });
    } else {
      // Start drawing new zone - calculate price inline
      const padding = 40;
      const chartHeight = canvas.height - 2 * padding;
      const prices = candles.flatMap(c => [c.high, c.low, c.open, c.close]);
      const minPrice = Math.min(...prices);
      const maxPrice = Math.max(...prices);
      const priceRange = maxPrice - minPrice;
      const paddedMin = minPrice - priceRange * 0.05;
      const paddedMax = maxPrice + priceRange * 0.05;
      const paddedRange = paddedMax - paddedMin;
      const price = paddedMax - ((y - padding) / chartHeight) * paddedRange;
      
      const newZone: ZoneData = {
        id: Date.now().toString(),
        type: 'support', // Default to support, can be changed
        high: price,
        low: price,
        strength: 1,
        size_percent: 0.1,
      };
      
      // Add to temp zones for immediate rendering
      tempZonesRef.current = [...zones, newZone];
      
      setDragState({
        isDrawing: true,
        dragType: null,
        zoneId: newZone.id,
        startY: y,
      });
    }
  };

  const handleMouseMove = useCallback((e: React.MouseEvent<HTMLCanvasElement>) => {
    const canvas = canvasRef.current;
    if (!canvas || (!dragState.isDrawing && !dragState.dragType)) return;

    const rect = canvas.getBoundingClientRect();
    const y = e.clientY - rect.top;
    
    // Calculate price here to avoid dependency issues
    const padding = 40;
    const chartHeight = canvas.height - 2 * padding;
    const prices = candles.flatMap(c => [c.high, c.low, c.open, c.close]);
    const minPrice = Math.min(...prices);
    const maxPrice = Math.max(...prices);
    const priceRange = maxPrice - minPrice;
    const paddedMin = minPrice - priceRange * 0.05;
    const paddedMax = maxPrice + priceRange * 0.05;
    const paddedRange = paddedMax - paddedMin;
    const price = paddedMax - ((y - padding) / chartHeight) * paddedRange;

    // Update temp zones for smooth rendering during drag
    if (dragState.isDrawing && dragState.zoneId) {
      const startPrice = paddedMax - ((dragState.startY - padding) / chartHeight) * paddedRange;
      tempZonesRef.current = tempZonesRef.current.map(zone => {
        if (zone.id === dragState.zoneId) {
          return {
            ...zone,
            high: Math.max(startPrice, price),
            low: Math.min(startPrice, price),
          };
        }
        return zone;
      });
    } else if (dragState.dragType === 'move' && dragState.zoneId && dragState.initialHigh && dragState.initialLow) {
      const startPrice = paddedMax - ((dragState.startY - padding) / chartHeight) * paddedRange;
      const deltaPrice = startPrice - price;
      tempZonesRef.current = tempZonesRef.current.map(zone => {
        if (zone.id === dragState.zoneId) {
          return {
            ...zone,
            high: dragState.initialHigh! - deltaPrice,
            low: dragState.initialLow! - deltaPrice,
          };
        }
        return zone;
      });
    }

    // Throttled redraw using requestAnimationFrame
    if (!animationFrameRef.current) {
      animationFrameRef.current = requestAnimationFrame(() => {
        drawChart();
        animationFrameRef.current = undefined;
      });
    }
  }, [dragState.isDrawing, dragState.dragType, dragState.zoneId, dragState.startY, dragState.initialHigh, dragState.initialLow, candles, drawChart]);

  const handleMouseUp = useCallback(async () => {
    if (!isDraggingRef.current) return;
    
    isDraggingRef.current = false;
    
    // Update the actual zones state with the final positions
    if (dragState.zoneId) {
      setZones(tempZonesRef.current);
      // Save zones to backend (debounced)
      setTimeout(async () => {
        await saveZones();
      }, 100);
    }
    
    setDragState({
      isDrawing: false,
      dragType: null,
      zoneId: null,
      startY: 0,
    });
  }, [dragState.zoneId]);

  const yToPrice = useCallback((y: number): number => {
    const canvas = canvasRef.current;
    if (!canvas || candles.length === 0) return 0;

    const padding = 40;
    const chartHeight = canvas.height - 2 * padding;
    
    const prices = candles.flatMap(c => [c.high, c.low, c.open, c.close]);
    const minPrice = Math.min(...prices);
    const maxPrice = Math.max(...prices);
    const priceRange = maxPrice - minPrice;
    
    const paddedMin = minPrice - priceRange * 0.05;
    const paddedMax = maxPrice + priceRange * 0.05;
    const paddedRange = paddedMax - paddedMin;

    return paddedMax - ((y - padding) / chartHeight) * paddedRange;
  }, [candles]);

  const getZoneAtY = useCallback((y: number): ZoneData | null => {
    const price = yToPrice(y);
    return zones.find(zone => price >= zone.low && price <= zone.high) || null;
  }, [zones, yToPrice]);

  const saveZones = async () => {
    try {
      const response = await fetch(`http://localhost:8088/api/zones/${symbol}`, {
        method: 'PUT',
        headers: {
          'Content-Type': 'application/json',
        },
        body: JSON.stringify(zones),
      });

      if (!response.ok) {
        throw new Error('Failed to save zones');
      }

      onZonesUpdate();
    } catch (err) {
      console.error('Error saving zones:', err);
      setError(err instanceof Error ? err.message : 'Failed to save zones');
    }
  };

  const deleteZone = useCallback((zoneId: string) => {
    setZones(prev => prev.filter(zone => zone.id !== zoneId));
  }, []);

  const toggleZoneType = useCallback((zoneId: string) => {
    setZones(prev => prev.map(zone => {
      if (zone.id === zoneId) {
        return {
          ...zone,
          type: zone.type === 'support' ? 'resistance' : 'support' as 'support' | 'resistance',
        };
      }
      return zone;
    }));
  }, []);

  if (loading) {
    return (
      <div className="fixed inset-0 bg-black/60 backdrop-blur-sm flex items-center justify-center z-50 p-4">
        <div className="bg-slate-900 border border-slate-700 p-8 rounded-xl shadow-2xl">
          <div className="flex items-center gap-4">
            <div className="animate-spin rounded-full h-8 w-8 border-b-2 border-blue-500"></div>
            <div className="text-slate-300">Loading liquidation chart...</div>
          </div>
        </div>
      </div>
    );
  }

  if (error) {
    return (
      <div className="fixed inset-0 bg-black/60 backdrop-blur-sm flex items-center justify-center z-50 p-4">
        <div className="bg-slate-900 border border-slate-700 p-6 rounded-xl max-w-md shadow-2xl">
          <div className="text-center">
            <div className="text-red-400 text-lg mb-2">⚠️ Error</div>
            <div className="text-slate-400 mb-4">{error}</div>
            <button 
              onClick={onClose}
              className="px-4 py-2 bg-slate-700 hover:bg-slate-600 text-white rounded-lg transition-colors cursor-pointer"
            >
              Close
            </button>
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className="fixed inset-0 bg-black/60 backdrop-blur-sm flex items-center justify-center z-50 p-4">
      <div className="bg-slate-900 rounded-xl border border-slate-700 w-full max-w-5xl max-h-[90vh] overflow-hidden shadow-2xl">
        {/* Header */}
        <div className="p-6 border-b border-slate-700">
          <div className="flex justify-between items-start">
            <div>
              <h2 className="text-2xl font-bold bg-gradient-to-r from-white to-slate-400 bg-clip-text text-transparent">
                {symbol} - {timeframe.toUpperCase()} Liquidation Chart
              </h2>
              <p className="text-slate-400 text-sm">Interactive liquidation zones • Click and drag to create/move zones</p>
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
                {['1m', '5m', '15m', '1h', '4h', '1d'].map((tf) => (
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
                  className="px-2 py-1 bg-slate-700 hover:bg-slate-600 text-white rounded text-sm transition-colors cursor-pointer disabled:opacity-50 disabled:cursor-not-allowed"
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
                  className="px-2 py-1 bg-slate-700 hover:bg-slate-600 text-white rounded text-sm transition-colors cursor-pointer disabled:opacity-50 disabled:cursor-not-allowed"
                  disabled={candleCount >= 500}
                >
                  +10
                </button>
              </div>
            </div>

            {/* Action Button */}
            <button
              onClick={saveZones}
              className="px-4 py-2 bg-blue-600 hover:bg-blue-700 text-white rounded-lg text-sm font-medium transition-colors cursor-pointer shadow-lg shadow-blue-600/30"
            >
              💾 Save Zones
            </button>
          </div>
        </div>

        {/* Chart Content */}
        <div className="p-6 max-h-[calc(90vh-200px)] overflow-auto">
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
              <div ref={chartContainerRef} className="bg-slate-950 rounded-xl p-4 mb-6 border border-slate-800 shadow-inner">
                <canvas
                  ref={canvasRef}
                  width={900}
                  height={400}
                  className="w-full rounded-lg bg-slate-900 cursor-crosshair border border-slate-700 shadow-lg"
                  onMouseDown={handleMouseDown}
                  onMouseMove={handleMouseMove}
                  onMouseUp={handleMouseUp}
                />
              </div>

              {/* Zone List */}
              <div className="mb-6">
                <div className="flex items-center justify-between mb-4">
                  <h3 className="text-lg font-semibold text-white">Liquidation Zones</h3>
                  {zones.length > 0 && (
                    <div className="text-slate-400 text-sm">
                      {zones.filter(z => z.type === 'support').length} Support • {zones.filter(z => z.type === 'resistance').length} Resistance
                    </div>
                  )}
                </div>
                
                {zones.length === 0 ? (
                  <div className="bg-slate-800/50 border border-slate-700 rounded-xl p-8 text-center">
                    <div className="text-slate-400 text-4xl mb-3">🎯</div>
                    <div className="text-slate-400 mb-2">No zones defined</div>
                    <div className="text-slate-500 text-sm">Click and drag on the chart to create liquidation zones</div>
                  </div>
                ) : (
                  <div className="space-y-3">
                    {zones.map(zone => (
                      <div key={zone.id} className="bg-slate-800/50 border border-slate-700 rounded-xl p-4 hover:bg-slate-800/70 transition-colors">
                        <div className="flex items-center justify-between">
                          <div className="flex items-center gap-4">
                            <span className={`px-3 py-1 rounded-lg text-xs font-medium border transition-colors ${
                              zone.type === 'resistance' 
                                ? 'bg-red-500/10 text-red-400 border-red-500/30' 
                                : 'bg-green-500/10 text-green-400 border-green-500/30'
                            }`}>
                              {zone.type === 'resistance' ? '🔴 RESISTANCE' : '🟢 SUPPORT'}
                            </span>
                            <div className="flex flex-col">
                              <span className="text-sm font-mono text-slate-200">
                                {zone.high.toFixed(4)} - {zone.low.toFixed(4)}
                              </span>
                              <span className="text-xs text-slate-500">
                                Range: {((zone.high - zone.low) / zone.low * 100).toFixed(2)}% • Strength: {zone.strength}
                              </span>
                            </div>
                          </div>
                          <div className="flex gap-2">
                            <button
                              onClick={() => toggleZoneType(zone.id)}
                              className="px-3 py-1 text-xs bg-slate-700 hover:bg-slate-600 text-slate-300 rounded-lg transition-colors cursor-pointer border border-slate-600 hover:border-slate-500"
                            >
                              ↔️ Toggle
                            </button>
                            <button
                              onClick={() => deleteZone(zone.id)}
                              className="px-3 py-1 text-xs bg-red-600/20 hover:bg-red-600/30 text-red-400 rounded-lg transition-colors cursor-pointer border border-red-500/30 hover:border-red-500/50"
                            >
                              🗑️ Delete
                            </button>
                          </div>
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </div>

              {/* Instructions */}
              <div className="bg-blue-500/10 border border-blue-500/30 rounded-xl p-4">
                <div className="flex items-start gap-3">
                  <div className="text-blue-400 text-lg">💡</div>
                  <div>
                    <h4 className="font-medium text-blue-400 mb-2">How to use:</h4>
                    <div className="grid grid-cols-1 md:grid-cols-2 gap-2 text-sm text-blue-300">
                      <div className="flex items-center gap-2">
                        <span className="text-blue-400">•</span>
                        <span>Click and drag empty areas to create zones</span>
                      </div>
                      <div className="flex items-center gap-2">
                        <span className="text-blue-400">•</span>
                        <span>Drag existing zones to move them</span>
                      </div>
                      <div className="flex items-center gap-2">
                        <span className="text-blue-400">•</span>
                        <span>Use "Toggle" to switch support/resistance</span>
                      </div>
                      <div className="flex items-center gap-2">
                        <span className="text-blue-400">•</span>
                        <span>Click "Save Zones" to persist changes</span>
                      </div>
                    </div>
                  </div>
                </div>
              </div>
            </>
          )}
        </div>
      </div>
    </div>
  );
}