'use client';

import React, { useMemo } from 'react';

interface TradeRecord {
  _id: string;
  pattern_type?: string;
  position_status?: string;
  timestamp: string;
  symbol?: string;
  direction?: string;
}

interface EntryTypeWinRateChartProps {
  trades: TradeRecord[];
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
    if (!entryType || entryType === 'unknown') return 'Unknown';
    
    // Convert snake_case to Title Case automatically
    return entryType
      .split('_')
      .map(word => word.charAt(0).toUpperCase() + word.slice(1).toLowerCase())
      .join(' ');
  };

  // Helper function to generate colors dynamically
  const generateColor = (index: number): string => {
    const colorPalette = [
      'from-purple-500 to-pink-500',      // Purple to Pink
      'from-blue-500 to-cyan-500',       // Blue to Cyan
      'from-green-500 to-emerald-500',   // Green to Emerald
      'from-orange-500 to-red-500',      // Orange to Red
      'from-indigo-500 to-purple-500',   // Indigo to Purple
      'from-yellow-500 to-orange-500',   // Yellow to Orange
      'from-rose-500 to-pink-500',       // Rose to Pink
      'from-teal-500 to-cyan-500',       // Teal to Cyan
      'from-lime-500 to-green-500',      // Lime to Green
      'from-amber-500 to-orange-500',    // Amber to Orange
      'from-violet-500 to-purple-500',   // Violet to Purple
      'from-sky-500 to-blue-500',        // Sky to Blue
    ];
    
    return colorPalette[index % colorPalette.length] || 'from-slate-500 to-slate-600';
  };

  const entryTypeStats = useMemo((): EntryTypeStats[] => {
    // Group trades by entry type (use original pattern_type values as-is)
    const grouped = trades.reduce((acc, trade) => {
      const entryType = trade.pattern_type || 'unknown';

      if (!acc[entryType]) {
        acc[entryType] = [];
      }
      acc[entryType].push(trade);
      return acc;
    }, {} as Record<string, TradeRecord[]>);

    // Calculate stats for each entry type
    const stats: EntryTypeStats[] = Object.entries(grouped).map(([entryType, typeTrades], index) => {
      const wins = typeTrades.filter(t => t.position_status === 'win').length;
      const losses = typeTrades.filter(t => t.position_status === 'loss').length;
      const openTrades = typeTrades.filter(t => !t.position_status || t.position_status === 'open').length;
      const totalClosedTrades = wins + losses;
      const winRate = totalClosedTrades > 0 ? (wins / totalClosedTrades) * 100 : 0;

      return {
        entryType,
        displayName: formatDisplayName(entryType),
        totalTrades: typeTrades.length,
        wins,
        losses,
        openTrades,
        winRate,
        color: generateColor(index)
      };
    });

    // Sort by total trades (most active first)
    return stats.sort((a, b) => b.totalTrades - a.totalTrades);
  }, [trades]);

  const getWinRateColor = (winRate: number) => {
    if (winRate >= 50) return 'text-emerald-400';
    return 'text-red-400';
  };

  const getWinRateIcon = (winRate: number) => {
    if (winRate >= 50) {
      return (
        <svg className="w-5 h-5 text-emerald-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
          <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M13 7h8m0 0v8m0-8l-8 8-4-4-6 6" />
        </svg>
      );
    }
    return (
      <svg className="w-5 h-5 text-red-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
        <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M13 17h8m0 0V9m0 8l-8-8-4 4-6-6" />
      </svg>
    );
  };

  if (entryTypeStats.length === 0) {
    return (
      <div className="bg-slate-900/50 backdrop-blur-xl rounded-2xl border border-slate-800/50 p-6">
        <h2 className="text-xl font-semibold text-white mb-4">Entry Type Win Rates</h2>
        <div className="text-center py-12">
          <div className="text-slate-400">No entry type data available</div>
          <div className="text-slate-500 text-sm mt-1">Trades need pattern_type field</div>
        </div>
      </div>
    );
  }

  return (
    <div className="bg-slate-900/50 backdrop-blur-xl rounded-2xl border border-slate-800/50 p-6">
      <div className="flex items-center justify-between mb-6">
        <h2 className="text-xl font-semibold text-white">Entry Type Win Rates</h2>
        <div className="text-sm text-slate-400">
          Based on {entryTypeStats.reduce((total, stat) => total + stat.totalTrades, 0)} total trades
        </div>
      </div>

      <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-4">
        {entryTypeStats.map((stat) => {
          const closedTrades = stat.wins + stat.losses;
          
          return (
            <div
              key={stat.entryType}
              className="bg-slate-800/50 border border-slate-700/50 rounded-xl p-4 hover:bg-slate-800/70 transition-colors"
            >
              {/* Header */}
              <div className="flex items-center justify-between mb-3">
                <div className={`text-sm font-medium bg-gradient-to-r ${stat.color} bg-clip-text text-transparent`}>
                  {stat.displayName}
                </div>
                <div className="flex items-center gap-1">
                  {getWinRateIcon(stat.winRate)}
                  <span className={`text-lg font-bold ${getWinRateColor(stat.winRate)}`}>
                    {closedTrades > 0 ? `${stat.winRate.toFixed(1)}%` : 'N/A'}
                  </span>
                </div>
              </div>

              {/* Stats */}
              <div className="space-y-2">
                <div className="flex justify-between text-sm">
                  <span className="text-slate-400">Total Trades:</span>
                  <span className="text-white font-medium">{stat.totalTrades}</span>
                </div>
                
                <div className="flex justify-between text-sm">
                  <span className="text-slate-400">Closed Trades:</span>
                  <span className="text-white font-medium">{closedTrades}</span>
                </div>

                <div className="flex justify-between text-sm">
                  <span className="text-emerald-400">Wins:</span>
                  <span className="text-emerald-400 font-medium">{stat.wins}</span>
                </div>

                <div className="flex justify-between text-sm">
                  <span className="text-red-400">Losses:</span>
                  <span className="text-red-400 font-medium">{stat.losses}</span>
                </div>

                {stat.openTrades > 0 && (
                  <div className="flex justify-between text-sm">
                    <span className="text-amber-400">Open:</span>
                    <span className="text-amber-400 font-medium">{stat.openTrades}</span>
                  </div>
                )}
              </div>

              {/* Progress Bar */}
              {closedTrades > 0 && (
                <div className="mt-3">
                  <div className="flex justify-between text-xs text-slate-500 mb-1">
                    <span>Win Rate</span>
                    <span>{stat.winRate.toFixed(1)}%</span>
                  </div>
                  <div className="w-full bg-slate-700/50 rounded-full h-2">
                    <div
                      className={`h-2 rounded-full bg-gradient-to-r ${
                        stat.winRate >= 50 
                          ? 'from-emerald-500 to-green-500'
                          : 'from-red-500 to-rose-500'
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
      <div className="mt-6 p-4 bg-slate-800/30 border border-slate-700/30 rounded-xl">
        <div className="grid grid-cols-2 md:grid-cols-4 gap-4 text-center">
          <div>
            <div className="text-2xl font-bold text-white">
              {entryTypeStats.length}
            </div>
            <div className="text-sm text-slate-400">Entry Types</div>
          </div>
          <div>
            <div className="text-2xl font-bold text-emerald-400">
              {entryTypeStats.filter(s => s.winRate >= 50 && s.wins + s.losses > 0).length}
            </div>
            <div className="text-sm text-slate-400">Profitable Types</div>
          </div>
          <div>
            <div className="text-2xl font-bold text-blue-400">
              {entryTypeStats.reduce((total, stat) => total + stat.totalTrades, 0)}
            </div>
            <div className="text-sm text-slate-400">Total Trades</div>
          </div>
          <div>
            <div className="text-2xl font-bold text-purple-400">
              {entryTypeStats.reduce((total, stat) => total + (stat.wins + stat.losses), 0) > 0
                ? (
                    (entryTypeStats.reduce((total, stat) => total + stat.wins, 0) /
                     entryTypeStats.reduce((total, stat) => total + (stat.wins + stat.losses), 0)) * 100
                  ).toFixed(1)
                : '0.0'}%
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