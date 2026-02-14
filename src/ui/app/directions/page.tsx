"use client";

import { useState, useEffect } from "react";
import { ToastContainer, useToast } from "../components/Toast";
import {
  getDirections,
  runDirectionAnalysis as apiRunDirectionAnalysis,
} from "../lib/api";

interface DirectionData {
  symbol: string;
  direction: string | null | undefined;
  timestamp: string;
  timeframe: string;
  candles_analyzed: number;
  filtered_highs: Array<{ index: number; price: number }>;
  filtered_lows: Array<{ index: number; price: number }>;
  manual_override?: boolean;
  override_timestamp?: string;
  locked?: boolean;
}

export default function DirectionsPage() {
  const [directions, setDirections] = useState<DirectionData[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState<string | null>(null);

  // Service control states
  const [runningDirection, setRunningDirection] = useState(false);

  // Toast system
  const { toasts, showSuccess, showError, hideToast } = useToast();

  const fetchDirections = async () => {
    try {
      setLoading(true);
      const data = await getDirections();
      setDirections(data.directions || []);
      setError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Unknown error");
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    fetchDirections();

    // Auto-refresh every 30 seconds
    const interval = setInterval(fetchDirections, 30000);
    return () => clearInterval(interval);
  }, []);

  const updateDirection = async (
    symbol: string,
    newDirection: string,
    locked?: boolean
  ) => {
    try {
      setSaving(symbol);
      const response = await fetch(`/api/directions/${symbol}`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          direction: newDirection,
          locked: locked || false,
        }),
      });

      if (!response.ok) {
        throw new Error("Failed to update direction");
      }

      // Refresh the list
      await fetchDirections();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to update");
    } finally {
      setSaving(null);
    }
  };

  const getDirectionColor = (direction: string | null | undefined) => {
    if (!direction || typeof direction !== "string") {
      return "text-slate-400 bg-slate-500/10 border-slate-500/30"; // Default for unknown/null
    }

    switch (direction.toLowerCase()) {
      case "bullish":
        return "text-emerald-400 bg-emerald-500/10 border-emerald-500/30";
      case "bearish":
        return "text-red-400 bg-red-500/10 border-red-500/30";
      case "ranged":
        return "text-amber-400 bg-amber-500/10 border-amber-500/30";
      default:
        return "text-slate-400 bg-slate-500/10 border-slate-500/30";
    }
  };

  const getDirectionIcon = (direction: string | null | undefined) => {
    if (!direction || typeof direction !== "string") {
      return "?"; // Default for unknown/null
    }

    switch (direction.toLowerCase()) {
      case "bullish":
        return "↑";
      case "bearish":
        return "↓";
      case "ranged":
        return "↔";
      default:
        return "?";
    }
  };

  // Service control functions
  const runDirectionAnalysis = async () => {
    try {
      setRunningDirection(true);
      const result = await apiRunDirectionAnalysis();

      if (result.success) {
        // Refresh directions after analysis
        await fetchDirections();
        showSuccess("Direction analysis completed successfully! 🎯");
      } else {
        showError(`Direction analysis failed: ${result.message}`);
      }
    } catch (error) {
      console.error("Direction analysis error:", error);
      showError("Failed to run direction analysis");
    } finally {
      setRunningDirection(false);
    }
  };

  const formatTimestamp = (timestamp: string) => {
    try {
      const date = new Date(timestamp);
      return date.toLocaleString();
    } catch {
      return timestamp;
    }
  };

  const getTimeSince = (timestamp: string) => {
    try {
      const date = new Date(timestamp);
      const now = new Date();
      const diffMs = now.getTime() - date.getTime();
      const diffMins = Math.floor(diffMs / 60000);
      const diffHours = Math.floor(diffMins / 60);
      const diffDays = Math.floor(diffHours / 24);

      if (diffDays > 0) return `${diffDays}d ago`;
      if (diffHours > 0) return `${diffHours}h ago`;
      if (diffMins > 0) return `${diffMins}m ago`;
      return "just now";
    } catch {
      return "";
    }
  };

  // Count by direction
  const bullishCount = directions.filter(d => d.direction === "bullish").length;
  const bearishCount = directions.filter(d => d.direction === "bearish").length;
  const rangedCount = directions.filter(d => d.direction === "ranged").length;

  return (
    <div className="min-h-screen bg-slate-950">
      {/* Gradient background effect */}
      <div className="pointer-events-none fixed inset-0 bg-gradient-to-br from-blue-600/5 via-transparent to-purple-600/5" />

      <div className="relative w-full px-6 py-6">
        {/* Header */}
        <div className="mb-8">
          <h1 className="mb-2 bg-gradient-to-r from-white to-slate-400 bg-clip-text text-3xl font-bold text-transparent">
            Market Directions
          </h1>
          <p className="text-slate-500">
            View and override market direction for each symbol (from Service A)
          </p>
        </div>

        {/* Summary Stats */}
        <div className="mb-8 grid grid-cols-1 gap-4 md:grid-cols-4">
          <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-4">
            <div className="mb-1 text-sm text-slate-400">Total Symbols</div>
            <div className="text-2xl font-bold text-white">
              {directions.length}
            </div>
          </div>
          <div className="rounded-xl border border-emerald-800/30 bg-slate-900/50 p-4">
            <div className="mb-1 text-sm text-emerald-400">Bullish ↑</div>
            <div className="text-2xl font-bold text-emerald-400">
              {bullishCount}
            </div>
          </div>
          <div className="rounded-xl border border-red-800/30 bg-slate-900/50 p-4">
            <div className="mb-1 text-sm text-red-400">Bearish ↓</div>
            <div className="text-2xl font-bold text-red-400">
              {bearishCount}
            </div>
          </div>
          <div className="rounded-xl border border-amber-800/30 bg-slate-900/50 p-4">
            <div className="mb-1 text-sm text-amber-400">Ranged ↔</div>
            <div className="text-2xl font-bold text-amber-400">
              {rangedCount}
            </div>
          </div>
        </div>

        {/* Service Control Buttons */}
        <div className="mb-4 flex flex-col items-start justify-between gap-4 md:flex-row md:items-center">
          <div className="flex flex-wrap gap-3">
            <button
              onClick={fetchDirections}
              disabled={loading}
              className="cursor-pointer rounded-lg bg-blue-600 px-4 py-2 text-sm font-medium text-white transition-colors hover:bg-blue-700 disabled:cursor-not-allowed disabled:bg-slate-700"
            >
              {loading ? "Loading..." : "Refresh"}
            </button>

            <button
              onClick={runDirectionAnalysis}
              disabled={runningDirection}
              className="flex cursor-pointer items-center gap-2 rounded-lg bg-green-600 px-4 py-2 text-sm font-medium text-white transition-colors hover:bg-green-700 disabled:cursor-not-allowed disabled:bg-slate-700"
            >
              {runningDirection ? (
                <>
                  <div className="h-4 w-4 animate-spin rounded-full border-2 border-white border-t-transparent"></div>
                  Running Analysis...
                </>
              ) : (
                <>🔄 Run Direction Analysis</>
              )}
            </button>
          </div>

          <span className="text-sm text-slate-500">
            Auto-refreshes every 30s
          </span>
        </div>

        {/* Error Message */}
        {error && (
          <div className="mb-4 rounded-xl border border-red-500/30 bg-red-500/10 p-4 text-red-400">
            {error}
          </div>
        )}

        {/* Directions Table */}
        <div className="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/50">
          <div className="overflow-x-auto">
            <table className="w-full">
              <thead>
                <tr className="border-b border-slate-800">
                  <th className="w-40 px-4 py-3 text-left text-sm font-medium text-slate-400">
                    Symbol
                  </th>
                  <th className="w-24 px-4 py-3 text-left text-sm font-medium text-slate-400">
                    Timeframe
                  </th>
                  <th className="w-28 px-4 py-3 text-left text-sm font-medium text-slate-400">
                    Swings (H/L)
                  </th>
                  <th className="w-44 px-4 py-3 text-left text-sm font-medium text-slate-400">
                    Last Updated
                  </th>
                  <th className="w-32 px-4 py-3 text-left text-sm font-medium text-slate-400">
                    Source
                  </th>
                  <th className="px-4 py-3 text-right text-sm font-medium text-slate-400">
                    Direction
                  </th>
                </tr>
              </thead>
              <tbody>
                {loading && directions.length === 0 ? (
                  <tr>
                    <td
                      colSpan={7}
                      className="px-4 py-8 text-center text-slate-500"
                    >
                      Loading directions...
                    </td>
                  </tr>
                ) : directions.length === 0 ? (
                  <tr>
                    <td
                      colSpan={7}
                      className="px-4 py-8 text-center text-slate-500"
                    >
                      No directions found. Make sure Service A is running and
                      has analyzed symbols.
                    </td>
                  </tr>
                ) : (
                  directions.map(item => (
                    <tr
                      key={item.symbol}
                      className="border-b border-slate-800/50 transition-colors hover:bg-slate-800/30"
                    >
                      <td className="px-4 py-3">
                        <span className="font-mono font-medium text-white">
                          {item.symbol}
                        </span>
                      </td>
                      <td className="px-4 py-3 text-slate-400">
                        {item.timeframe}
                      </td>
                      <td className="px-4 py-3 text-slate-400">
                        <span className="text-emerald-400">
                          {item.filtered_highs?.length || 0}H
                        </span>
                        {" / "}
                        <span className="text-red-400">
                          {item.filtered_lows?.length || 0}L
                        </span>
                      </td>
                      <td className="px-4 py-3">
                        <div className="text-sm text-slate-400">
                          {getTimeSince(item.timestamp)}
                        </div>
                        <div className="text-xs text-slate-600">
                          {formatTimestamp(item.timestamp)}
                        </div>
                      </td>
                      <td className="px-4 py-3">
                        {item.manual_override ? (
                          <div className="flex items-center gap-2">
                            <span className="text-xs text-amber-400">
                              Manual Override
                            </span>
                            {item.locked && (
                              <span className="flex items-center gap-1 text-xs text-red-400">
                                🔒 Locked
                              </span>
                            )}
                          </div>
                        ) : (
                          <span className="text-xs text-slate-500">
                            Service A
                          </span>
                        )}
                      </td>
                      <td className="px-4 py-3">
                        <div className="flex justify-end gap-2">
                          {["bullish", "bearish", "ranged"].map(dir => (
                            <button
                              key={dir}
                              onClick={() => updateDirection(item.symbol, dir)}
                              disabled={
                                saving === item.symbol || item.direction === dir
                              }
                              className={`cursor-pointer whitespace-nowrap rounded-lg border px-3 py-1 text-xs font-medium transition-colors disabled:cursor-default ${
                                item.direction === dir
                                  ? getDirectionColor(dir)
                                  : "border-slate-700/50 text-slate-500 hover:border-slate-500 hover:text-slate-300"
                              } ${saving === item.symbol ? "opacity-50" : ""}`}
                            >
                              {getDirectionIcon(dir)} {dir}
                            </button>
                          ))}
                        </div>
                      </td>
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </div>
        </div>

        {/* Legend */}
        <div className="mt-6 text-sm text-slate-500">
          <p>
            <strong>Note:</strong> Manual overrides will be replaced by Service
            A on its next analysis cycle unless you disable the symbol in
            Service A.
          </p>
        </div>
      </div>

      {/* Toast Container */}
      <ToastContainer toasts={toasts} onClose={hideToast} />
    </div>
  );
}
