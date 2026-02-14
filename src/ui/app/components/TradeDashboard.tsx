"use client";

import { useState, useEffect, useMemo } from "react";
import { TradeRecord as APITradeRecord, getTradesData } from "../lib/api";

interface TradeRecord extends APITradeRecord {
  sl_price?: number; // MongoDB field name for backward compatibility
  tp_price?: number; // MongoDB field name for backward compatibility
  trend_direction?: string; // For backward compatibility
  order_id?: string;
  pattern_sl_price?: number;
  poi_zone?: {
    low: number;
    high: number;
    type: string;
    confidence: number;
    size_percent?: number;
  };
  tp_distance?: number;
  sl_distance?: number;
  tp_multiplier_used?: number;
  tp_multiplier_source?: string;
  ideal_risk_reward_ratio?: number;
}

interface PaginationInfo {
  currentPage: number;
  totalPages: number;
  totalCount: number;
  limit: number;
  hasNextPage: boolean;
  hasPrevPage: boolean;
  nextPage: number | null;
  prevPage: number | null;
}

export default function TradeDashboard() {
  // ⚡ PERFORMANCE OPTIMIZED: Now uses efficient backend API with server-side filtering/pagination
  // Instead of fetching 200+ trades and processing client-side, we use MongoDB aggregation
  const [allTrades, setAllTrades] = useState<TradeRecord[]>([]);
  const [pagination, setPagination] = useState<PaginationInfo | null>(null);
  const [loading, setLoading] = useState(false);

  const [deleteModal, setDeleteModal] = useState<{
    isOpen: boolean;
    tradeId: string | null;
    symbol: string;
  }>({
    isOpen: false,
    tradeId: null,
    symbol: "",
  });
  const [deleting, setDeleting] = useState(false);

  const [toast, setToast] = useState<{
    show: boolean;
    message: string;
    type: "success" | "error";
  }>({
    show: false,
    message: "",
    type: "success",
  });

  const [filters, setFilters] = useState({
    symbol: "",
    direction: "",
    status: "",
    marketStructure: "",
    orderId: "",
    positionStatus: "",
    patternType: "",
    comment: "",
  });

  const [currentPage, setCurrentPage] = useState(1);
  const [limit] = useState(10);

  const showToast = (message: string, type: "success" | "error") => {
    setToast({ show: true, message, type });
    setTimeout(
      () => setToast({ show: false, message: "", type: "success" }),
      3000
    );
  };

  // Fetch trades using optimized backend API
  const fetchTrades = async (page: number = currentPage) => {
    setLoading(true);

    try {
      const response = await getTradesData({
        limit,
        offset: (page - 1) * limit,
        symbol: filters.symbol || undefined,
        direction: filters.direction || undefined,
        pattern_type: filters.patternType || undefined,
        position_status: filters.positionStatus || undefined,
      });

      // Ensure response.trades is always an array
      const tradesArray = Array.isArray(response.trades) ? response.trades : [];
      setAllTrades(tradesArray);

      // Calculate pagination based on backend response
      const totalPages = Math.ceil(response.total / limit);
      setPagination({
        currentPage: page,
        totalPages,
        totalCount: response.total,
        limit,
        hasNextPage: page < totalPages,
        hasPrevPage: page > 1,
        nextPage: page < totalPages ? page + 1 : null,
        prevPage: page > 1 ? page - 1 : null,
      });
    } catch (err) {
      console.error("Failed to fetch trades:", err);
      // Reset to empty arrays on error to prevent null reference errors
      setAllTrades([]);
    } finally {
      setLoading(false);
    }
  };

  // Use server-side pagination info
  const paginatedTrades = useMemo(() => allTrades, [allTrades]);

  // Server-side pagination info from API response
  const clientPagination = useMemo((): PaginationInfo => {
    if (pagination) {
      return pagination;
    }
    return {
      currentPage: 1,
      totalPages: 1,
      totalCount: allTrades?.length || 0,
      limit,
      hasNextPage: false,
      hasPrevPage: false,
      nextPage: null,
      prevPage: null,
    };
  }, [pagination, allTrades?.length, limit]);

  useEffect(() => {
    fetchTrades(1); // Load trades with server-side filtering
  }, [filters]); // Refetch when filters change

  useEffect(() => {
    if (currentPage > 1) {
      // Avoid double fetch on initial load
      fetchTrades(currentPage);
    }
  }, [currentPage]);

  const handleFilterChange = (key: string, value: string) => {
    setFilters(prev => ({ ...prev, [key]: value }));
    setCurrentPage(1); // Reset to first page when filters change
  };

  const updateTradeStatus = async (tradeId: string, status: string) => {
    try {
      const response = await fetch(`/api/trades/${tradeId}/status`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ status }),
      });

      if (!response.ok) {
        throw new Error("Failed to update trade status");
      }

      // Update both allTrades (for filtering) and any existing trades array
      setAllTrades(prevTrades =>
        prevTrades.map(trade =>
          trade._id === tradeId ? { ...trade, position_status: status } : trade
        )
      );
    } catch (err) {
      console.error("Error updating trade status:", err);
    }
  };

  const updateTradeComment = async (tradeId: string, comment: string) => {
    try {
      const response = await fetch(`/api/trades/${tradeId}/comment`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ comment }),
      });

      if (!response.ok) {
        throw new Error("Failed to update trade comment");
      }

      // Update allTrades array
      setAllTrades(prevTrades =>
        prevTrades.map(trade =>
          trade._id === tradeId ? { ...trade, comment } : trade
        )
      );
    } catch (err) {
      console.error("Error updating trade comment:", err);
    }
  };

  const updateIdealRR = async (
    tradeId: string,
    idealRR: number | undefined
  ) => {
    try {
      // Update allTrades array immediately for responsive UI
      setAllTrades(prevTrades =>
        prevTrades.map(trade =>
          trade._id === tradeId
            ? { ...trade, ideal_risk_reward_ratio: idealRR }
            : trade
        )
      );

      const response = await fetch(`/api/trades/${tradeId}/ideal-rr`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ ideal_risk_reward_ratio: idealRR }),
      });

      if (!response.ok) {
        throw new Error("Failed to update ideal R:R");
      }
    } catch (err) {
      console.error("Error updating ideal R:R:", err);
    }
  };

  const openDeleteModal = (tradeId: string, symbol: string) => {
    setDeleteModal({ isOpen: true, tradeId, symbol });
  };

  const closeDeleteModal = () => {
    setDeleteModal({ isOpen: false, tradeId: null, symbol: "" });
  };

  const confirmDelete = async () => {
    if (!deleteModal.tradeId) return;

    setDeleting(true);
    try {
      const response = await fetch(`/api/trades/${deleteModal.tradeId}`, {
        method: "DELETE",
      });

      if (!response.ok) {
        throw new Error("Failed to delete trade");
      }

      setAllTrades(prevTrades =>
        prevTrades.filter(trade => trade._id !== deleteModal.tradeId)
      );

      showToast(`Trade ${deleteModal.symbol} deleted successfully`, "success");
      closeDeleteModal();
    } catch (err) {
      console.error("Error deleting trade:", err);
      showToast("Failed to delete trade. Please try again.", "error");
    } finally {
      setDeleting(false);
    }
  };

  const handlePageChange = (page: number) => {
    setCurrentPage(page);
  };

  const formatCurrency = (value: number) => {
    return new Intl.NumberFormat("en-US", {
      style: "currency",
      currency: "USD",
      minimumFractionDigits: 2,
      maximumFractionDigits: 6,
    }).format(value);
  };

  const formatDate = (timestamp: string) => {
    try {
      const date = new Date(timestamp);
      return date.toLocaleString("en-IN", {
        timeZone: "Asia/Kolkata",
        day: "numeric",
        month: "short",
        year: "numeric",
        hour: "numeric",
        minute: "2-digit",
        second: "2-digit",
        hour12: true,
      });
    } catch {
      return timestamp;
    }
  };

  const getDirectionColor = (direction: string) => {
    switch (direction.toLowerCase()) {
      case "long":
        return "bg-emerald-500/20 text-emerald-400 border border-emerald-500/30";
      case "short":
        return "bg-red-500/20 text-red-400 border border-red-500/30";
      default:
        return "bg-slate-700/50 text-slate-400 border border-slate-600/30";
    }
  };

  return (
    <div className="relative">
      {/* Toast Notification */}
      {toast.show && (
        <div
          className={`fixed right-6 top-20 z-50 flex items-center gap-3 rounded-xl px-5 py-4 shadow-2xl backdrop-blur-xl transition-all duration-300 ${
            toast.type === "success"
              ? "border border-emerald-500/30 bg-emerald-500/20 text-emerald-400"
              : "border border-red-500/30 bg-red-500/20 text-red-400"
          }`}
        >
          {toast.type === "success" ? (
            <svg
              className="h-5 w-5"
              fill="none"
              stroke="currentColor"
              viewBox="0 0 24 24"
            >
              <path
                strokeLinecap="round"
                strokeLinejoin="round"
                strokeWidth={2}
                d="M5 13l4 4L19 7"
              />
            </svg>
          ) : (
            <svg
              className="h-5 w-5"
              fill="none"
              stroke="currentColor"
              viewBox="0 0 24 24"
            >
              <path
                strokeLinecap="round"
                strokeLinejoin="round"
                strokeWidth={2}
                d="M6 18L18 6M6 6l12 12"
              />
            </svg>
          )}
          <span className="font-medium">{toast.message}</span>
        </div>
      )}

      {/* Delete Confirmation Modal */}
      {deleteModal.isOpen && (
        <div className="fixed inset-0 z-50 flex items-center justify-center">
          <div
            className="absolute inset-0 bg-black/60 backdrop-blur-sm"
            onClick={closeDeleteModal}
          />
          <div className="relative mx-4 w-full max-w-md rounded-2xl border border-slate-700/50 bg-slate-900 p-6 shadow-2xl">
            <div className="mb-4 flex items-center gap-4">
              <div className="flex h-12 w-12 flex-shrink-0 items-center justify-center rounded-xl bg-red-500/20">
                <svg
                  className="h-6 w-6 text-red-400"
                  fill="none"
                  stroke="currentColor"
                  viewBox="0 0 24 24"
                >
                  <path
                    strokeLinecap="round"
                    strokeLinejoin="round"
                    strokeWidth={2}
                    d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16"
                  />
                </svg>
              </div>
              <div>
                <h3 className="text-lg font-semibold text-white">
                  Delete Trade
                </h3>
                <p className="text-sm text-slate-400">
                  This action cannot be undone
                </p>
              </div>
            </div>
            <p className="mb-6 text-slate-300">
              Are you sure you want to delete the trade for{" "}
              <span className="font-semibold text-white">
                {deleteModal.symbol}
              </span>
              ?
            </p>
            <div className="flex justify-end gap-3">
              <button
                onClick={closeDeleteModal}
                disabled={deleting}
                className="cursor-pointer rounded-xl bg-slate-800 px-4 py-2.5 text-sm font-medium text-slate-300 transition-colors hover:bg-slate-700 disabled:opacity-50"
              >
                Cancel
              </button>
              <button
                onClick={confirmDelete}
                disabled={deleting}
                className="flex cursor-pointer items-center gap-2 rounded-xl bg-red-600 px-4 py-2.5 text-sm font-medium text-white transition-colors hover:bg-red-500 disabled:opacity-50"
              >
                {deleting ? (
                  <>
                    <svg className="h-4 w-4 animate-spin" viewBox="0 0 24 24">
                      <circle
                        className="opacity-25"
                        cx="12"
                        cy="12"
                        r="10"
                        stroke="currentColor"
                        strokeWidth="4"
                        fill="none"
                      />
                      <path
                        className="opacity-75"
                        fill="currentColor"
                        d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"
                      />
                    </svg>
                    Deleting...
                  </>
                ) : (
                  "Delete"
                )}
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Recent Trades Section */}
      <div className="flex gap-6">
        {/* Trades Table - Left side */}
        <div className="flex-1">
          <div className="flex h-[calc(100vh-220px)] flex-col overflow-hidden rounded-2xl border border-slate-800/50 bg-slate-900/50 backdrop-blur-xl">
            <div className="flex-shrink-0 border-b border-slate-800/50 px-6 py-4">
              <h2 className="text-lg font-semibold text-white">Trades</h2>
            </div>

            {loading ? (
              <div className="flex items-center justify-center py-12">
                <div className="h-8 w-8 animate-spin rounded-full border-4 border-blue-500/30 border-t-blue-500"></div>
              </div>
            ) : paginatedTrades.length === 0 ? (
              <div className="py-12 text-center">
                <div className="text-lg text-slate-400">No trades found</div>
                <div className="mt-2 text-sm text-slate-500">
                  Try adjusting your filters
                </div>
              </div>
            ) : (
              <div className="scrollbar-thin scrollbar-thumb-slate-700 scrollbar-track-slate-900 flex-1 overflow-auto">
                <table className="min-w-full table-fixed divide-y divide-slate-800/50">
                  <thead className="sticky top-0 bg-slate-800/30">
                    <tr>
                      <th className="w-32 px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-slate-400">
                        Order ID
                      </th>
                      <th className="w-40 px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-slate-400">
                        Symbol & Time
                      </th>
                      <th className="w-20 px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-slate-400">
                        Direction
                      </th>
                      <th className="w-28 px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-slate-400">
                        Pattern
                      </th>
                      <th className="w-28 px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-slate-400">
                        Entry Price
                      </th>
                      <th className="w-28 px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-slate-400">
                        POI Zone
                      </th>
                      <th className="w-24 px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-slate-400">
                        Actual R:R
                      </th>
                      <th className="w-20 px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-slate-400">
                        Ideal R:R
                      </th>
                      <th className="w-24 px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-slate-400">
                        Market
                      </th>
                      <th className="w-20 px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-slate-400">
                        Status
                      </th>
                      <th className="min-w-[400px] px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-slate-400">
                        Comment
                      </th>
                      <th className="w-16 px-4 py-3 text-center text-xs font-medium uppercase tracking-wider text-slate-400">
                        Delete
                      </th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-800/30">
                    {paginatedTrades.map(trade => (
                      <tr
                        key={trade._id}
                        className="transition-colors duration-150 hover:bg-slate-800/30"
                      >
                        <td className="px-4 py-4">
                          <div className="flex items-center space-x-2">
                            <span
                              className="max-w-[100px] truncate font-mono text-xs text-slate-400"
                              title={trade.order_id}
                            >
                              {trade.order_id
                                ? `${trade.order_id.slice(0, 8)}...`
                                : "N/A"}
                            </span>
                            <button
                              onClick={() =>
                                navigator.clipboard.writeText(
                                  trade.order_id || ""
                                )
                              }
                              className="cursor-pointer text-slate-500 transition-colors hover:text-slate-300"
                              title="Copy Order ID"
                            >
                              <svg
                                className="h-4 w-4"
                                fill="none"
                                stroke="currentColor"
                                viewBox="0 0 24 24"
                              >
                                <path
                                  strokeLinecap="round"
                                  strokeLinejoin="round"
                                  strokeWidth={2}
                                  d="M8 16H6a2 2 0 01-2-2V6a2 2 0 012-2h8a2 2 0 012 2v2m-6 12h8a2 2 0 002-2v-8a2 2 0 00-2-2h-8a2 2 0 00-2 2v8a2 2 0 002 2z"
                                />
                              </svg>
                            </button>
                          </div>
                        </td>
                        <td className="px-4 py-4">
                          <div className="flex flex-col">
                            <div className="text-sm font-medium text-white">
                              {trade.symbol}
                            </div>
                            <div className="text-xs text-slate-500">
                              {formatDate(trade.timestamp)}
                            </div>
                          </div>
                        </td>
                        <td className="px-4 py-4">
                          <span
                            className={`inline-flex rounded-lg px-2.5 py-1 text-xs font-semibold ${getDirectionColor(trade.direction)}`}
                          >
                            {trade.direction.toUpperCase()}
                          </span>
                        </td>
                        <td className="px-4 py-4">
                          {trade.pattern_type ? (
                            <span
                              className={`inline-flex rounded-lg px-2.5 py-1 text-xs font-semibold ${
                                trade.pattern_type === "swing_point"
                                  ? "border border-purple-500/30 bg-purple-500/20 text-purple-400"
                                  : trade.pattern_type === "displacement"
                                    ? "border border-orange-500/30 bg-orange-500/20 text-orange-400"
                                    : trade.pattern_type === "breakout_candle"
                                      ? "border border-red-500/30 bg-red-500/20 text-red-400"
                                      : trade.pattern_type === "fvg"
                                        ? "border border-emerald-500/30 bg-emerald-500/20 text-emerald-400"
                                        : trade.pattern_type === "touch_and_go"
                                          ? "border border-cyan-500/30 bg-cyan-500/20 text-cyan-400"
                                          : trade.pattern_type === "order_block"
                                            ? "border border-indigo-500/30 bg-indigo-500/20 text-indigo-400"
                                            : trade.pattern_type === "choch"
                                              ? "border border-yellow-500/30 bg-yellow-500/20 text-yellow-400"
                                              : "border border-blue-500/30 bg-blue-500/20 text-blue-400"
                              }`}
                            >
                              {trade.pattern_type === "swing_point"
                                ? "Swing Point"
                                : trade.pattern_type === "displacement"
                                  ? "Displacement"
                                  : trade.pattern_type === "breakout_candle"
                                    ? "Breakout"
                                    : trade.pattern_type === "fvg"
                                      ? "FVG"
                                      : trade.pattern_type === "touch_and_go"
                                        ? "Touch & Go"
                                        : trade.pattern_type === "order_block"
                                          ? "Order Block"
                                          : trade.pattern_type === "choch"
                                            ? "CHOCH"
                                            : trade.pattern_type
                                                .split("_")
                                                .map(
                                                  word =>
                                                    word
                                                      .charAt(0)
                                                      .toUpperCase() +
                                                    word.slice(1)
                                                )
                                                .join(" ")}
                            </span>
                          ) : (
                            <span className="text-xs text-slate-500">N/A</span>
                          )}
                        </td>
                        <td className="px-4 py-4">
                          <div className="text-sm font-medium text-white">
                            {trade.entry_price
                              ? formatCurrency(trade.entry_price)
                              : "N/A"}
                          </div>
                          <div className="text-xs text-slate-500">
                            Order:{" "}
                            {trade.order_type
                              ? trade.order_type.toUpperCase()
                              : "N/A"}
                          </div>
                          <div className="text-xs text-slate-500">
                            SL:{" "}
                            {(trade.stop_loss_price ?? trade.sl_price) != null
                              ? formatCurrency(
                                  trade.stop_loss_price ?? trade.sl_price ?? 0
                                )
                              : "N/A"}
                          </div>
                          <div className="text-xs text-slate-500">
                            TP:{" "}
                            {(trade.take_profit_price ?? trade.tp_price) != null
                              ? formatCurrency(
                                  trade.take_profit_price ?? trade.tp_price ?? 0
                                )
                              : "N/A"}
                          </div>
                          {trade.pattern_sl_price != null && (
                            <div className="mt-0.5 text-xs text-slate-600">
                              Pattern SL:{" "}
                              {formatCurrency(trade.pattern_sl_price)}
                            </div>
                          )}
                        </td>
                        <td className="px-4 py-4">
                          <div className="text-xs text-slate-400">
                            {trade.poi_zone ? (
                              <div className="space-y-1">
                                <div className="font-medium capitalize text-slate-300">
                                  {trade.poi_zone.type || "Unknown"}
                                </div>
                                <div>
                                  {formatCurrency(trade.poi_zone.low)} -{" "}
                                  {formatCurrency(trade.poi_zone.high)}
                                </div>
                                <div className="text-slate-500">
                                  Conf:{" "}
                                  {(trade.poi_zone.confidence * 100).toFixed(1)}
                                  % | Size:{" "}
                                  {trade.poi_zone.size_percent?.toFixed(2)}%
                                </div>
                              </div>
                            ) : (
                              "N/A"
                            )}
                          </div>
                        </td>
                        <td className="px-4 py-4">
                          <div className="text-sm font-medium text-white">
                            {trade.risk_reward_ratio != null ? (
                              <div className="space-y-1">
                                <div>{trade.risk_reward_ratio.toFixed(2)}</div>
                                <div className="text-xs text-slate-500">
                                  TP: +{" "}
                                  {trade.tp_distance != null &&
                                  trade.entry_price
                                    ? `${((trade.tp_distance / trade.entry_price) * 100).toFixed(2)}%`
                                    : "N/A"}
                                </div>
                                <div className="text-xs text-slate-500">
                                  SL: -{" "}
                                  {trade.sl_distance != null &&
                                  trade.entry_price
                                    ? `${((trade.sl_distance / trade.entry_price) * 100).toFixed(2)}%`
                                    : "N/A"}
                                </div>
                                {(trade.tp_multiplier_used != null ||
                                  trade.tp_multiplier_source) && (
                                  <div className="text-xs text-slate-500">
                                    Mult: {trade.tp_multiplier_used ?? "—"} (
                                    {trade.tp_multiplier_source ?? "fixed"})
                                  </div>
                                )}
                              </div>
                            ) : (
                              "N/A"
                            )}
                          </div>
                        </td>
                        <td className="px-4 py-4">
                          <input
                            type="number"
                            step="0.01"
                            value={trade.ideal_risk_reward_ratio || ""}
                            onChange={e => {
                              const value = e.target.value;
                              const numValue =
                                value === "" ? undefined : parseFloat(value);
                              if (
                                numValue === undefined ||
                                (!isNaN(numValue) && numValue >= 0)
                              ) {
                                updateIdealRR(trade._id, numValue);
                              }
                            }}
                            placeholder="2.0"
                            className="w-16 rounded-lg border border-slate-700/50 bg-slate-800/50 px-2 py-1.5 text-xs text-white placeholder-slate-500 focus:border-blue-500/50 focus:outline-none focus:ring-2 focus:ring-blue-500/50"
                          />
                        </td>
                        <td className="px-4 py-4">
                          {(() => {
                            let displayText = "Unknown";
                            let isRanged = false;

                            if (
                              trade.market_structure === "futures" ||
                              trade.market_structure === "unknown"
                            ) {
                              displayText = "Unknown";
                            } else if (
                              trade.market_structure === "range" ||
                              trade.market_structure === "ranged" ||
                              trade.trend_direction === "ranged" ||
                              trade.trend_direction === "range"
                            ) {
                              displayText = "Ranged";
                              isRanged = true;
                            } else if (
                              trade.market_structure === "bullish" ||
                              trade.trend_direction === "bullish"
                            ) {
                              displayText = "Bullish";
                            } else if (
                              trade.market_structure === "bearish" ||
                              trade.trend_direction === "bearish"
                            ) {
                              displayText = "Bearish";
                            } else {
                              displayText =
                                trade.market_structure ||
                                trade.trend_direction ||
                                "Unknown";
                              isRanged =
                                displayText.toLowerCase() === "ranged" ||
                                displayText.toLowerCase() === "range";
                            }

                            let colorClass =
                              "bg-slate-700/50 text-slate-400 border border-slate-600/30";
                            if (displayText === "Bullish") {
                              colorClass =
                                "bg-emerald-500/20 text-emerald-400 border border-emerald-500/30";
                            } else if (displayText === "Bearish") {
                              colorClass =
                                "bg-red-500/20 text-red-400 border border-red-500/30";
                            } else if (displayText === "Ranged" || isRanged) {
                              colorClass =
                                "bg-blue-500/20 text-blue-400 border border-blue-500/30";
                            }

                            return (
                              <span
                                className={`inline-flex rounded-lg px-2.5 py-1 text-xs font-semibold capitalize ${colorClass}`}
                              >
                                {displayText}
                              </span>
                            );
                          })()}
                        </td>
                        <td className="px-4 py-4">
                          <select
                            value={trade.position_status || "open"}
                            onChange={e =>
                              updateTradeStatus(trade._id, e.target.value)
                            }
                            className={`cursor-pointer rounded-lg px-3 py-1.5 text-xs font-semibold transition-colors focus:outline-none focus:ring-2 focus:ring-offset-2 focus:ring-offset-slate-900 ${
                              trade.position_status === "win"
                                ? "border border-emerald-500/30 bg-emerald-500/20 text-emerald-400 focus:ring-emerald-500"
                                : trade.position_status === "loss"
                                  ? "border border-red-500/30 bg-red-500/20 text-red-400 focus:ring-red-500"
                                  : "border border-amber-500/30 bg-amber-500/20 text-amber-400 focus:ring-amber-500"
                            }`}
                          >
                            <option value="open">Open</option>
                            <option value="win">Win</option>
                            <option value="loss">Loss</option>
                          </select>
                        </td>
                        <td className="px-4 py-4">
                          <div className="group relative">
                            <textarea
                              value={trade.comment || ""}
                              onChange={e =>
                                updateTradeComment(trade._id, e.target.value)
                              }
                              placeholder="Add notes..."
                              className="min-h-[100px] w-full resize-y rounded-xl border border-slate-700/50 bg-slate-800/50 px-4 py-3 
                                text-sm leading-relaxed
                                text-slate-200 placeholder-slate-500 transition-all duration-200 hover:border-slate-600
                                hover:bg-slate-800 focus:border-blue-500/50 focus:bg-slate-800 focus:outline-none
                                focus:ring-2 focus:ring-blue-500/30"
                              rows={4}
                            />
                            <div className="absolute bottom-2 right-2 opacity-0 transition-opacity group-hover:opacity-100">
                              <span className="text-xs text-slate-500">
                                {(trade.comment || "").length > 0
                                  ? `${(trade.comment || "").length} chars`
                                  : ""}
                              </span>
                            </div>
                          </div>
                        </td>
                        <td className="px-4 py-4 text-center">
                          <button
                            onClick={() =>
                              openDeleteModal(trade._id, trade.symbol)
                            }
                            className="cursor-pointer rounded-lg p-2 text-slate-500 transition-colors hover:bg-red-500/10 hover:text-red-400"
                            title="Delete trade"
                          >
                            <svg
                              className="h-5 w-5"
                              fill="none"
                              stroke="currentColor"
                              viewBox="0 0 24 24"
                            >
                              <path
                                strokeLinecap="round"
                                strokeLinejoin="round"
                                strokeWidth={2}
                                d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16"
                              />
                            </svg>
                          </button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}

            {/* Pagination */}
            {clientPagination && clientPagination.totalPages > 1 && (
              <div className="flex-shrink-0 border-t border-slate-800/50 px-6 py-4">
                <div className="flex items-center justify-between">
                  <div className="text-sm text-slate-400">
                    Showing{" "}
                    {(clientPagination.currentPage - 1) *
                      clientPagination.limit +
                      1}{" "}
                    to{" "}
                    {Math.min(
                      clientPagination.currentPage * clientPagination.limit,
                      clientPagination.totalCount
                    )}{" "}
                    of {clientPagination.totalCount} results
                  </div>
                  <div className="flex items-center space-x-2">
                    <button
                      onClick={() =>
                        handlePageChange(clientPagination.currentPage - 1)
                      }
                      disabled={!clientPagination.hasPrevPage}
                      className="cursor-pointer rounded-lg border border-slate-700/50 bg-slate-800/50 px-3 py-2 text-sm font-medium text-slate-400 transition-colors hover:bg-slate-700/50 disabled:cursor-not-allowed disabled:opacity-50"
                    >
                      Previous
                    </button>
                    <div className="flex space-x-1">
                      {Array.from(
                        { length: Math.min(5, clientPagination.totalPages) },
                        (_, i) => {
                          const pageNum =
                            Math.max(
                              1,
                              Math.min(
                                clientPagination.totalPages - 4,
                                clientPagination.currentPage - 2
                              )
                            ) + i;
                          if (pageNum > clientPagination.totalPages)
                            return null;
                          return (
                            <button
                              key={pageNum}
                              onClick={() => handlePageChange(pageNum)}
                              className={`cursor-pointer rounded-lg px-3 py-2 text-sm font-medium transition-colors ${
                                pageNum === clientPagination.currentPage
                                  ? "border border-blue-500/30 bg-blue-500/20 text-blue-400"
                                  : "border border-slate-700/50 bg-slate-800/50 text-slate-400 hover:bg-slate-700/50"
                              }`}
                            >
                              {pageNum}
                            </button>
                          );
                        }
                      )}
                    </div>
                    <button
                      onClick={() =>
                        handlePageChange(clientPagination.currentPage + 1)
                      }
                      disabled={!clientPagination.hasNextPage}
                      className="cursor-pointer rounded-lg border border-slate-700/50 bg-slate-800/50 px-3 py-2 text-sm font-medium text-slate-400 transition-colors hover:bg-slate-700/50 disabled:cursor-not-allowed disabled:opacity-50"
                    >
                      Next
                    </button>
                  </div>
                </div>
              </div>
            )}
          </div>
        </div>

        {/* Filters - Right Side */}
        <div className="w-80 flex-shrink-0">
          <div className="scrollbar-thin scrollbar-thumb-slate-700 scrollbar-track-transparent sticky top-24 h-[calc(100vh-220px)] overflow-y-auto rounded-2xl border border-slate-800/50 bg-slate-900/50 p-6 backdrop-blur-xl">
            <h2 className="mb-6 text-lg font-semibold text-white">Filters</h2>
            <div className="space-y-5">
              <div>
                <label className="mb-2 block text-sm font-medium text-slate-400">
                  Symbol
                </label>
                <input
                  type="text"
                  value={filters.symbol}
                  onChange={e => handleFilterChange("symbol", e.target.value)}
                  placeholder="e.g., BTCUSDT"
                  className="w-full rounded-xl border border-slate-700/50 bg-slate-800/50 px-4 py-2.5 text-white placeholder-slate-500 focus:border-blue-500/50 focus:outline-none focus:ring-2 focus:ring-blue-500/50"
                />
              </div>
              <div>
                <label className="mb-2 block text-sm font-medium text-slate-400">
                  Direction
                </label>
                <select
                  value={filters.direction}
                  onChange={e =>
                    handleFilterChange("direction", e.target.value)
                  }
                  className="w-full rounded-xl border border-slate-700/50 bg-slate-800/50 px-4 py-2.5 text-white focus:border-blue-500/50 focus:outline-none focus:ring-2 focus:ring-blue-500/50"
                >
                  <option value="">All</option>
                  <option value="long">Long</option>
                  <option value="short">Short</option>
                </select>
              </div>
              <div>
                <label className="mb-2 block text-sm font-medium text-slate-400">
                  Status
                </label>
                <select
                  value={filters.status}
                  onChange={e => handleFilterChange("status", e.target.value)}
                  className="w-full rounded-xl border border-slate-700/50 bg-slate-800/50 px-4 py-2.5 text-white focus:border-blue-500/50 focus:outline-none focus:ring-2 focus:ring-blue-500/50"
                >
                  <option value="">All</option>
                  <option value="executed">Executed</option>
                  <option value="pending">Pending</option>
                  <option value="cancelled">Cancelled</option>
                </select>
              </div>
              <div>
                <label className="mb-2 block text-sm font-medium text-slate-400">
                  Order ID
                </label>
                <input
                  type="text"
                  value={filters.orderId}
                  onChange={e => handleFilterChange("orderId", e.target.value)}
                  placeholder="e.g., c87ca633..."
                  className="w-full rounded-xl border border-slate-700/50 bg-slate-800/50 px-4 py-2.5 text-white placeholder-slate-500 focus:border-blue-500/50 focus:outline-none focus:ring-2 focus:ring-blue-500/50"
                />
              </div>
              <div>
                <label className="mb-2 block text-sm font-medium text-slate-400">
                  Market Structure
                </label>
                <select
                  value={filters.marketStructure}
                  onChange={e =>
                    handleFilterChange("marketStructure", e.target.value)
                  }
                  className="w-full rounded-xl border border-slate-700/50 bg-slate-800/50 px-4 py-2.5 text-white focus:border-blue-500/50 focus:outline-none focus:ring-2 focus:ring-blue-500/50"
                >
                  <option value="">All</option>
                  <option value="bullish">Bullish</option>
                  <option value="bearish">Bearish</option>
                  <option value="ranged">Ranged</option>
                </select>
              </div>
              <div>
                <label className="mb-2 block text-sm font-medium text-slate-400">
                  Position Status
                </label>
                <select
                  value={filters.positionStatus}
                  onChange={e =>
                    handleFilterChange("positionStatus", e.target.value)
                  }
                  className="w-full rounded-xl border border-slate-700/50 bg-slate-800/50 px-4 py-2.5 text-white focus:border-blue-500/50 focus:outline-none focus:ring-2 focus:ring-blue-500/50"
                >
                  <option value="">All</option>
                  <option value="open">Open</option>
                  <option value="win">Win</option>
                  <option value="loss">Loss</option>
                </select>
              </div>
              <div>
                <label className="mb-2 block text-sm font-medium text-slate-400">
                  Pattern Type
                </label>
                <select
                  value={filters.patternType}
                  onChange={e =>
                    handleFilterChange("patternType", e.target.value)
                  }
                  className="w-full rounded-xl border border-slate-700/50 bg-slate-800/50 px-4 py-2.5 text-white focus:border-blue-500/50 focus:outline-none focus:ring-2 focus:ring-blue-500/50"
                >
                  <option value="">All</option>
                  <option value="fvg">FVG</option>
                  <option value="touch_and_go">Touch & Go</option>
                  <option value="order_block">Order Block</option>
                  <option value="choch">CHOCH</option>
                  <option value="swing_point">Swing Point</option>
                  <option value="breakout_candle">Breakout Candle</option>
                  <option value="displacement">Displacement</option>
                </select>
              </div>
              <div>
                <label className="mb-2 block text-sm font-medium text-slate-400">
                  Comment Search
                </label>
                <input
                  type="text"
                  value={filters.comment}
                  onChange={e => handleFilterChange("comment", e.target.value)}
                  placeholder="Search in comments..."
                  className="w-full rounded-xl border border-slate-700/50 bg-slate-800/50 px-4 py-2.5 text-white placeholder-slate-500 focus:border-blue-500/50 focus:outline-none focus:ring-2 focus:ring-blue-500/50"
                />
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
