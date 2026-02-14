"use client";

import { useState, useEffect } from "react";
import {
  BarChart,
  Bar,
  XAxis,
  YAxis,
  CartesianGrid,
  Tooltip,
  ResponsiveContainer,
} from "recharts";

interface TradeRecord {
  _id: string;
  timestamp: string;
  symbol?: string;
  direction?: string;
  pattern_type?: string;
  entry_price?: number;
  sl_price?: number;
  tp_price?: number;
  quantity?: number;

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

interface CHOCHAnalytics {
  swingTypeStats: Array<{
    swing_type: string;
    count: number;
    win_rate: number;
    avg_pnl: number;
  }>;
  swingAgeDistribution: Array<{
    age_range: string;
    count: number;
    win_rate: number;
  }>;
  breakDistanceStats: Array<{
    distance_range: string;
    count: number;
    win_rate: number;
  }>;
  timeToBreakStats: Array<{
    time_range: string;
    count: number;
    win_rate: number;
  }>;
}

interface CHOCHSwingPointAnalyticsProps {
  trades: TradeRecord[];
}

const COLORS = {
  higher_low: "#10B981", // emerald-500
  lower_high: "#F59E0B", // amber-500
  primary: "#3B82F6", // blue-500
  secondary: "#8B5CF6", // violet-500
  accent: "#F97316", // orange-500
};

export default function CHOCHSwingPointAnalytics({
  trades,
}: CHOCHSwingPointAnalyticsProps) {
  const [analytics, setAnalytics] = useState<CHOCHAnalytics | null>(null);
  const [loading, setLoading] = useState(true);
  const [selectedMetric, setSelectedMetric] = useState<"count" | "win_rate">(
    "win_rate"
  );

  useEffect(() => {
    if (trades && trades.length > 0) {
      calculateAnalytics();
    } else {
      setLoading(false);
    }
  }, [trades]);

  const calculateAnalytics = () => {
    setLoading(true);

    // Filter trades with CHOCH swing point data
    const chochTrades = trades.filter(
      trade => trade.choch_swing_point && trade.pattern_type === "choch"
    );

    if (chochTrades.length === 0) {
      setAnalytics(null);
      setLoading(false);
      return;
    }

    // 1. Swing Type Statistics
    const swingTypeMap = new Map<
      string,
      { count: number; wins: number; totalPnl: number }
    >();

    // 2. Swing Age Distribution (time between swing formation and break)
    const ageMap = new Map<string, { count: number; wins: number }>();

    // 3. Break Distance Statistics (price distance from swing to break)
    const distanceMap = new Map<string, { count: number; wins: number }>();

    // 4. Time to Break Statistics (candles between swing and break)
    const timeMap = new Map<string, { count: number; wins: number }>();

    chochTrades.forEach(trade => {
      const swing = trade.choch_swing_point!;
      const isWin = calculateIsWin(trade); // You'll need to implement this based on your win/loss logic
      const pnl = calculatePnL(trade); // You'll need to implement this

      // Swing Type Stats
      const swingType = swing.swing_type;
      if (!swingTypeMap.has(swingType)) {
        swingTypeMap.set(swingType, { count: 0, wins: 0, totalPnl: 0 });
      }
      const swingStats = swingTypeMap.get(swingType)!;
      swingStats.count++;
      if (isWin) swingStats.wins++;
      swingStats.totalPnl += pnl;

      // Age Distribution
      const swingTime = new Date(swing.swing_timestamp).getTime();
      const breakTime = new Date(swing.break_timestamp).getTime();
      const ageHours = (breakTime - swingTime) / (1000 * 60 * 60);
      const ageRange = getAgeRange(ageHours);
      if (!ageMap.has(ageRange)) {
        ageMap.set(ageRange, { count: 0, wins: 0 });
      }
      const ageStats = ageMap.get(ageRange)!;
      ageStats.count++;
      if (isWin) ageStats.wins++;

      // Break Distance
      const distance = Math.abs(swing.break_price - swing.swing_price);
      const distancePct = (distance / swing.swing_price) * 100;
      const distanceRange = getDistanceRange(distancePct);
      if (!distanceMap.has(distanceRange)) {
        distanceMap.set(distanceRange, { count: 0, wins: 0 });
      }
      const distanceStats = distanceMap.get(distanceRange)!;
      distanceStats.count++;
      if (isWin) distanceStats.wins++;

      // Time to Break (candle difference)
      const candleDiff = swing.break_index - swing.swing_index;
      const timeRange = getTimeRange(candleDiff);
      if (!timeMap.has(timeRange)) {
        timeMap.set(timeRange, { count: 0, wins: 0 });
      }
      const timeStats = timeMap.get(timeRange)!;
      timeStats.count++;
      if (isWin) timeStats.wins++;
    });

    const newAnalytics: CHOCHAnalytics = {
      swingTypeStats: Array.from(swingTypeMap.entries()).map(
        ([type, stats]) => ({
          swing_type: type,
          count: stats.count,
          win_rate: (stats.wins / stats.count) * 100,
          avg_pnl: stats.totalPnl / stats.count,
        })
      ),
      swingAgeDistribution: Array.from(ageMap.entries()).map(
        ([range, stats]) => ({
          age_range: range,
          count: stats.count,
          win_rate: (stats.wins / stats.count) * 100,
        })
      ),
      breakDistanceStats: Array.from(distanceMap.entries()).map(
        ([range, stats]) => ({
          distance_range: range,
          count: stats.count,
          win_rate: (stats.wins / stats.count) * 100,
        })
      ),
      timeToBreakStats: Array.from(timeMap.entries()).map(([range, stats]) => ({
        time_range: range,
        count: stats.count,
        win_rate: (stats.wins / stats.count) * 100,
      })),
    };

    setAnalytics(newAnalytics);
    setLoading(false);
  };

  // Helper functions
  const calculateIsWin = (_trade: TradeRecord): boolean => {
    // Implement your win/loss logic here
    // This is a placeholder - you'll need to check actual trade outcomes
    return Math.random() > 0.4; // Placeholder: ~60% win rate
  };

  const calculatePnL = (_trade: TradeRecord): number => {
    // Implement your P&L calculation here
    // This is a placeholder
    return (Math.random() - 0.4) * 100; // Placeholder: random P&L
  };

  const getAgeRange = (hours: number): string => {
    if (hours < 1) return "< 1 hour";
    if (hours < 4) return "1-4 hours";
    if (hours < 12) return "4-12 hours";
    if (hours < 24) return "12-24 hours";
    if (hours < 72) return "1-3 days";
    return "> 3 days";
  };

  const getDistanceRange = (pct: number): string => {
    if (pct < 0.1) return "< 0.1%";
    if (pct < 0.5) return "0.1-0.5%";
    if (pct < 1.0) return "0.5-1.0%";
    if (pct < 2.0) return "1.0-2.0%";
    if (pct < 5.0) return "2.0-5.0%";
    return "> 5.0%";
  };

  const getTimeRange = (candles: number): string => {
    if (candles < 5) return "< 5 candles";
    if (candles < 10) return "5-10 candles";
    if (candles < 20) return "10-20 candles";
    if (candles < 50) return "20-50 candles";
    return "> 50 candles";
  };

  if (loading) {
    return (
      <div className="rounded-xl border border-slate-700/50 bg-slate-800/50 p-6">
        <div className="animate-pulse">
          <div className="mb-4 h-6 w-1/3 rounded-lg bg-slate-700"></div>
          <div className="space-y-3">
            <div className="h-4 w-full rounded bg-slate-700"></div>
            <div className="h-4 w-5/6 rounded bg-slate-700"></div>
            <div className="h-4 w-4/6 rounded bg-slate-700"></div>
          </div>
        </div>
      </div>
    );
  }

  if (!analytics || !analytics.swingTypeStats.length) {
    return (
      <div className="rounded-xl border border-slate-700/50 bg-slate-800/50 p-6">
        <h3 className="mb-4 text-lg font-semibold text-white">
          CHOCH Swing Point Analytics
        </h3>
        <div className="py-8 text-center text-slate-400">
          <div className="mb-2 text-2xl">📊</div>
          <p>No CHOCH trades with swing point data available</p>
          <p className="mt-2 text-sm">
            CHOCH trades will appear here once swing point information is
            recorded
          </p>
        </div>
      </div>
    );
  }

  return (
    <div className="rounded-xl border border-slate-700/50 bg-slate-800/50 p-6">
      <div className="mb-6 flex items-center justify-between">
        <h3 className="text-lg font-semibold text-white">
          CHOCH Swing Point Analytics
        </h3>
        <div className="flex items-center gap-3">
          <span className="text-sm text-slate-400">Show:</span>
          <select
            value={selectedMetric}
            onChange={e =>
              setSelectedMetric(e.target.value as "count" | "win_rate")
            }
            className="rounded-lg border border-slate-600 bg-slate-700 px-3 py-1 text-sm text-white focus:outline-none focus:ring-2 focus:ring-blue-500"
          >
            <option value="count">Trade Count</option>
            <option value="win_rate">Win Rate %</option>
          </select>
        </div>
      </div>

      <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
        {/* Swing Type Distribution */}
        <div className="rounded-lg bg-slate-900/50 p-4">
          <h4 className="mb-3 text-sm font-medium text-slate-300">
            Swing Type Performance
          </h4>
          <ResponsiveContainer width="100%" height={200}>
            <BarChart data={analytics.swingTypeStats}>
              <CartesianGrid strokeDasharray="3 3" stroke="#374151" />
              <XAxis
                dataKey="swing_type"
                stroke="#9CA3AF"
                fontSize={12}
                tickFormatter={value => value.replace("_", " ").toUpperCase()}
              />
              <YAxis stroke="#9CA3AF" fontSize={12} />
              <Tooltip
                contentStyle={{
                  backgroundColor: "#1F2937",
                  border: "1px solid #374151",
                  borderRadius: "8px",
                }}
                formatter={(value, name) => [
                  name === "count"
                    ? `${value} trades`
                    : `${Number(value).toFixed(1)}%`,
                  name === "count" ? "Count" : "Win Rate",
                ]}
              />
              <Bar
                dataKey={selectedMetric}
                fill={
                  selectedMetric === "count" ? COLORS.primary : COLORS.secondary
                }
                radius={[4, 4, 0, 0]}
              />
            </BarChart>
          </ResponsiveContainer>
        </div>

        {/* Time to Break Distribution */}
        <div className="rounded-lg bg-slate-900/50 p-4">
          <h4 className="mb-3 text-sm font-medium text-slate-300">
            Time to Structure Break
          </h4>
          <ResponsiveContainer width="100%" height={200}>
            <BarChart data={analytics.timeToBreakStats}>
              <CartesianGrid strokeDasharray="3 3" stroke="#374151" />
              <XAxis
                dataKey="time_range"
                stroke="#9CA3AF"
                fontSize={12}
                angle={-45}
                textAnchor="end"
                height={60}
              />
              <YAxis stroke="#9CA3AF" fontSize={12} />
              <Tooltip
                contentStyle={{
                  backgroundColor: "#1F2937",
                  border: "1px solid #374151",
                  borderRadius: "8px",
                }}
                formatter={(value, name) => [
                  name === "count"
                    ? `${value} trades`
                    : `${Number(value).toFixed(1)}%`,
                  name === "count" ? "Count" : "Win Rate",
                ]}
              />
              <Bar
                dataKey={selectedMetric}
                fill={
                  selectedMetric === "count" ? COLORS.accent : COLORS.higher_low
                }
                radius={[4, 4, 0, 0]}
              />
            </BarChart>
          </ResponsiveContainer>
        </div>

        {/* Swing Age Distribution */}
        <div className="rounded-lg bg-slate-900/50 p-4">
          <h4 className="mb-3 text-sm font-medium text-slate-300">
            Swing Age When Broken
          </h4>
          <ResponsiveContainer width="100%" height={200}>
            <BarChart data={analytics.swingAgeDistribution}>
              <CartesianGrid strokeDasharray="3 3" stroke="#374151" />
              <XAxis
                dataKey="age_range"
                stroke="#9CA3AF"
                fontSize={12}
                angle={-45}
                textAnchor="end"
                height={60}
              />
              <YAxis stroke="#9CA3AF" fontSize={12} />
              <Tooltip
                contentStyle={{
                  backgroundColor: "#1F2937",
                  border: "1px solid #374151",
                  borderRadius: "8px",
                }}
                formatter={(value, name) => [
                  name === "count"
                    ? `${value} trades`
                    : `${Number(value).toFixed(1)}%`,
                  name === "count" ? "Count" : "Win Rate",
                ]}
              />
              <Bar
                dataKey={selectedMetric}
                fill={
                  selectedMetric === "count"
                    ? COLORS.lower_high
                    : COLORS.secondary
                }
                radius={[4, 4, 0, 0]}
              />
            </BarChart>
          </ResponsiveContainer>
        </div>

        {/* Break Distance Distribution */}
        <div className="rounded-lg bg-slate-900/50 p-4">
          <h4 className="mb-3 text-sm font-medium text-slate-300">
            Distance from Swing to Break
          </h4>
          <ResponsiveContainer width="100%" height={200}>
            <BarChart data={analytics.breakDistanceStats}>
              <CartesianGrid strokeDasharray="3 3" stroke="#374151" />
              <XAxis
                dataKey="distance_range"
                stroke="#9CA3AF"
                fontSize={12}
                angle={-45}
                textAnchor="end"
                height={60}
              />
              <YAxis stroke="#9CA3AF" fontSize={12} />
              <Tooltip
                contentStyle={{
                  backgroundColor: "#1F2937",
                  border: "1px solid #374151",
                  borderRadius: "8px",
                }}
                formatter={(value, name) => [
                  name === "count"
                    ? `${value} trades`
                    : `${Number(value).toFixed(1)}%`,
                  name === "count" ? "Count" : "Win Rate",
                ]}
              />
              <Bar
                dataKey={selectedMetric}
                fill={
                  selectedMetric === "count" ? COLORS.primary : COLORS.accent
                }
                radius={[4, 4, 0, 0]}
              />
            </BarChart>
          </ResponsiveContainer>
        </div>
      </div>

      {/* Summary Statistics */}
      <div className="mt-6 grid grid-cols-2 gap-4 lg:grid-cols-4">
        <div className="rounded-lg bg-slate-900/50 p-3 text-center">
          <div className="text-higher_low text-2xl font-bold">
            {analytics.swingTypeStats.reduce(
              (sum, stat) => sum + stat.count,
              0
            )}
          </div>
          <div className="text-xs text-slate-400">Total CHOCH Trades</div>
        </div>

        <div className="rounded-lg bg-slate-900/50 p-3 text-center">
          <div className="text-2xl font-bold text-blue-400">
            {(
              analytics.swingTypeStats.reduce(
                (sum, stat) => sum + stat.win_rate * stat.count,
                0
              ) /
              analytics.swingTypeStats.reduce(
                (sum, stat) => sum + stat.count,
                0
              )
            ).toFixed(1)}
            %
          </div>
          <div className="text-xs text-slate-400">Overall Win Rate</div>
        </div>

        <div className="rounded-lg bg-slate-900/50 p-3 text-center">
          <div className="text-2xl font-bold text-emerald-400">
            {analytics.swingTypeStats.find(s => s.swing_type === "higher_low")
              ?.count || 0}
          </div>
          <div className="text-xs text-slate-400">Higher Low Breaks</div>
        </div>

        <div className="rounded-lg bg-slate-900/50 p-3 text-center">
          <div className="text-2xl font-bold text-amber-400">
            {analytics.swingTypeStats.find(s => s.swing_type === "lower_high")
              ?.count || 0}
          </div>
          <div className="text-xs text-slate-400">Lower High Breaks</div>
        </div>
      </div>
    </div>
  );
}
