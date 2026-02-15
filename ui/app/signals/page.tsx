"use client";

import React, { useState, useEffect } from "react";
import { ToastContainer, useToast } from "../components/Toast";
import { formatPriceWithPrecision } from "../utils/precision";
import { getSignals, deleteSignal as apiDeleteSignal } from "../lib/api";

interface Signal {
  id: string;
  symbol: string;
  direction: string;
  pattern: string;
  entry_price: number;
  stop_loss: number;
  take_profit: number;
  zone_type: string;
  zone_low: number;
  zone_high: number;
  // SMC Structure Details (Order Block/FVG range used for entry calculation)
  structure_high?: number;
  structure_low?: number;
  structure_range?: number;
  market_structure: string;
  order_status: string;
  order_error?: string;
  order_id?: string;
  timestamp: string;
  created_at: string;

  // CHOCH Swing Point Information
  choch_swing_point?: {
    swing_price: number;
    swing_index: number;
    swing_type: "higher_low" | "lower_high";
    swing_timestamp: string;
    break_index: number;
    break_price: number;
    break_timestamp: string;
  };
}

export default function SignalsPage() {
  const [signals, setSignals] = useState<Signal[]>([]);
  const [loading, setLoading] = useState(true);
  const [total, setTotal] = useState(0);
  const [currentPage, setCurrentPage] = useState(1);
  const [filters, setFilters] = useState({
    symbol: "",
    direction: "",
    pattern: "",
    status: "",
  });
  const [showDeleteModal, setShowDeleteModal] = useState(false);
  const [deleteTarget, setDeleteTarget] = useState<{
    id: string;
    symbol: string;
  } | null>(null);
  const [expandedSignals, setExpandedSignals] = useState<Set<string>>(
    new Set()
  );

  const {
    toasts,
    showSuccess,
    showError,
    showInfo: _showInfo,
    hideToast,
  } = useToast();

  const pageSize = 50;

  const fetchSignals = async () => {
    setLoading(true);
    try {
      const result = await getSignals({
        limit: pageSize,
        offset: (currentPage - 1) * pageSize,
        symbol: filters.symbol || undefined,
        direction: filters.direction || undefined,
        pattern: filters.pattern || undefined,
        status: filters.status || undefined,
      });

      if (result.success) {
        setSignals(result.signals || []);
        setTotal(result.total || 0);
      } else {
        showError("Failed to fetch signals");
      }
    } catch (error) {
      console.error("Failed to fetch signals:", error);
      showError("Failed to fetch signals");
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    fetchSignals();
  }, [currentPage]);

  const handleFilterChange = (field: string, value: string) => {
    setFilters(prev => ({ ...prev, [field]: value }));
  };

  const applyFilters = () => {
    setCurrentPage(1);
    fetchSignals();
  };

  const resetFilters = () => {
    setFilters({ symbol: "", direction: "", pattern: "", status: "" });
    setCurrentPage(1);
    fetchSignals();
  };

  const getStatusBadge = (status: string) => {
    const baseClasses = "px-2 py-1 rounded text-xs font-medium";
    switch (status) {
      case "placed":
        return `${baseClasses} bg-green-900 text-green-200`;
      case "failed":
        return `${baseClasses} bg-red-900 text-red-200`;
      default:
        return `${baseClasses} bg-gray-700 text-gray-300`;
    }
  };

  const getDirectionBadge = (direction: string) => {
    const baseClasses = "px-2 py-1 rounded text-xs font-medium";
    switch (direction) {
      case "long":
        return `${baseClasses} bg-green-900 text-green-200`;
      case "short":
        return `${baseClasses} bg-red-900 text-red-200`;
      default:
        return `${baseClasses} bg-gray-700 text-gray-300`;
    }
  };

  const formatPrice = (price: number, symbol?: string) => {
    if (symbol) {
      return formatPriceWithPrecision(price, symbol);
    }
    return price.toFixed(6);
  };

  const formatDateTime = (dateStr: string) => {
    return new Date(dateStr).toLocaleString();
  };

  const toggleExpanded = (signalId: string) => {
    setExpandedSignals(prev => {
      const newSet = new Set(prev);
      if (newSet.has(signalId)) {
        newSet.delete(signalId);
      } else {
        newSet.add(signalId);
      }
      return newSet;
    });
  };

  const formatCHOCHDetails = (swingPoint: any) => {
    if (!swingPoint) return null;

    const swingTime = new Date(swingPoint.swing_timestamp).toLocaleString();
    const breakTime = new Date(swingPoint.break_timestamp).toLocaleString();
    const candleDistance = swingPoint.break_index - swingPoint.swing_index;
    const priceDistance = Math.abs(
      swingPoint.break_price - swingPoint.swing_price
    );
    const priceDistancePct = (
      (priceDistance / swingPoint.swing_price) *
      100
    ).toFixed(3);

    return {
      swingType:
        swingPoint.swing_type === "higher_low" ? "Higher Low" : "Lower High",
      swingPrice: swingPoint.swing_price,
      breakPrice: swingPoint.break_price,
      swingTime,
      breakTime,
      candleDistance,
      priceDistancePct,
    };
  };

  const deleteSignal = async (signalId: string, symbol: string) => {
    try {
      const result = await apiDeleteSignal(signalId);

      if (result.success) {
        showSuccess(`Signal for ${symbol} deleted successfully`);
        // Refresh the signals list
        fetchSignals();
        setShowDeleteModal(false);
        setDeleteTarget(null);
      } else {
        showError(result.message || "Failed to delete signal");
      }
    } catch (error) {
      console.error("Failed to delete signal:", error);
      showError("Failed to delete signal");
    }
  };

  const handleDelete = (signalId: string, symbol: string) => {
    setDeleteTarget({ id: signalId, symbol });
    setShowDeleteModal(true);
  };

  const confirmDelete = () => {
    if (deleteTarget) {
      deleteSignal(deleteTarget.id, deleteTarget.symbol);
    }
  };

  const cancelDelete = () => {
    setShowDeleteModal(false);
    setDeleteTarget(null);
  };

  const totalPages = Math.ceil(total / pageSize);

  return (
    <div className="min-h-screen bg-gray-900 p-6 text-white">
      <ToastContainer toasts={toasts} onClose={hideToast} />

      <div className="mx-auto max-w-7xl">
        <div className="mb-6">
          <h1 className="mb-4 text-3xl font-bold">📊 Trading Signals</h1>

          {/* Filters */}
          <div className="mb-6 rounded-lg bg-gray-800 p-4">
            <h2 className="mb-3 text-lg font-semibold">Filters</h2>
            <div className="grid grid-cols-1 gap-4 md:grid-cols-4">
              <div>
                <label className="mb-1 block text-sm font-medium">Symbol</label>
                <input
                  type="text"
                  value={filters.symbol}
                  onChange={e => handleFilterChange("symbol", e.target.value)}
                  placeholder="e.g., BTCUSDT"
                  className="w-full rounded bg-gray-700 px-3 py-2 text-white placeholder-gray-400"
                />
              </div>
              <div>
                <label className="mb-1 block text-sm font-medium">
                  Direction
                </label>
                <select
                  value={filters.direction}
                  onChange={e =>
                    handleFilterChange("direction", e.target.value)
                  }
                  className="w-full rounded bg-gray-700 px-3 py-2 text-white"
                >
                  <option value="">All</option>
                  <option value="long">Long</option>
                  <option value="short">Short</option>
                </select>
              </div>
              <div>
                <label className="mb-1 block text-sm font-medium">
                  Pattern
                </label>
                <select
                  value={filters.pattern}
                  onChange={e => handleFilterChange("pattern", e.target.value)}
                  className="w-full rounded bg-gray-700 px-3 py-2 text-white"
                >
                  <option value="">All</option>
                  <option value="choch">CHOCH</option>
                  <option value="order_block">Order Block</option>
                  <option value="fvg">Fair Value Gap</option>
                  <option value="swing_point">Swing Point (Legacy)</option>
                  <option value="touch_and_go">Touch & Go (Legacy)</option>
                  <option value="breakout">Breakout (Legacy)</option>
                </select>
              </div>
              <div>
                <label className="mb-1 block text-sm font-medium">Status</label>
                <select
                  value={filters.status}
                  onChange={e => handleFilterChange("status", e.target.value)}
                  className="w-full rounded bg-gray-700 px-3 py-2 text-white"
                >
                  <option value="">All</option>
                  <option value="placed">Placed</option>
                  <option value="failed">Failed</option>
                </select>
              </div>
            </div>
            <div className="mt-4 flex gap-2">
              <button
                onClick={applyFilters}
                className="cursor-pointer rounded bg-blue-600 px-4 py-2 font-medium text-white transition-colors hover:bg-blue-700"
              >
                Apply Filters
              </button>
              <button
                onClick={resetFilters}
                className="cursor-pointer rounded bg-gray-600 px-4 py-2 font-medium text-white transition-colors hover:bg-gray-700"
              >
                Reset
              </button>
            </div>
          </div>

          {/* Stats */}
          <div className="mb-6 grid grid-cols-1 gap-4 md:grid-cols-3">
            <div className="rounded-lg bg-gray-800 p-4">
              <div className="text-2xl font-bold text-blue-400">{total}</div>
              <div className="text-sm text-gray-400">Total Signals</div>
            </div>
            <div className="rounded-lg bg-gray-800 p-4">
              <div className="text-2xl font-bold text-green-400">
                {signals.filter(s => s.order_status === "placed").length}
              </div>
              <div className="text-sm text-gray-400">Orders Placed</div>
            </div>
            <div className="rounded-lg bg-gray-800 p-4">
              <div className="text-2xl font-bold text-red-400">
                {signals.filter(s => s.order_status === "failed").length}
              </div>
              <div className="text-sm text-gray-400">Orders Failed</div>
            </div>
          </div>
        </div>

        {/* Signals Table */}
        <div className="overflow-hidden rounded-lg bg-gray-800">
          {loading ? (
            <div className="p-8 text-center">
              <div className="mx-auto mb-4 h-8 w-8 animate-spin rounded-full border-2 border-blue-500 border-t-transparent"></div>
              <p>Loading signals...</p>
            </div>
          ) : signals.length === 0 ? (
            <div className="p-8 text-center text-gray-400">
              No signals found
            </div>
          ) : (
            <>
              <div className="overflow-x-auto">
                <table className="w-full">
                  <thead className="bg-gray-700">
                    <tr>
                      <th className="px-4 py-3 text-left text-xs font-medium uppercase text-gray-300">
                        Symbol
                      </th>
                      <th className="px-4 py-3 text-left text-xs font-medium uppercase text-gray-300">
                        Direction
                      </th>
                      <th className="px-4 py-3 text-left text-xs font-medium uppercase text-gray-300">
                        Pattern
                      </th>
                      <th className="px-4 py-3 text-left text-xs font-medium uppercase text-gray-300">
                        Entry
                      </th>
                      <th className="px-4 py-3 text-left text-xs font-medium uppercase text-gray-300">
                        Structure
                      </th>
                      <th className="px-4 py-3 text-left text-xs font-medium uppercase text-gray-300">
                        SL
                      </th>
                      <th className="px-4 py-3 text-left text-xs font-medium uppercase text-gray-300">
                        TP
                      </th>
                      <th className="px-4 py-3 text-left text-xs font-medium uppercase text-gray-300">
                        Zone
                      </th>
                      <th className="px-4 py-3 text-left text-xs font-medium uppercase text-gray-300">
                        Status
                      </th>
                      <th className="px-4 py-3 text-left text-xs font-medium uppercase text-gray-300">
                        Time
                      </th>
                      <th className="px-4 py-3 text-left text-xs font-medium uppercase text-gray-300">
                        Actions
                      </th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-gray-700">
                    {signals.map((signal, index) => (
                      <React.Fragment key={signal.id || index}>
                        <tr className="hover:bg-gray-750">
                          <td className="px-4 py-3 font-medium text-white">
                            {signal.symbol}
                          </td>
                          <td className="px-4 py-3">
                            <span
                              className={getDirectionBadge(signal.direction)}
                            >
                              {signal.direction.toUpperCase()}
                            </span>
                          </td>
                          <td className="px-4 py-3 text-sm text-gray-300">
                            {signal.pattern.replace("_", " ").toUpperCase()}
                          </td>
                          <td className="px-4 py-3 font-mono text-sm">
                            {formatPrice(signal.entry_price, signal.symbol)}
                          </td>
                          <td className="px-4 py-3 text-sm">
                            {signal.structure_high && signal.structure_low ? (
                              <div className="text-gray-300">
                                <div className="flex items-center justify-between font-medium text-blue-400">
                                  <span>
                                    {signal.pattern === "order_block"
                                      ? "📦 Order Block"
                                      : signal.pattern === "fvg"
                                        ? "🔥 FVG"
                                        : signal.pattern === "touch_and_go"
                                          ? "👆 Touch & Go"
                                          : signal.pattern === "choch"
                                            ? "🚀 CHOCH"
                                            : signal.pattern === "swing_point"
                                              ? "🎯 Swing Point"
                                              : signal.pattern ===
                                                  "displacement"
                                                ? "⚡ Displacement"
                                                : signal.pattern ===
                                                    "breakout_candle"
                                                  ? "💥 Breakout"
                                                  : `📊 ${
                                                      signal.pattern
                                                        ?.split("_")
                                                        .map(
                                                          word =>
                                                            word
                                                              .charAt(0)
                                                              .toUpperCase() +
                                                            word.slice(1)
                                                        )
                                                        .join(" ") || "Unknown"
                                                    }`}
                                  </span>
                                  {signal.pattern === "choch" &&
                                    signal.choch_swing_point && (
                                      <button
                                        onClick={() =>
                                          toggleExpanded(signal.id)
                                        }
                                        className="cursor-pointer text-xs text-blue-400 hover:text-blue-300"
                                      >
                                        {expandedSignals.has(signal.id)
                                          ? "🔽"
                                          : "▶️"}
                                      </button>
                                    )}
                                </div>
                                <div className="text-xs">
                                  {formatPrice(
                                    signal.structure_low,
                                    signal.symbol
                                  )}{" "}
                                  -{" "}
                                  {formatPrice(
                                    signal.structure_high,
                                    signal.symbol
                                  )}
                                </div>
                                <div className="text-xs text-gray-500">
                                  Range:{" "}
                                  {signal.structure_range
                                    ? formatPrice(
                                        signal.structure_range,
                                        signal.symbol
                                      )
                                    : "N/A"}
                                </div>

                                {/* CHOCH Swing Point Quick Info */}
                                {signal.pattern === "choch" &&
                                  signal.choch_swing_point && (
                                    <div className="mt-2 text-xs">
                                      <div className="font-medium text-amber-400">
                                        {
                                          formatCHOCHDetails(
                                            signal.choch_swing_point
                                          )?.swingType
                                        }{" "}
                                        @{" "}
                                        {formatPrice(
                                          signal.choch_swing_point.swing_price,
                                          signal.symbol
                                        )}
                                      </div>
                                      <div className="text-gray-500">
                                        Break:{" "}
                                        {formatPrice(
                                          signal.choch_swing_point.break_price,
                                          signal.symbol
                                        )}
                                        (
                                        {
                                          formatCHOCHDetails(
                                            signal.choch_swing_point
                                          )?.priceDistancePct
                                        }
                                        %)
                                      </div>
                                    </div>
                                  )}
                              </div>
                            ) : (
                              <div className="text-xs text-gray-500">
                                No structure data
                              </div>
                            )}
                          </td>
                          <td className="px-4 py-3 font-mono text-sm text-red-400">
                            {formatPrice(signal.stop_loss, signal.symbol)}
                          </td>
                          <td className="px-4 py-3 font-mono text-sm text-green-400">
                            {formatPrice(signal.take_profit, signal.symbol)}
                          </td>
                          <td className="px-4 py-3 text-sm">
                            <div className="text-gray-300">
                              {signal.zone_type.toUpperCase()}
                              <br />
                              <span className="text-xs text-gray-500">
                                {formatPrice(signal.zone_low, signal.symbol)} -{" "}
                                {formatPrice(signal.zone_high, signal.symbol)}
                              </span>
                            </div>
                          </td>
                          <td className="px-4 py-3">
                            <span
                              className={getStatusBadge(signal.order_status)}
                            >
                              {signal.order_status.toUpperCase()}
                            </span>
                            {signal.order_error && (
                              <div
                                className="mt-1 max-w-32 truncate text-xs text-red-400"
                                title={signal.order_error}
                              >
                                {signal.order_error}
                              </div>
                            )}
                          </td>
                          <td className="px-4 py-3 text-xs text-gray-400">
                            {formatDateTime(signal.created_at)}
                          </td>
                          <td className="px-4 py-3">
                            <button
                              onClick={() =>
                                handleDelete(signal.id, signal.symbol)
                              }
                              className="cursor-pointer rounded bg-red-600 px-3 py-1 text-xs text-white transition-colors hover:bg-red-700"
                              title="Delete Signal"
                            >
                              🗑️ Delete
                            </button>
                          </td>
                        </tr>

                        {expandedSignals.has(signal.id) &&
                          signal.pattern === "choch" &&
                          signal.choch_swing_point && (
                            <tr className="border-l-4 border-blue-500 bg-slate-800/50">
                              <td colSpan={11} className="px-4 py-4">
                                <div className="rounded-lg border border-slate-700 bg-slate-900/50 p-4">
                                  <h4 className="mb-3 flex items-center gap-2 text-lg font-semibold text-blue-400">
                                    🚀 CHOCH Swing Point Details -{" "}
                                    {signal.symbol}
                                  </h4>

                                  {(() => {
                                    const details = formatCHOCHDetails(
                                      signal.choch_swing_point
                                    );
                                    return (
                                      <div className="grid grid-cols-1 gap-4 md:grid-cols-2 lg:grid-cols-3">
                                        {/* Swing Information */}
                                        <div className="rounded-lg border border-slate-600 bg-slate-800/50 p-3">
                                          <h5 className="mb-2 text-sm font-medium text-amber-400">
                                            📍 Protected Swing
                                          </h5>
                                          <div className="space-y-1 text-sm">
                                            <div className="flex justify-between">
                                              <span className="text-gray-400">
                                                Type:
                                              </span>
                                              <span className="font-medium text-white">
                                                {details?.swingType}
                                              </span>
                                            </div>
                                            <div className="flex justify-between">
                                              <span className="text-gray-400">
                                                Price:
                                              </span>
                                              <span className="font-mono text-white">
                                                {formatPrice(
                                                  signal.choch_swing_point
                                                    .swing_price,
                                                  signal.symbol
                                                )}
                                              </span>
                                            </div>
                                            <div className="flex justify-between">
                                              <span className="text-gray-400">
                                                Candle #:
                                              </span>
                                              <span className="text-white">
                                                {
                                                  signal.choch_swing_point
                                                    .swing_index
                                                }
                                              </span>
                                            </div>
                                            <div className="flex justify-between">
                                              <span className="text-gray-400">
                                                Formed:
                                              </span>
                                              <span className="text-xs text-white">
                                                {details?.swingTime}
                                              </span>
                                            </div>
                                          </div>
                                        </div>

                                        {/* Break Information */}
                                        <div className="rounded-lg border border-slate-600 bg-slate-800/50 p-3">
                                          <h5 className="mb-2 text-sm font-medium text-red-400">
                                            💥 Structure Break
                                          </h5>
                                          <div className="space-y-1 text-sm">
                                            <div className="flex justify-between">
                                              <span className="text-gray-400">
                                                Break Price:
                                              </span>
                                              <span className="font-mono text-white">
                                                {formatPrice(
                                                  signal.choch_swing_point
                                                    .break_price,
                                                  signal.symbol
                                                )}
                                              </span>
                                            </div>
                                            <div className="flex justify-between">
                                              <span className="text-gray-400">
                                                Candle #:
                                              </span>
                                              <span className="text-white">
                                                {
                                                  signal.choch_swing_point
                                                    .break_index
                                                }
                                              </span>
                                            </div>
                                            <div className="flex justify-between">
                                              <span className="text-gray-400">
                                                Distance:
                                              </span>
                                              <span className="text-white">
                                                {details?.priceDistancePct}%
                                              </span>
                                            </div>
                                            <div className="flex justify-between">
                                              <span className="text-gray-400">
                                                Occurred:
                                              </span>
                                              <span className="text-xs text-white">
                                                {details?.breakTime}
                                              </span>
                                            </div>
                                          </div>
                                        </div>

                                        {/* Timing Analysis */}
                                        <div className="rounded-lg border border-slate-600 bg-slate-800/50 p-3">
                                          <h5 className="mb-2 text-sm font-medium text-emerald-400">
                                            ⏱️ Timing Analysis
                                          </h5>
                                          <div className="space-y-1 text-sm">
                                            <div className="flex justify-between">
                                              <span className="text-gray-400">
                                                Candles to Break:
                                              </span>
                                              <span className="text-white">
                                                {details?.candleDistance}
                                              </span>
                                            </div>
                                            <div className="flex justify-between">
                                              <span className="text-gray-400">
                                                Freshness:
                                              </span>
                                              <span
                                                className={`font-medium ${(details?.candleDistance || 0) <= 5 ? "text-emerald-400" : "text-amber-400"}`}
                                              >
                                                {(details?.candleDistance ||
                                                  0) <= 5
                                                  ? "Fresh ✅"
                                                  : "Aged ⚠️"}
                                              </span>
                                            </div>
                                            <div className="flex justify-between">
                                              <span className="text-gray-400">
                                                Market Structure:
                                              </span>
                                              <span className="capitalize text-white">
                                                {signal.market_structure}
                                              </span>
                                            </div>
                                          </div>
                                        </div>
                                      </div>
                                    );
                                  })()}

                                  {/* SMC Validation Summary */}
                                  <div className="mt-4 rounded-lg border-l-4 border-blue-500 bg-slate-800/30 p-3">
                                    <div className="flex items-center gap-2 text-sm">
                                      <span className="font-medium text-blue-400">
                                        ✅ SMC Validation:
                                      </span>
                                      <span className="text-emerald-400">
                                        First CHOCH Break Only
                                      </span>
                                      <span className="text-gray-400">•</span>
                                      <span className="text-emerald-400">
                                        Fresh Setup (≤5 candles)
                                      </span>
                                      <span className="text-gray-400">•</span>
                                      <span className="text-emerald-400">
                                        Authentic Structure Analysis
                                      </span>
                                    </div>
                                  </div>
                                </div>
                              </td>
                            </tr>
                          )}
                      </React.Fragment>
                    ))}
                  </tbody>
                </table>
              </div>

              {/* Pagination */}
              <div className="flex items-center justify-between border-t border-gray-600 bg-gray-700 px-4 py-3">
                <div className="text-sm text-gray-300">
                  Showing {(currentPage - 1) * pageSize + 1} to{" "}
                  {Math.min(currentPage * pageSize, total)} of {total} signals
                </div>
                <div className="flex items-center gap-2">
                  <button
                    onClick={() => setCurrentPage(Math.max(1, currentPage - 1))}
                    disabled={currentPage === 1}
                    className="cursor-pointer rounded bg-gray-600 px-3 py-1 text-sm transition-colors hover:bg-gray-500 disabled:cursor-not-allowed disabled:opacity-50"
                  >
                    Previous
                  </button>
                  <span className="px-3 py-1 text-sm">
                    Page {currentPage} of {totalPages}
                  </span>
                  <button
                    onClick={() =>
                      setCurrentPage(Math.min(totalPages, currentPage + 1))
                    }
                    disabled={currentPage === totalPages}
                    className="cursor-pointer rounded bg-gray-600 px-3 py-1 text-sm transition-colors hover:bg-gray-500 disabled:cursor-not-allowed disabled:opacity-50"
                  >
                    Next
                  </button>
                </div>
              </div>
            </>
          )}
        </div>
      </div>

      {/* Custom Delete Confirmation Modal */}
      {showDeleteModal && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black bg-opacity-50">
          <div className="mx-4 w-full max-w-md rounded-lg border border-gray-700 bg-gray-800 p-6">
            <div className="mb-4 flex items-center">
              <div className="mr-3 flex h-10 w-10 items-center justify-center rounded-full bg-red-600">
                <span className="text-lg text-white">⚠️</span>
              </div>
              <h3 className="text-lg font-semibold text-white">
                Confirm Delete
              </h3>
            </div>

            <p className="mb-6 text-gray-300">
              Are you sure you want to delete the signal for{" "}
              <span className="font-semibold text-white">
                {deleteTarget?.symbol}
              </span>
              ?
              <br />
              <span className="text-sm text-gray-400">
                This action cannot be undone.
              </span>
            </p>

            <div className="flex justify-end space-x-3">
              <button
                onClick={cancelDelete}
                className="cursor-pointer rounded bg-gray-600 px-4 py-2 text-white transition-colors hover:bg-gray-700"
              >
                Cancel
              </button>
              <button
                onClick={confirmDelete}
                className="cursor-pointer rounded bg-red-600 px-4 py-2 text-white transition-colors hover:bg-red-700"
              >
                Delete Signal
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
