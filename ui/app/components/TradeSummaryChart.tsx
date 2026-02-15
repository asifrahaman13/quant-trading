"use client";

import {
  PieChart,
  Pie,
  Cell,
  ResponsiveContainer,
  Legend,
  Tooltip,
} from "recharts";

interface TradeSummaryChartProps {
  totalTrades: number;
  wins: number;
  losses: number;
  openPositions: number;
}

const COLORS = {
  win: "#10B981",
  loss: "#EF4444",
  open: "#6B7280",
};

export default function TradeSummaryChart({
  totalTrades,
  wins,
  losses,
  openPositions,
}: TradeSummaryChartProps) {
  const data = [
    {
      name: "Wins",
      value: wins,
      color: COLORS.win,
      percentage:
        totalTrades > 0 ? ((wins / totalTrades) * 100).toFixed(1) : "0",
    },
    {
      name: "Losses",
      value: losses,
      color: COLORS.loss,
      percentage:
        totalTrades > 0 ? ((losses / totalTrades) * 100).toFixed(1) : "0",
    },
    {
      name: "Open",
      value: openPositions,
      color: COLORS.open,
      percentage:
        totalTrades > 0
          ? ((openPositions / totalTrades) * 100).toFixed(1)
          : "0",
    },
  ].filter(item => item.value > 0);

  const CustomTooltip = ({ active, payload }: any) => {
    if (active && payload && payload.length) {
      const data = payload[0].payload;
      return (
        <div className="rounded-xl border border-slate-700/50 bg-slate-800 p-3 shadow-xl">
          <p className="text-sm font-medium text-white">{data.name}</p>
          <p className="text-sm text-slate-400">
            {data.value} trades ({data.percentage}%)
          </p>
        </div>
      );
    }
    return null;
  };

  const CustomLegend = ({ payload }: any) => {
    return (
      <div className="mt-4 flex justify-center space-x-6">
        {payload.map((entry: any, index: number) => (
          <div key={index} className="flex items-center space-x-2">
            <div
              className="h-3 w-3 rounded-full"
              style={{ backgroundColor: entry.color }}
            />
            <span className="text-sm text-slate-400">
              {entry.value}: {entry.payload.value} ({entry.payload.percentage}%)
            </span>
          </div>
        ))}
      </div>
    );
  };

  if (totalTrades === 0) {
    return (
      <div className="rounded-2xl border border-slate-800/50 bg-slate-900/50 p-6 backdrop-blur-xl">
        <h3 className="mb-4 text-lg font-semibold text-white">Trade Summary</h3>
        <div className="flex h-64 items-center justify-center">
          <div className="text-center">
            <div className="mb-2 text-4xl text-slate-500">📊</div>
            <div className="text-sm text-slate-400">No trades to display</div>
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className="rounded-2xl border border-slate-800/50 bg-slate-900/50 p-6 backdrop-blur-xl">
      <h3 className="mb-4 text-lg font-semibold text-white">Trade Summary</h3>
      <div className="h-64">
        <ResponsiveContainer width="100%" height="100%">
          <PieChart>
            <Pie
              data={data}
              cx="50%"
              cy="50%"
              innerRadius={40}
              outerRadius={80}
              paddingAngle={2}
              dataKey="value"
            >
              {data.map((entry, index) => (
                <Cell key={`cell-${index}`} fill={entry.color} />
              ))}
            </Pie>
            <Tooltip content={<CustomTooltip />} />
            <Legend content={<CustomLegend />} />
          </PieChart>
        </ResponsiveContainer>
      </div>

      {/* Summary Stats */}
      <div className="mt-6 grid grid-cols-2 gap-4 md:grid-cols-4">
        <div className="rounded-xl border border-slate-700/30 bg-slate-800/50 p-3 text-center">
          <div className="text-2xl font-bold text-blue-400">{totalTrades}</div>
          <div className="text-xs text-slate-500">Total Trades</div>
        </div>
        <div className="rounded-xl border border-emerald-500/20 bg-emerald-500/10 p-3 text-center">
          <div className="text-2xl font-bold text-emerald-400">{wins}</div>
          <div className="text-xs text-slate-500">Wins</div>
        </div>
        <div className="rounded-xl border border-red-500/20 bg-red-500/10 p-3 text-center">
          <div className="text-2xl font-bold text-red-400">{losses}</div>
          <div className="text-xs text-slate-500">Losses</div>
        </div>
        <div className="rounded-xl border border-slate-700/30 bg-slate-800/50 p-3 text-center">
          <div className="text-2xl font-bold text-slate-400">
            {openPositions}
          </div>
          <div className="text-xs text-slate-500">Open</div>
        </div>
      </div>

      {/* Win Rate & Performance */}
      {wins + losses > 0 && (
        <div className="mt-4 grid grid-cols-2 gap-4 text-center">
          <div className="rounded-xl bg-slate-800/30 p-3">
            <div className="text-sm text-slate-400">Win Rate</div>
            <div className="text-xl font-bold text-emerald-400">
              {((wins / (wins + losses)) * 100).toFixed(1)}%
            </div>
          </div>
          <div className="rounded-xl bg-slate-800/30 p-3">
            <div className="text-sm text-slate-400">Profit Factor</div>
            <div className="text-xl font-bold text-blue-400">
              {losses > 0
                ? (wins / losses).toFixed(2)
                : wins > 0
                  ? "∞"
                  : "0.00"}
            </div>
          </div>
        </div>
      )}

      {/* Trading Insights */}
      {totalTrades > 0 && (
        <div className="mt-4 rounded-xl border border-slate-700/30 bg-slate-800/30 p-4">
          <div className="text-center text-sm">
            {wins > losses ? (
              <span className="font-medium text-emerald-400">
                📈 Strong performance - keep up the good work!
              </span>
            ) : losses > wins ? (
              <span className="font-medium text-red-400">
                📉 Room for improvement - review your strategy
              </span>
            ) : (
              <span className="font-medium text-blue-400">
                ⚖️ Balanced results - analyze what works
              </span>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
