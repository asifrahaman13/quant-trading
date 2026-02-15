"use client";

import React, {
  useState,
  useEffect,
  useRef,
  useCallback,
  useMemo,
} from "react";
import { X, Plus, Trash2, RotateCcw, Save, Maximize2 } from "lucide-react";
import {
  createChart,
  ColorType,
  LineStyle,
  CrosshairMode,
  IChartApi,
  CandlestickData,
  UTCTimestamp,
  MouseEventParams,
  CandlestickSeries,
  BaselineSeries,
} from "lightweight-charts";
import { formatPriceWithPrecision } from "../utils/precision";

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
  type: "support" | "resistance";
  high: number;
  low: number;
  strength: number;
  size_percent: number;
}

interface ChartModalLiquidationProps {
  symbol: string;
  timeframe?: string;
  isOpen?: boolean;
  onClose: () => void;
  onZonesUpdate?: (zones: ZoneData[]) => void;
}

const CHART_SERVER_URL =
  process.env.NEXT_PUBLIC_CHART_SERVER_URL || "http://localhost:4000";

const ChartModalLiquidation: React.FC<ChartModalLiquidationProps> = ({
  symbol,
  timeframe = "4h",
  isOpen = true,
  onClose,
  onZonesUpdate,
}) => {
  // State management
  const [candles, setCandles] = useState<CandleData[]>([]);
  const [zones, setZones] = useState<ZoneData[]>([]);
  const [isLoading, setIsLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [selectedZone, setSelectedZone] = useState<ZoneData | null>(null);
  const [dragMode, setDragMode] = useState<
    "move" | "resize-top" | "resize-bottom" | null
  >(null);
  const [candleCount, setCandleCount] = useState(70);
  const [isLocked, setIsLocked] = useState(false);

  // Drag state
  const [isDragging, setIsDragging] = useState(false);
  const [dragStartPrice, setDragStartPrice] = useState<number>(0);
  const [dragStartZone, setDragStartZone] = useState<ZoneData | null>(null);
  const [currentCursorStyle, setCurrentCursorStyle] =
    useState<string>("default");

  // Local editing state for input fields
  const [editingHigh, setEditingHigh] = useState<string>("");
  const [editingLow, setEditingLow] = useState<string>("");
  const [isEditingHigh, setIsEditingHigh] = useState(false);
  const [isEditingLow, setIsEditingLow] = useState(false);
  const [isSaving, setIsSaving] = useState(false);

  // Chart refs
  const chartContainerRef = useRef<HTMLDivElement>(null);
  const chartRef = useRef<IChartApi | null>(null);
  const candlestickSeriesRef = useRef<any>(null);
  const zoneShapesRef = useRef<Map<string, any>>(new Map());

  // Refs for stable references in event handlers
  const zonesRef = useRef(zones);
  const selectedZoneRef = useRef(selectedZone);
  const isDraggingRef = useRef(isDragging);
  const dragModeRef = useRef(dragMode);

  // Keep refs in sync with state
  useEffect(() => {
    zonesRef.current = zones;
  }, [zones]);
  useEffect(() => {
    selectedZoneRef.current = selectedZone;
  }, [selectedZone]);
  useEffect(() => {
    isDraggingRef.current = isDragging;
  }, [isDragging]);
  useEffect(() => {
    dragModeRef.current = dragMode;
  }, [dragMode]);

  // Fetch candle data and zones together
  const fetchData = useCallback(async () => {
    if (!symbol || !isOpen) return;

    setIsLoading(true);
    setError(null);

    try {
      console.log("🔄 Fetching data for symbol:", symbol);
      const response = await fetch(
        `${CHART_SERVER_URL}/api/candles/${symbol}?timeframe=${timeframe}&limit=${candleCount}`
      );

      if (!response.ok) {
        throw new Error(`HTTP error! status: ${response.status}`);
      }

      const data: {
        symbol: string;
        candles: CandleData[];
        zones?: ZoneData[];
        locked?: boolean;
        manual_override?: boolean;
      } = await response.json();

      console.log("✅ Data fetched successfully:", {
        symbol: data.symbol,
        candlesCount: data.candles?.length || 0,
        zonesCount: data.zones?.length || 0,
        zones: data.zones,
        locked: data.locked,
        manual_override: data.manual_override,
      });

      if (!Array.isArray(data.candles)) {
        throw new Error("Invalid response format");
      }

      setCandles(data.candles);

      // Set lock state from server response
      if (typeof data.locked === "boolean") {
        setIsLocked(data.locked);
      }

      // Properly map zones with validation
      const loadedZones = (data.zones || []).map((zone, index) => ({
        id: zone.id || `backend_zone_${index}`,
        type: (zone.type as "support" | "resistance") || "support",
        high: typeof zone.high === "number" ? zone.high : 0,
        low: typeof zone.low === "number" ? zone.low : 0,
        strength: typeof zone.strength === "number" ? zone.strength : 1,
        size_percent:
          typeof zone.size_percent === "number" ? zone.size_percent : 1,
      }));

      console.log("📊 Mapped zones:", loadedZones);
      setZones(loadedZones);
    } catch (err) {
      console.error("❌ Error fetching data:", err);
      setError(err instanceof Error ? err.message : "Failed to fetch data");
    } finally {
      setIsLoading(false);
    }
  }, [symbol, timeframe, candleCount, isOpen]);

  // Save zones to backend
  const saveZones = useCallback(
    async (zonesToSave: ZoneData[]) => {
      if (!symbol) return;

      try {
        // Include lock state in the request body
        const requestBody = {
          zones: zonesToSave,
          locked: isLocked,
          manual_override: true,
          timestamp: new Date().toISOString(),
        };

        const response = await fetch(
          `${CHART_SERVER_URL}/api/zones/${symbol}`,
          {
            method: "PUT",
            headers: {
              "Content-Type": "application/json",
            },
            body: JSON.stringify(requestBody),
          }
        );

        if (!response.ok) {
          throw new Error(`HTTP error! status: ${response.status}`);
        }
      } catch (err) {
        console.error("Error saving zones:", err);
        setError(err instanceof Error ? err.message : "Failed to save zones");
      }
    },
    [symbol, isLocked]
  );

  // Convert candle data for Lightweight Charts
  const chartData = useMemo((): CandlestickData[] => {
    return candles.map(candle => ({
      time: (candle.timestamp / 1000) as UTCTimestamp,
      open: candle.open,
      high: candle.high,
      low: candle.low,
      close: candle.close,
    }));
  }, [candles]);

  // Initialize chart
  useEffect(() => {
    if (!chartContainerRef.current || !isOpen) return;

    const chart = createChart(chartContainerRef.current, {
      layout: {
        background: { type: ColorType.Solid, color: "#0f172a" },
        textColor: "#d1d5db",
      },
      grid: {
        vertLines: { color: "#374151" },
        horzLines: { color: "#374151" },
      },
      crosshair: {
        mode: CrosshairMode.Normal,
        vertLine: {
          color: "#9ca3af",
          width: 1,
          style: LineStyle.Solid,
        },
        horzLine: {
          color: "#9ca3af",
          width: 1,
          style: LineStyle.Solid,
        },
      },
      rightPriceScale: {
        borderColor: "#374151",
        textColor: "#9ca3af",
      },
      timeScale: {
        borderColor: "#374151",
      },
      width: chartContainerRef.current.clientWidth,
      height: 500,
    });

    const candlestickSeries = chart.addSeries(CandlestickSeries, {
      upColor: "#22c55e",
      downColor: "#ef4444",
      borderDownColor: "#ef4444",
      borderUpColor: "#22c55e",
      wickDownColor: "#ef4444",
      wickUpColor: "#22c55e",
    });

    chartRef.current = chart;
    candlestickSeriesRef.current = candlestickSeries;

    // Cleanup function
    return () => {
      chart.remove();
      chartRef.current = null;
      candlestickSeriesRef.current = null;
      zoneShapesRef.current.clear();
    };
  }, [isOpen]);

  // Event handlers - separate useEffect to avoid chart recreation
  useEffect(() => {
    if (!chartRef.current || !candlestickSeriesRef.current || !isOpen) return;

    const chart = chartRef.current;
    const candlestickSeries = candlestickSeriesRef.current;

    console.log("Setting up chart event handlers...");

    // Handle chart click for zone selection, creation, and drag start
    const handleChartClick = (param: MouseEventParams) => {
      console.log("=== CHART CLICK EVENT ===");
      console.log("Click param:", param);

      if (!param.time || !param.point) {
        console.log("❌ No time or point in click event");
        return;
      }

      const price = candlestickSeries.coordinateToPrice(param.point.y);
      if (!price) {
        console.log("❌ Could not get price from coordinates");
        return;
      }

      console.log("✅ Chart clicked at price:", price);
      console.log("✅ Available zones:", zonesRef.current.length);

      // Check if click is near an existing zone
      let clickedZone = null;
      const clickDetails = [];

      for (const zone of zonesRef.current) {
        const zoneHeight = zone.high - zone.low;
        const tolerance = Math.max(zoneHeight * 0.2, 0.0001);
        const inZone =
          price >= zone.low - tolerance && price <= zone.high + tolerance;

        clickDetails.push({
          id: zone.id,
          range: `[${zone.low.toFixed(8)}-${zone.high.toFixed(8)}]`,
          tolerance: tolerance.toFixed(8),
          price: price.toFixed(8),
          inZone,
        });

        if (inZone && !clickedZone) {
          clickedZone = zone;
        }
      }

      console.log("Zone check details:", clickDetails);

      if (clickedZone) {
        console.log("🎯 Found clicked zone:", clickedZone.id);

        // Determine drag mode based on click position
        const zoneHeight = clickedZone.high - clickedZone.low;
        const topThreshold = clickedZone.high - zoneHeight * 0.3; // Top 30% for resize-top
        const bottomThreshold = clickedZone.low + zoneHeight * 0.3; // Bottom 30% for resize-bottom

        let mode: "move" | "resize-top" | "resize-bottom";
        if (price >= topThreshold) {
          mode = "resize-top";
        } else if (price <= bottomThreshold) {
          mode = "resize-bottom";
        } else {
          mode = "move";
        }

        console.log("🎯 Drag mode determined:", mode);
        console.log("🎯 Thresholds:", {
          price: price.toFixed(8),
          top: topThreshold.toFixed(8),
          bottom: bottomThreshold.toFixed(8),
        });

        // Start drag operation
        console.log("🚀 Starting drag operation...");
        setIsDragging(true);
        setDragMode(mode);
        setDragStartPrice(price);
        setDragStartZone({ ...clickedZone });

        // Select the zone
        setSelectedZone(clickedZone);

        console.log("✅ Drag operation started:", {
          mode,
          startPrice: price,
          zoneId: clickedZone.id,
          isDragging: true,
        });
      } else {
        console.log("➕ No zone found, creating new zone");

        // Create new zone at clicked price
        if (candles.length > 0) {
          const priceRange =
            Math.max(...candles.map(c => c.high)) -
            Math.min(...candles.map(c => c.low));
          const zoneSize = priceRange * 0.02; // 2% of price range

          const newZone: ZoneData = {
            id: `zone_${Date.now()}`,
            type: "support",
            high: price + zoneSize / 2,
            low: price - zoneSize / 2,
            strength: 1,
            size_percent: 2.0,
          };

          console.log("✅ Creating new zone:", newZone);

          const updatedZones = [...zonesRef.current, newZone];
          setZones(updatedZones);
          setSelectedZone(newZone);
          onZonesUpdate?.(updatedZones);
        }
      }
      console.log("=== END CHART CLICK ===\n");
    };

    // Handle mouse move for drag operations and cursor styling
    const handleCrosshairMove = (param: MouseEventParams) => {
      if (!param.point) return;

      const price = candlestickSeries.coordinateToPrice(param.point.y);
      if (!price) return;

      // Handle active dragging
      if (isDraggingRef.current && dragStartZone && dragModeRef.current) {
        const priceDelta = price - dragStartPrice;
        const currentZone = zonesRef.current.find(
          z => z.id === dragStartZone.id
        );

        console.log("🔄 DRAGGING:", {
          mode: dragModeRef.current,
          currentPrice: price.toFixed(8),
          startPrice: dragStartPrice.toFixed(8),
          delta: priceDelta.toFixed(8),
          zoneFound: !!currentZone,
        });

        if (currentZone) {
          let updatedZone: ZoneData;

          switch (dragModeRef.current) {
            case "move":
              // Move entire zone
              updatedZone = {
                ...currentZone,
                high: dragStartZone.high + priceDelta,
                low: dragStartZone.low + priceDelta,
              };
              console.log("📦 Moving zone:", {
                originalHigh: dragStartZone.high.toFixed(8),
                originalLow: dragStartZone.low.toFixed(8),
                newHigh: updatedZone.high.toFixed(8),
                newLow: updatedZone.low.toFixed(8),
              });
              break;

            case "resize-top": {
              // Resize from top (change high value)
              const newHigh = dragStartZone.high + priceDelta;
              updatedZone = {
                ...currentZone,
                high: Math.max(newHigh, currentZone.low + 0.0001), // Ensure high > low
              };
              console.log("⬆️ Resizing top:", {
                originalHigh: dragStartZone.high.toFixed(8),
                newHigh: updatedZone.high.toFixed(8),
                lowConstraint: currentZone.low.toFixed(8),
              });
              break;
            }

            case "resize-bottom": {
              // Resize from bottom (change low value)
              const newLow = dragStartZone.low + priceDelta;
              updatedZone = {
                ...currentZone,
                low: Math.min(newLow, currentZone.high - 0.0001), // Ensure low < high
              };
              console.log("⬇️ Resizing bottom:", {
                originalLow: dragStartZone.low.toFixed(8),
                newLow: updatedZone.low.toFixed(8),
                highConstraint: currentZone.high.toFixed(8),
              });
              break;
            }

            default:
              console.log("❌ Unknown drag mode:", dragModeRef.current);
              return;
          }

          // Update zone immediately for smooth dragging
          const updatedZones = zonesRef.current.map(z =>
            z.id === dragStartZone.id ? updatedZone : z
          );

          console.log(
            "✅ Updating zones array, total zones:",
            updatedZones.length
          );
          setZones(updatedZones);
          setSelectedZone(updatedZone);
        } else {
          console.log("❌ Current zone not found for dragging");
        }
      } else {
        // Handle cursor styling when not dragging
        const hoveredZone = zonesRef.current.find(zone => {
          const zoneHeight = zone.high - zone.low;
          const tolerance = Math.max(zoneHeight * 0.2, 0.0001);
          return (
            price >= zone.low - tolerance && price <= zone.high + tolerance
          );
        });

        if (hoveredZone) {
          const zoneHeight = hoveredZone.high - hoveredZone.low;
          const topThreshold = hoveredZone.high - zoneHeight * 0.3;
          const bottomThreshold = hoveredZone.low + zoneHeight * 0.3;

          let cursorStyle: string;
          if (price >= topThreshold || price <= bottomThreshold) {
            cursorStyle = "cursor-ns-resize";
          } else {
            cursorStyle = "cursor-grab";
          }

          setCurrentCursorStyle(cursorStyle);
        } else {
          setCurrentCursorStyle("cursor-crosshair");
        }
      }
    };

    // Handle mouse up to end drag operations
    const handleMouseUp = () => {
      if (isDraggingRef.current) {
        console.log("Ending drag operation");

        setIsDragging(false);
        setDragMode(null);
        setDragStartPrice(0);
        setDragStartZone(null);

        // Trigger save to backend after drag completion
        onZonesUpdate?.(zonesRef.current);

        console.log("Drag operation completed and saved");
      }
    };

    // Subscribe to chart events
    console.log("Subscribing to chart events...");
    chart.subscribeClick(handleChartClick);
    chart.subscribeCrosshairMove(handleCrosshairMove);

    // Add global mouse event listeners for drag completion
    document.addEventListener("mouseup", handleMouseUp);

    // Cleanup event listeners
    return () => {
      console.log("Cleaning up chart event handlers");
      chart.unsubscribeClick(handleChartClick);
      chart.unsubscribeCrosshairMove(handleCrosshairMove);
      document.removeEventListener("mouseup", handleMouseUp);
    };
  }, [isOpen, onZonesUpdate, candles]);

  // Update chart data
  useEffect(() => {
    if (!candlestickSeriesRef.current || chartData.length === 0) return;

    candlestickSeriesRef.current.setData(chartData);

    // Fit content after data is loaded
    if (chartRef.current) {
      chartRef.current.timeScale().fitContent();
    }
  }, [chartData]);

  // Draw zones as filled rectangles using multiple price lines for better visibility
  useEffect(() => {
    if (
      !chartRef.current ||
      !candlestickSeriesRef.current ||
      chartData.length === 0
    )
      return;

    console.log(
      "Re-rendering zones, selectedZone:",
      selectedZone?.id,
      "zones count:",
      zones.length
    );

    // Clear existing zone drawings - FORCE CLEAR ALL
    console.log("Clearing", zoneShapesRef.current.size, "existing zone shapes");

    // Clear all stored references and force remove everything
    const currentChart = chartRef.current;
    const currentCandlestickSeries = candlestickSeriesRef.current;

    zoneShapesRef.current.forEach((item, key) => {
      try {
        if (key.includes("-baseline")) {
          // It's a baseline series
          currentChart.removeSeries(item);
          console.log("Removed baseline series for key:", key);
        } else if (key.includes("-line")) {
          // It's a price line (top-line or bottom-line)
          currentCandlestickSeries.removePriceLine(item);
          console.log("Removed price line for key:", key);
        }
      } catch (e) {
        console.warn("Error removing zone item:", key, e);
      }
    });

    // Clear the map completely
    zoneShapesRef.current.clear();
    console.log(
      "Cleared all zone shapes, map size now:",
      zoneShapesRef.current.size
    );

    // Small delay to ensure cleanup is complete before redrawing
    setTimeout(() => {
      // Create filled zones using baseline series for proper rectangle fill
      zones.forEach((zone, _index) => {
        if (!chartRef.current || !candlestickSeriesRef.current) return;

        const isSelected = selectedZone?.id === zone.id;
        const borderColor = zone.type === "support" ? "#22c55e" : "#ef4444";
        const fillColor =
          zone.type === "support" ? "rgba(34, 197, 94, " : "rgba(239, 68, 68, ";
        const opacity = isSelected ? "0.3" : "0.2";

        console.log(
          `Rendering zone ${zone.id}, selected: ${isSelected}, opacity: ${opacity}`
        );

        try {
          // Create a baseline series to show filled zone rectangles
          const baselineSeries = chartRef.current.addSeries(BaselineSeries, {
            baseValue: {
              type: "price",
              price: zone.low,
            },
            topLineColor: "transparent", // Hide the line itself
            topFillColor1: `${fillColor + opacity})`,
            topFillColor2: `${fillColor + parseFloat(opacity) * 0.5})`,
            bottomLineColor: "transparent",
            bottomFillColor1: `${fillColor + opacity})`,
            bottomFillColor2: `${fillColor + parseFloat(opacity) * 0.5})`,
            crosshairMarkerVisible: false,
            lastValueVisible: false,
            priceLineVisible: false,
          });

          // Create baseline data - all points at zone.high
          // This creates fill between baseline (zone.low) and data points (zone.high)
          const zoneData = chartData.map(candle => ({
            time: candle.time,
            value: zone.high,
          }));

          baselineSeries.setData(zoneData);

          // Add clear boundary lines
          const topLine = candlestickSeriesRef.current.createPriceLine({
            price: zone.high,
            color: borderColor,
            lineWidth: isSelected ? 2 : 1,
            lineStyle: LineStyle.Solid,
            axisLabelVisible: true,
            title: `${zone.type.toUpperCase()}: ${formatPriceWithPrecision(zone.low, symbol)}-${formatPriceWithPrecision(zone.high, symbol)}${isSelected ? " (SELECTED)" : ""}`,
          });

          const bottomLine = candlestickSeriesRef.current.createPriceLine({
            price: zone.low,
            color: borderColor,
            lineWidth: isSelected ? 2 : 1,
            lineStyle: LineStyle.Solid,
            axisLabelVisible: true,
            title: "",
          });

          zoneShapesRef.current.set(`${zone.id}-baseline`, baselineSeries);
          zoneShapesRef.current.set(`${zone.id}-top-line`, topLine);
          zoneShapesRef.current.set(`${zone.id}-bottom-line`, bottomLine);
        } catch (error) {
          console.error("Error creating zone visualization:", error);

          // Fallback to just price lines if baseline series fails
          const topLine = candlestickSeriesRef.current.createPriceLine({
            price: zone.high,
            color: borderColor,
            lineWidth: isSelected ? 3 : 2,
            lineStyle: LineStyle.Solid,
            axisLabelVisible: true,
            title: `${zone.type.toUpperCase()}: ${formatPriceWithPrecision(zone.low, symbol)}-${formatPriceWithPrecision(zone.high, symbol)}${isSelected ? " (SELECTED)" : ""}`,
          });

          const bottomLine = candlestickSeriesRef.current.createPriceLine({
            price: zone.low,
            color: borderColor,
            lineWidth: isSelected ? 3 : 2,
            lineStyle: LineStyle.Solid,
            axisLabelVisible: true,
            title: "",
          });

          zoneShapesRef.current.set(`${zone.id}-top-line`, topLine);
          zoneShapesRef.current.set(`${zone.id}-bottom-line`, bottomLine);
        }
      });
    }, 10); // Small delay to ensure cleanup is complete
  }, [zones, selectedZone, chartData]);

  // Fetch data when modal opens
  useEffect(() => {
    if (isOpen && symbol) {
      fetchData();
    }
  }, [isOpen, symbol, fetchData]);

  // Handle window resize
  useEffect(() => {
    const handleResize = () => {
      if (chartRef.current && chartContainerRef.current) {
        chartRef.current.applyOptions({
          width: chartContainerRef.current.clientWidth,
        });
      }
    };

    window.addEventListener("resize", handleResize);
    return () => window.removeEventListener("resize", handleResize);
  }, []);

  // Zone management functions
  const addZone = useCallback(() => {
    if (candles.length === 0) return;

    const prices = candles.flatMap(c => [c.high, c.low]);
    const maxPrice = Math.max(...prices);
    const minPrice = Math.min(...prices);
    const priceRange = maxPrice - minPrice;

    const newZone: ZoneData = {
      id: Date.now().toString(),
      type: "support",
      high: maxPrice - priceRange * 0.3,
      low: maxPrice - priceRange * 0.35,
      strength: 1,
      size_percent: 0.1,
    };

    const updatedZones = [...zones, newZone];
    setZones(updatedZones);
    onZonesUpdate?.(updatedZones);
  }, [candles, zones, onZonesUpdate]);

  const deleteZone = useCallback(
    (zoneId: string) => {
      const updatedZones = zones.filter(z => z.id !== zoneId);
      setZones(updatedZones);

      // Immediately notify parent
      onZonesUpdate?.(updatedZones);

      if (selectedZone?.id === zoneId) {
        setSelectedZone(null);
      }
    },
    [zones, selectedZone, onZonesUpdate]
  );

  const updateZone = useCallback(
    (zoneId: string, updates: Partial<ZoneData>) => {
      const updatedZones = zones.map(z =>
        z.id === zoneId ? { ...z, ...updates } : z
      );
      setZones(updatedZones);

      // Immediately notify parent
      onZonesUpdate?.(updatedZones);

      if (selectedZone?.id === zoneId) {
        setSelectedZone(prev => (prev ? { ...prev, ...updates } : null));
      }
    },
    [zones, selectedZone, onZonesUpdate]
  );

  // Reset editing state when selectedZone changes
  useEffect(() => {
    setIsEditingHigh(false);
    setIsEditingLow(false);
    setEditingHigh("");
    setEditingLow("");
  }, [selectedZone?.id]);

  const handleSave = useCallback(async () => {
    try {
      setIsSaving(true);
      await saveZones(zones);

      // Refresh data from backend after successful save
      await fetchData();

      // Also notify parent component
      onZonesUpdate?.(zones);

      console.log("[ChartModalLiquidation] Zones saved and data refreshed");
    } catch (error) {
      console.error("[ChartModalLiquidation] Save failed:", error);
      setError("Failed to save zones");
    } finally {
      setIsSaving(false);
    }
  }, [zones, saveZones, fetchData, onZonesUpdate]);

  const handleReset = useCallback(() => {
    fetchData();
    setSelectedZone(null);
  }, [fetchData]);

  const handleZoomOut = useCallback(() => {
    if (chartRef.current) {
      chartRef.current.timeScale().fitContent();
    }
  }, []);

  if (!isOpen) return null;

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black bg-opacity-50 p-4">
      <div className="flex h-[90vh] w-full max-w-7xl flex-col rounded-lg bg-slate-900">
        {/* Header */}
        <div className="flex items-center justify-between border-b border-slate-700 p-4">
          <div className="flex items-center gap-4">
            <h2 className="text-xl font-bold text-white">
              {symbol} - {timeframe.toUpperCase()} Liquidation Chart
            </h2>
            <div className="flex items-center gap-2 text-sm text-slate-300">
              <span>
                {zones.filter(z => z.type === "support").length} Support Zones
              </span>
              <span>•</span>
              <span>
                {zones.filter(z => z.type === "resistance").length} Resistance
                Zones
              </span>
              {selectedZone && (
                <>
                  <span>•</span>
                  <span
                    className={`font-medium ${selectedZone.type === "support" ? "text-green-400" : "text-red-400"}`}
                  >
                    {selectedZone.type.toUpperCase()} Zone Selected
                  </span>
                </>
              )}
              {isDragging && dragMode && (
                <>
                  <span>•</span>
                  <span className="animate-pulse font-medium text-blue-400">
                    {dragMode === "move"
                      ? "🔄 Moving Zone"
                      : dragMode === "resize-top"
                        ? "⬆️ Resizing Top"
                        : dragMode === "resize-bottom"
                          ? "⬇️ Resizing Bottom"
                          : ""}
                  </span>
                </>
              )}
            </div>
          </div>
          <button
            onClick={onClose}
            className="cursor-pointer rounded-lg p-2 transition-colors hover:bg-slate-700"
          >
            <X className="h-5 w-5 text-slate-300" />
          </button>
        </div>

        {/* Controls */}
        <div className="flex items-center justify-between border-b border-slate-700 p-4">
          <div className="flex items-center gap-4">
            {/* Candle Count Input */}
            <div className="flex items-center gap-2">
              <label className="text-sm text-slate-300">Candles:</label>
              <input
                type="number"
                min="10"
                max="500"
                value={candleCount}
                onChange={e => setCandleCount(parseInt(e.target.value) || 70)}
                className="w-20 rounded border border-slate-600 bg-slate-700 px-2 py-1 text-sm text-white"
              />
            </div>

            {/* Lock Toggle */}
            <div className="flex items-center gap-2">
              <label className="text-sm text-slate-300">Lock:</label>
              <button
                onClick={() => setIsLocked(!isLocked)}
                className={`cursor-pointer rounded px-3 py-1 text-sm font-medium transition-colors ${
                  isLocked
                    ? "bg-red-600 text-white hover:bg-red-700"
                    : "bg-green-600 text-white hover:bg-green-700"
                }`}
              >
                {isLocked ? "Locked" : "Unlocked"}
              </button>
            </div>

            {/* Manual Zone Creation */}
            <div className="flex items-center gap-2">
              <button
                onClick={() => {
                  const currentPrice = candles[candles.length - 1]?.close || 1;
                  const newZone: ZoneData = {
                    id: `manual_${Date.now()}`,
                    type: "support",
                    high: currentPrice * 1.005,
                    low: currentPrice * 0.995,
                    strength: 3,
                    size_percent: 1.0,
                  };
                  const updatedZones = [...zones, newZone];
                  setZones(updatedZones);
                  setSelectedZone(newZone);
                  onZonesUpdate?.(updatedZones);
                }}
                className="flex cursor-pointer items-center gap-1 rounded bg-green-600 px-2 py-1 text-xs font-medium text-white transition-colors hover:bg-green-700"
              >
                <Plus className="h-3 w-3" />
                Support
              </button>

              <button
                onClick={() => {
                  const currentPrice = candles[candles.length - 1]?.close || 1;
                  const newZone: ZoneData = {
                    id: `manual_${Date.now()}`,
                    type: "resistance",
                    high: currentPrice * 1.005,
                    low: currentPrice * 0.995,
                    strength: 3,
                    size_percent: 1.0,
                  };
                  const updatedZones = [...zones, newZone];
                  setZones(updatedZones);
                  setSelectedZone(newZone);
                  onZonesUpdate?.(updatedZones);
                }}
                className="flex cursor-pointer items-center gap-1 rounded bg-red-600 px-2 py-1 text-xs font-medium text-white transition-colors hover:bg-red-700"
              >
                <Plus className="h-3 w-3" />
                Resistance
              </button>

              {/* Debug button */}
              <button
                onClick={() => {
                  console.clear();
                  console.log("=== 🔍 COMPREHENSIVE DEBUG INFO ===");
                  console.log("📊 Zones state:", zones);
                  console.log("📊 ZonesRef current:", zonesRef.current);
                  console.log("🎯 Selected zone:", selectedZone);
                  console.log(
                    "🖱️ Is dragging:",
                    isDragging,
                    "isDraggingRef:",
                    isDraggingRef.current
                  );
                  console.log(
                    "🎛️ Drag mode:",
                    dragMode,
                    "dragModeRef:",
                    dragModeRef.current
                  );
                  console.log("📍 Drag start price:", dragStartPrice);
                  console.log("🗂️ Drag start zone:", dragStartZone);
                  console.log(
                    "🖼️ Chart ref:",
                    chartRef.current ? "Available" : "NULL"
                  );
                  console.log(
                    "📈 Candlestick series ref:",
                    candlestickSeriesRef.current ? "Available" : "NULL"
                  );
                  console.log(
                    "🎨 Zone shapes count:",
                    zoneShapesRef.current.size
                  );
                  console.log(
                    "🎨 Zone shape keys:",
                    Array.from(zoneShapesRef.current.keys())
                  );
                  console.log("🖱️ Current cursor style:", currentCursorStyle);
                  console.log("📊 Candles loaded:", candles.length);
                  console.log("🔢 Chart data length:", chartData.length);

                  // Test coordinate conversion
                  if (
                    chartRef.current &&
                    candlestickSeriesRef.current &&
                    candles.length > 0
                  ) {
                    const testPrice =
                      candles[candles.length - 1]?.close || 50000;
                    console.log(
                      "🧪 Testing coordinate conversion at price:",
                      testPrice
                    );

                    // Test if we can convert price to coordinate and back
                    try {
                      const coord =
                        candlestickSeriesRef.current.priceToCoordinate(
                          testPrice
                        );
                      const backToPrice =
                        candlestickSeriesRef.current.coordinateToPrice(coord);
                      console.log("✅ Price->Coord->Price test:", {
                        original: testPrice,
                        coordinate: coord,
                        converted: backToPrice,
                        success:
                          Math.abs(testPrice - (backToPrice || 0)) < 0.01,
                      });
                    } catch (e) {
                      console.log("❌ Coordinate conversion test failed:", e);
                    }
                  }

                  console.log("=== END DEBUG ===\n");

                  // Force refetch data to see what's loaded
                  console.log("🔄 Force refreshing data...");
                  fetchData();
                }}
                className="cursor-pointer rounded bg-purple-600 px-2 py-1 text-xs font-medium text-white transition-colors hover:bg-purple-700"
              >
                🔍 Debug
              </button>

              {/* Test Drag button */}
              <button
                onClick={() => {
                  if (zones.length > 0) {
                    console.log("🧪 TESTING DRAG ON FIRST ZONE");
                    const firstZone = zones[0];
                    console.log("Zone to test:", firstZone);

                    // Simulate starting drag
                    setIsDragging(true);
                    setDragMode("move");
                    setDragStartPrice((firstZone.high + firstZone.low) / 2);
                    setDragStartZone({ ...firstZone });
                    setSelectedZone(firstZone);

                    console.log(
                      "✅ Drag simulation started, move mouse to test"
                    );

                    // Auto-end drag after 3 seconds for testing
                    setTimeout(() => {
                      console.log("🛑 Auto-ending test drag");
                      setIsDragging(false);
                      setDragMode(null);
                      setDragStartPrice(0);
                      setDragStartZone(null);
                    }, 3000);
                  } else {
                    console.log("❌ No zones available to test");
                  }
                }}
                className="cursor-pointer rounded bg-orange-600 px-2 py-1 text-xs font-medium text-white transition-colors hover:bg-orange-700"
              >
                🧪 Test Drag
              </button>
            </div>
          </div>

          {/* Action Buttons */}
          <div className="flex items-center gap-2">
            <button
              onClick={addZone}
              className="flex cursor-pointer items-center gap-2 rounded bg-blue-600 px-3 py-1 text-sm text-white transition-colors hover:bg-blue-700"
            >
              <Plus className="h-4 w-4" />
              Add Zone
            </button>

            <button
              onClick={handleZoomOut}
              className="cursor-pointer rounded p-1 transition-colors hover:bg-slate-700"
              title="Fit Content"
            >
              <Maximize2 className="h-4 w-4 text-slate-300" />
            </button>

            <button
              onClick={handleReset}
              className="flex cursor-pointer items-center gap-2 rounded bg-slate-600 px-3 py-1 text-sm text-white transition-colors hover:bg-slate-700"
            >
              <RotateCcw className="h-4 w-4" />
              Reset
            </button>

            <button
              onClick={handleSave}
              disabled={isSaving}
              className={`flex items-center gap-2 rounded px-3 py-1 text-sm transition-colors ${
                isSaving
                  ? "cursor-not-allowed bg-gray-600"
                  : "cursor-pointer bg-green-600 hover:bg-green-700"
              } text-white`}
            >
              <Save className="h-4 w-4" />
              {isSaving ? "Saving..." : "Save"}
            </button>
          </div>
        </div>

        {/* Instructions */}
        <div className="border-b border-slate-700 bg-slate-800/50 p-4">
          <div className="text-xs text-slate-400">
            <span className="font-medium text-slate-300">Instructions:</span>
            <span className="ml-2">Click empty space to create new zones</span>
            <span className="ml-4">•</span>
            <span className="ml-2">
              Click zone center to drag and move entire zone
            </span>
            <span className="ml-4">•</span>
            <span className="ml-2">
              Click zone edges to resize top/bottom boundaries
            </span>
            <span className="ml-4">•</span>
            <span className="ml-2">
              Use zone panel below for precise numerical editing
            </span>
          </div>
        </div>

        {/* Chart Container */}
        <div className="flex-1 p-4">
          {error && (
            <div className="mb-4 rounded-lg border border-red-700 bg-red-900/50 p-3 text-sm text-red-200">
              Error: {error}
            </div>
          )}

          {isLoading ? (
            <div className="flex h-full items-center justify-center">
              <div className="h-8 w-8 animate-spin rounded-full border-b-2 border-blue-500"></div>
              <span className="ml-2 text-slate-300">Loading chart data...</span>
            </div>
          ) : (
            <div
              ref={chartContainerRef}
              className={`h-full w-full rounded-lg bg-slate-800 transition-all ${currentCursorStyle} ${
                isDragging ? "ring-2 ring-blue-500/50" : ""
              }`}
            />
          )}
        </div>

        {/* Selected Zone Info Panel */}
        {selectedZone && (
          <div className="border-t border-slate-700 bg-slate-800 p-4">
            <div className="mb-3 flex items-center justify-between">
              <h3 className="text-sm font-medium text-slate-300">
                Selected Zone
              </h3>
              <button
                onClick={() => setSelectedZone(null)}
                className="cursor-pointer rounded p-1 transition-colors hover:bg-slate-700"
              >
                <X className="h-4 w-4 text-slate-400" />
              </button>
            </div>

            <div className="grid grid-cols-2 gap-4 md:grid-cols-4">
              {/* Zone Type */}
              <div>
                <label className="mb-1 block text-xs text-slate-400">
                  Type
                </label>
                <select
                  value={selectedZone.type}
                  onChange={e =>
                    updateZone(selectedZone.id, {
                      type: e.target.value as "support" | "resistance",
                    })
                  }
                  className="w-full rounded border border-slate-600 bg-slate-700 px-2 py-1 text-sm text-white"
                >
                  <option value="support">Support</option>
                  <option value="resistance">Resistance</option>
                </select>
              </div>

              {/* High Price */}
              <div>
                <label className="mb-1 block text-xs text-slate-400">
                  High Price
                </label>
                <input
                  type="text"
                  value={
                    isEditingHigh ? editingHigh : selectedZone.high.toString()
                  }
                  onFocus={() => {
                    setIsEditingHigh(true);
                    setEditingHigh(selectedZone.high.toString());
                  }}
                  onChange={e => {
                    setEditingHigh(e.target.value);
                  }}
                  onBlur={() => {
                    setIsEditingHigh(false);
                    const numValue = parseFloat(editingHigh);
                    if (!isNaN(numValue) && numValue > 0) {
                      updateZone(selectedZone.id, { high: numValue });
                    }
                  }}
                  onKeyDown={e => {
                    if (e.key === "Enter") {
                      e.currentTarget.blur(); // This will trigger onBlur
                    }
                    if (e.key === "Escape") {
                      setIsEditingHigh(false);
                      setEditingHigh(selectedZone.high.toString());
                    }
                  }}
                  className="w-full rounded border border-slate-600 bg-slate-700 px-3 py-2 font-mono text-sm text-white focus:border-blue-500 focus:outline-none"
                  placeholder="Enter price..."
                />
              </div>

              {/* Low Price */}
              <div>
                <label className="mb-1 block text-xs text-slate-400">
                  Low Price
                </label>
                <input
                  type="text"
                  value={
                    isEditingLow ? editingLow : selectedZone.low.toString()
                  }
                  onFocus={() => {
                    setIsEditingLow(true);
                    setEditingLow(selectedZone.low.toString());
                  }}
                  onChange={e => {
                    setEditingLow(e.target.value);
                  }}
                  onBlur={() => {
                    setIsEditingLow(false);
                    const numValue = parseFloat(editingLow);
                    if (!isNaN(numValue) && numValue > 0) {
                      updateZone(selectedZone.id, { low: numValue });
                    }
                  }}
                  onKeyDown={e => {
                    if (e.key === "Enter") {
                      e.currentTarget.blur(); // This will trigger onBlur
                    }
                    if (e.key === "Escape") {
                      setIsEditingLow(false);
                      setEditingLow(selectedZone.low.toString());
                    }
                  }}
                  className="w-full rounded border border-slate-600 bg-slate-700 px-3 py-2 font-mono text-sm text-white focus:border-blue-500 focus:outline-none"
                  placeholder="Enter price..."
                />
              </div>

              {/* Strength */}
              <div>
                <label className="mb-1 block text-xs text-slate-400">
                  Strength
                </label>
                <input
                  type="number"
                  min="1"
                  max="5"
                  value={selectedZone.strength}
                  onChange={e =>
                    updateZone(selectedZone.id, {
                      strength:
                        parseInt(e.target.value) || selectedZone.strength,
                    })
                  }
                  className="w-full rounded border border-slate-600 bg-slate-700 px-2 py-1 text-sm text-white"
                />
              </div>
            </div>

            {/* Quick Actions */}
            <div className="mt-4 rounded-lg border border-slate-600 bg-slate-900 p-3">
              <div className="mb-2 text-xs text-slate-400">Quick Actions</div>
              <div className="flex flex-wrap gap-2">
                <button
                  onClick={() => {
                    const currentPrice =
                      candles[candles.length - 1]?.close || selectedZone.high;
                    updateZone(selectedZone.id, {
                      high: currentPrice * 1.01,
                      low: currentPrice * 0.99,
                    });
                  }}
                  className="cursor-pointer rounded bg-blue-600 px-2 py-1 text-xs text-white transition-colors hover:bg-blue-700"
                >
                  Set Around Current Price
                </button>
                <button
                  onClick={() => {
                    const range = selectedZone.high - selectedZone.low;
                    const center = (selectedZone.high + selectedZone.low) / 2;
                    updateZone(selectedZone.id, {
                      high: center + range * 0.75,
                      low: center - range * 0.75,
                    });
                  }}
                  className="cursor-pointer rounded bg-green-600 px-2 py-1 text-xs text-white transition-colors hover:bg-green-700"
                >
                  Shrink Zone (50%)
                </button>
                <button
                  onClick={() => {
                    const range = selectedZone.high - selectedZone.low;
                    const center = (selectedZone.high + selectedZone.low) / 2;
                    updateZone(selectedZone.id, {
                      high: center + range * 0.67,
                      low: center - range * 0.67,
                    });
                  }}
                  className="cursor-pointer rounded bg-purple-600 px-2 py-1 text-xs text-white transition-colors hover:bg-purple-700"
                >
                  Expand Zone (33%)
                </button>
                <button
                  onClick={() => {
                    if (selectedZone.high < selectedZone.low) {
                      updateZone(selectedZone.id, {
                        high: selectedZone.low,
                        low: selectedZone.high,
                      });
                    }
                  }}
                  className="cursor-pointer rounded bg-yellow-600 px-2 py-1 text-xs text-white transition-colors hover:bg-yellow-700"
                >
                  Fix High/Low Order
                </button>
              </div>
            </div>

            <div className="mt-3 flex items-center gap-2">
              <button
                onClick={() => deleteZone(selectedZone.id)}
                className="flex cursor-pointer items-center gap-2 rounded bg-red-600 px-3 py-1 text-sm text-white transition-colors hover:bg-red-700"
              >
                <Trash2 className="h-4 w-4" />
                Delete Zone
              </button>

              <div className="text-xs text-slate-400">
                Range:{" "}
                {formatPriceWithPrecision(
                  selectedZone.high - selectedZone.low,
                  symbol
                )}{" "}
                • Size:{" "}
                {(
                  ((selectedZone.high - selectedZone.low) /
                    ((selectedZone.high + selectedZone.low) / 2)) *
                  100
                ).toFixed(2)}
                %
              </div>
            </div>
          </div>
        )}

        {/* Zone List */}
        {zones.length > 0 && (
          <div className="border-t border-slate-700 p-4">
            <h3 className="mb-2 text-sm font-medium text-slate-300">
              Liquidation Zones
            </h3>
            <div className="grid max-h-32 grid-cols-1 gap-2 overflow-y-auto md:grid-cols-2 lg:grid-cols-3">
              {zones.map(zone => (
                <div
                  key={zone.id}
                  className={`cursor-pointer rounded border p-2 transition-colors ${
                    selectedZone?.id === zone.id
                      ? "border-blue-500 bg-blue-900/20"
                      : "border-slate-600 bg-slate-700 hover:bg-slate-600"
                  }`}
                  onClick={() => setSelectedZone(zone)}
                >
                  <div className="flex items-center justify-between">
                    <div>
                      <span
                        className={`text-xs font-medium ${
                          zone.type === "support"
                            ? "text-green-400"
                            : "text-red-400"
                        }`}
                      >
                        {zone.type.toUpperCase()}
                      </span>
                      <div className="text-xs text-slate-300">
                        {formatPriceWithPrecision(zone.low, symbol)} -{" "}
                        {formatPriceWithPrecision(zone.high, symbol)}
                      </div>
                    </div>
                    <button
                      onClick={e => {
                        e.stopPropagation();
                        deleteZone(zone.id);
                      }}
                      className="cursor-pointer rounded p-1 transition-colors hover:bg-red-600"
                    >
                      <Trash2 className="h-3 w-3 text-red-400" />
                    </button>
                  </div>
                </div>
              ))}
            </div>
          </div>
        )}
      </div>
    </div>
  );
};

export default ChartModalLiquidation;
