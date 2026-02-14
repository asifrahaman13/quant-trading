"use client";

import React, { useMemo } from "react";

interface BackendEntryTypeStats {
  pattern_type: string;
  total_trades: number;
  winning_trades: number;
  losing_trades: number;
  open_trades: number;
  win_rate: number;
  average_rr: number;
  total_pnl: number;
}

interface EntryTypeWinRateChartProps {
  trades: BackendEntryTypeStats[];
}

interface EntryTypeStats {
  entryType: string;
  displayName: string;
  totalTrades: number;
  wins: number;
  losses: number;
  openTrades: number;
  winRate: number;
  color: string;
}

/**
 * Fully Dynamic Entry Type Win Rate Chart
 *
 * This component automatically discovers all unique pattern_type values from the trades data
 * and calculates win rates for each. Completely data-driven with zero hardcoding.
 *
 * Features:
 * - Auto-discovers entry types from MongoDB data (uses exact pattern_type values)
 * - Generates display names from snake_case automatically (e.g., "order_block" → "Order Block")
 * - Assigns colors dynamically from a predefined palette
 * - Scales automatically when new entry types are added to the algorithm
 * - No special cases or manual configuration needed
 */

function EntryTypeWinRateChart({ trades }: EntryTypeWinRateChartProps) {
  // Helper function to convert snake_case to Title Case
  const formatDisplayName = (entryType: string): string => {
    if (!entryType || entryType === "unknown") return "Unknown";

    // Convert snake_case to Title Case automatically
    return entryType
      .split("_")
      .map(word => word.charAt(0).toUpperCase() + word.slice(1).toLowerCase())
      .join(" ");
  };

  // Helper function to generate colors dynamically
  const generateColor = (index: number): string => {
    const colorPalette = [
      "from-purple-500 to-pink-500", // Purple to Pink
      "from-blue-500 to-cyan-500", // Blue to Cyan
      "from-green-500 to-emerald-500", // Green to Emerald
      "from-orange-500 to-red-500", // Orange to Red
      "from-indigo-500 to-purple-500", // Indigo to Purple
      "from-yellow-500 to-orange-500", // Yellow to Orange
      "from-rose-500 to-pink-500", // Rose to Pink
      "from-teal-500 to-cyan-500", // Teal to Cyan
      "from-lime-500 to-green-500", // Lime to Green
      "from-amber-500 to-orange-500", // Amber to Orange
      "from-violet-500 to-purple-500", // Violet to Purple
      "from-sky-500 to-blue-500", // Sky to Blue
    ];

    return (
      colorPalette[index % colorPalette.length] || "from-slate-500 to-slate-600"
    );
  };

  const entryTypeStats = useMemo((): EntryTypeStats[] => {
    // Process pre-aggregated backend data
    const stats: EntryTypeStats[] = trades.map((backendStats, index) => {
      const closedTrades =
        backendStats.winning_trades + backendStats.losing_trades;
      const winRate =
        closedTrades > 0
          ? (backendStats.winning_trades / closedTrades) * 100
          : 0;

      return {
        entryType: backendStats.pattern_type,
        displayName: formatDisplayName(backendStats.pattern_type),
        totalTrades: backendStats.total_trades,
        wins: backendStats.winning_trades,
        losses: backendStats.losing_trades,
        openTrades: backendStats.open_trades,
        winRate,
        color: generateColor(index),
      };
    });

    // Sort by total trades (most active first)
    return stats.sort((a, b) => b.totalTrades - a.totalTrades);
  }, [trades]);

  const getWinRateColor = (winRate: number) => {
    if (winRate >= 50) return "text-emerald-400";
    return "text-red-400";
  };

  const getWinRateIcon = (winRate: number) => {
    if (winRate >= 50) {
      return (
        <svg
          className="h-5 w-5 text-emerald-400"
          fill="none"
          stroke="currentColor"
          viewBox="0 0 24 24"
        >
          <path
            strokeLinecap="round"
            strokeLinejoin="round"
            strokeWidth={2}
            d="M13 7h8m0 0v8m0-8l-8 8-4-4-6 6"
          />
        </svg>
      );
    }
    return (
      <svg
        className="h-5 w-5 text-red-400"
        fill="none"
        stroke="currentColor"
        viewBox="0 0 24 24"
      >
        <path
          strokeLinecap="round"
          strokeLinejoin="round"
          strokeWidth={2}
          d="M13 17h8m0 0V9m0 8l-8-8-4 4-6-6"
        />
      </svg>
    );
  };

  if (entryTypeStats.length === 0) {
    return (
      <div className="rounded-2xl border border-slate-800/50 bg-slate-900/50 p-6 backdrop-blur-xl">
        <h2 className="mb-4 text-xl font-semibold text-white">
          Entry Type Win Rates
        </h2>
        <div className="py-12 text-center">
          <div className="text-slate-400">No entry type data available</div>
          <div className="mt-1 text-sm text-slate-500">
            Trades need pattern_type field
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className="rounded-2xl border border-slate-800/50 bg-slate-900/50 p-6 backdrop-blur-xl">
      <div className="mb-6 flex items-center justify-between">
        <h2 className="text-xl font-semibold text-white">
          Entry Type Win Rates
        </h2>
        <div className="text-sm text-slate-400">
          Based on{" "}
          {entryTypeStats.reduce((total, stat) => total + stat.totalTrades, 0)}{" "}
          total trades
        </div>
      </div>

      <div className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
        {entryTypeStats.map(stat => {
          const closedTrades = stat.wins + stat.losses;

          return (
            <div
              key={stat.entryType}
              className="rounded-xl border border-slate-700/50 bg-slate-800/50 p-4 transition-colors hover:bg-slate-800/70"
            >
              {/* Header */}
              <div className="mb-3 flex items-center justify-between">
                <div
                  className={`bg-gradient-to-r text-sm font-medium ${stat.color} bg-clip-text text-transparent`}
                >
                  {stat.displayName}
                </div>
                <div className="flex items-center gap-1">
                  {getWinRateIcon(stat.winRate)}
                  <span
                    className={`text-lg font-bold ${getWinRateColor(stat.winRate)}`}
                  >
                    {closedTrades > 0 ? `${stat.winRate.toFixed(1)}%` : "N/A"}
                  </span>
                </div>
              </div>

              {/* Stats */}
              <div className="space-y-2">
                <div className="flex justify-between text-sm">
                  <span className="text-slate-400">Total Trades:</span>
                  <span className="font-medium text-white">
                    {stat.totalTrades}
                  </span>
                </div>

                <div className="flex justify-between text-sm">
                  <span className="text-slate-400">Closed Trades:</span>
                  <span className="font-medium text-white">{closedTrades}</span>
                </div>

                <div className="flex justify-between text-sm">
                  <span className="text-emerald-400">Wins:</span>
                  <span className="font-medium text-emerald-400">
                    {stat.wins}
                  </span>
                </div>

                <div className="flex justify-between text-sm">
                  <span className="text-red-400">Losses:</span>
                  <span className="font-medium text-red-400">
                    {stat.losses}
                  </span>
                </div>

                {stat.openTrades > 0 && (
                  <div className="flex justify-between text-sm">
                    <span className="text-amber-400">Open:</span>
                    <span className="font-medium text-amber-400">
                      {stat.openTrades}
                    </span>
                  </div>
                )}
              </div>

              {/* Progress Bar */}
              {closedTrades > 0 && (
                <div className="mt-3">
                  <div className="mb-1 flex justify-between text-xs text-slate-500">
                    <span>Win Rate</span>
                    <span>{stat.winRate.toFixed(1)}%</span>
                  </div>
                  <div className="h-2 w-full rounded-full bg-slate-700/50">
                    <div
                      className={`h-2 rounded-full bg-gradient-to-r ${
                        stat.winRate >= 50
                          ? "from-emerald-500 to-green-500"
                          : "from-red-500 to-rose-500"
                      }`}
                      style={{ width: `${Math.min(stat.winRate, 100)}%` }}
                    />
                  </div>
                </div>
              )}
            </div>
          );
        })}
      </div>

      {/* Summary */}
      <div className="mt-6 rounded-xl border border-slate-700/30 bg-slate-800/30 p-4">
        <div className="grid grid-cols-2 gap-4 text-center md:grid-cols-4">
          <div>
            <div className="text-2xl font-bold text-white">
              {entryTypeStats.length}
            </div>
            <div className="text-sm text-slate-400">Entry Types</div>
          </div>
          <div>
            <div className="text-2xl font-bold text-emerald-400">
              {
                entryTypeStats.filter(
                  s => s.winRate >= 50 && s.wins + s.losses > 0
                ).length
              }
            </div>
            <div className="text-sm text-slate-400">Profitable Types</div>
          </div>
          <div>
            <div className="text-2xl font-bold text-blue-400">
              {entryTypeStats.reduce(
                (total, stat) => total + stat.totalTrades,
                0
              )}
            </div>
            <div className="text-sm text-slate-400">Total Trades</div>
          </div>
          <div>
            <div className="text-2xl font-bold text-purple-400">
              {entryTypeStats.reduce(
                (total, stat) => total + (stat.wins + stat.losses),
                0
              ) > 0
                ? (
                    (entryTypeStats.reduce(
                      (total, stat) => total + stat.wins,
                      0
                    ) /
                      entryTypeStats.reduce(
                        (total, stat) => total + (stat.wins + stat.losses),
                        0
                      )) *
                    100
                  ).toFixed(1)
                : "0.0"}
              %
            </div>
            <div className="text-sm text-slate-400">Overall Win Rate</div>
          </div>
        </div>
      </div>
    </div>
  );
}

// Memoize component to prevent unnecessary re-renders
export default React.memo(EntryTypeWinRateChart);
