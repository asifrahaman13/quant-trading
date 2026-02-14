"use client";

import React from "react";
import {
  BarChart,
  Bar,
  XAxis,
  YAxis,
  CartesianGrid,
  Tooltip,
  ResponsiveContainer,
  ReferenceLine,
} from "recharts";

interface DayData {
  _id: { day: number; month: number; year: number };
  wins: number;
  losses: number;
  total: number;
  win_rate: number;
  net_result: number;
}

interface WinLossStreakChartProps {
  trades: DayData[];
}

interface ChartDayData {
  date: string;
  displayDate: string;
  wins: number;
  losses: number;
  net: number;
  total: number;
}

function WinLossStreakChart({ trades }: WinLossStreakChartProps) {
  if (!trades || trades.length === 0) {
    return (
      <div className="rounded-2xl border border-slate-800/50 bg-slate-900/50 p-6 backdrop-blur-xl">
        <h3 className="mb-4 text-lg font-semibold text-white">
          Win/Loss by Day
        </h3>
        <div className="flex h-48 items-center justify-center">
          <div className="text-center">
            <div className="mb-2 text-4xl text-slate-500">📊</div>
            <div className="text-sm text-slate-400">
              No trade data to display
            </div>
          </div>
        </div>
      </div>
    );
  }

  // Backend provides aggregated data: [{_id: {day, month, year}, wins, losses, total, win_rate, net_result}]
  const dailyData: ChartDayData[] = trades
    .map(dayData => {
      const date = new Date(
        dayData._id.year,
        dayData._id.month - 1,
        dayData._id.day
      );
      const displayDate = date.toLocaleDateString("en-IN", {
        day: "numeric",
        month: "short",
      });

      return {
        date: date.toISOString().split("T")[0],
        displayDate,
        wins: dayData.wins,
        losses: dayData.losses,
        total: dayData.total,
        net: dayData.net_result,
      };
    })
    .sort((a, b) => a.date.localeCompare(b.date));

  // Calculate simple stats from aggregated data
  const totalWins = dailyData.reduce((sum, day) => sum + day.wins, 0);
  const totalLosses = dailyData.reduce((sum, day) => sum + day.losses, 0);
  const totalTrades = totalWins + totalLosses;
  const overallWinRate = totalTrades > 0 ? (totalWins / totalTrades) * 100 : 0;

  const CustomTooltip = ({ active, payload }: any) => {
    if (active && payload && payload.length) {
      const data = payload[0].payload;
      return (
        <div className="rounded-xl border border-slate-700/50 bg-slate-800 p-4 shadow-xl">
          <p className="mb-2 text-sm font-semibold text-white">
            {data.displayDate}
          </p>
          <div className="space-y-1">
            <p className="text-sm">
              <span className="mr-2 inline-block h-3 w-3 rounded-full bg-emerald-400"></span>
              Wins:{" "}
              <span className="font-medium text-emerald-400">{data.wins}</span>
            </p>
            <p className="text-sm">
              <span className="mr-2 inline-block h-3 w-3 rounded-full bg-red-400"></span>
              Losses:{" "}
              <span className="font-medium text-red-400">{data.losses}</span>
            </p>
            <p className="mt-1 border-t border-slate-700 pt-1 text-sm text-slate-400">
              Net:{" "}
              <span
                className={`font-medium ${data.net >= 0 ? "text-emerald-400" : "text-red-400"}`}
              >
                {data.net >= 0 ? "+" : ""}
                {data.net}
              </span>
            </p>
          </div>
        </div>
      );
    }
    return null;
  };

  if (!trades || trades.length === 0) {
    return (
      <div className="rounded-2xl border border-slate-800/50 bg-slate-900/50 p-6 backdrop-blur-xl">
        <h3 className="mb-4 text-lg font-semibold text-white">
          Win/Loss Performance
        </h3>
        <div className="flex h-64 items-center justify-center">
          <div className="text-center">
            <div className="mb-2 text-4xl text-slate-500">📊</div>
            <div className="text-sm text-slate-400">
              No closed trades to display
            </div>
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className="rounded-2xl border border-slate-800/50 bg-slate-900/50 p-6 backdrop-blur-xl">
      <div className="mb-4 flex items-center justify-between">
        <h3 className="text-lg font-semibold text-white">
          Win/Loss Performance
        </h3>
        <div className="flex items-center gap-4 text-xs">
          <div className="flex items-center gap-1">
            <div className="h-3 w-3 rounded-sm bg-emerald-400"></div>
            <span className="text-slate-400">Wins</span>
          </div>
          <div className="flex items-center gap-1">
            <div className="h-3 w-3 rounded-sm bg-red-400"></div>
            <span className="text-slate-400">Losses</span>
          </div>
        </div>
      </div>

      <div className="h-64">
        <ResponsiveContainer width="100%" height="100%">
          <BarChart
            data={dailyData}
            margin={{ top: 20, right: 30, left: 0, bottom: 5 }}
          >
            <CartesianGrid strokeDasharray="3 3" stroke="#334155" />
            <XAxis
              dataKey="displayDate"
              tick={{ fontSize: 11, fill: "#94a3b8" }}
              tickLine={false}
              axisLine={{ stroke: "#475569" }}
            />
            <YAxis
              tick={{ fontSize: 11, fill: "#94a3b8" }}
              tickLine={false}
              axisLine={{ stroke: "#475569" }}
              allowDecimals={false}
            />
            <Tooltip
              content={<CustomTooltip />}
              cursor={{ fill: "rgba(148, 163, 184, 0.1)" }}
            />
            <ReferenceLine y={0} stroke="#64748b" strokeDasharray="3 3" />
            <Bar
              dataKey="wins"
              name="Wins"
              fill="#34d399"
              radius={[4, 4, 0, 0]}
              maxBarSize={40}
            />
            <Bar
              dataKey="losses"
              name="Losses"
              fill="#f87171"
              radius={[4, 4, 0, 0]}
              maxBarSize={40}
            />
          </BarChart>
        </ResponsiveContainer>
      </div>

      {/* Stats */}
      <div className="mt-6 grid grid-cols-3 gap-4">
        <div className="rounded-xl border border-slate-700/30 bg-slate-800/50 p-4 text-center">
          <div className="text-2xl font-bold text-blue-400">
            {overallWinRate.toFixed(1)}%
          </div>
          <div className="mt-1 text-xs text-slate-500">Win Rate</div>
        </div>
        <div className="rounded-xl border border-emerald-500/20 bg-emerald-500/10 p-4 text-center">
          <div className="text-2xl font-bold text-emerald-400">{totalWins}</div>
          <div className="mt-1 text-xs text-slate-500">Total Wins</div>
        </div>
        <div className="rounded-xl border border-red-500/20 bg-red-500/10 p-4 text-center">
          <div className="text-2xl font-bold text-red-400">{totalLosses}</div>
          <div className="mt-1 text-xs text-slate-500">Total Losses</div>
        </div>
      </div>

      {dailyData.length > 0 && (
        <div className="mt-4 rounded-xl border border-slate-700/30 bg-slate-800/30 p-3">
          <div className="text-center text-xs text-slate-500">
            {dailyData.length === 1 ? (
              <span>Trading data for {dailyData[0].displayDate}</span>
            ) : (
              <span>
                Showing {dailyData.length} trading days from{" "}
                {dailyData[0].displayDate} to{" "}
                {dailyData[dailyData.length - 1].displayDate}
              </span>
            )}
          </div>
        </div>
      )}
    </div>
  );
}

// Memoize for performance optimization
export default React.memo(WinLossStreakChart);
