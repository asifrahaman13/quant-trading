"use client";

import React from "react";
import {
  BarChart,
  Bar,
  XAxis,
  YAxis,
  Tooltip,
  ResponsiveContainer,
  Cell,
  ReferenceLine,
} from "recharts";

interface Trade {
  _id: string;
  timestamp: string;
  symbol?: string;
  position_status?: string;
  direction?: string;
  pattern_type?: string;
  entry_price?: number;
  stop_loss_price?: number;
  take_profit_price?: number;
  sl_price?: number; // MongoDB field name
  tp_price?: number; // MongoDB field name
  quantity?: number;
  trade_value_usdt?: number;
  risk_reward_ratio?: number;
  pnl?: number; // Backend provided normalized PnL (-1/0/+1)
  pnl_usd?: number; // Backend provided actual dollar PnL
}

interface TradeBar {
  index: number;
  value: number;
  pnl: number;
  pnlPercent: number;
  pnl_usd: number;
  status: "win" | "loss";
  symbol: string;
  pattern_type?: string;
  date: string;
  time: string;
}

function TradeSequenceChart({ trades }: { trades: Trade[] }) {
  const closedTrades = trades
    .filter(t => t.position_status === "win" || t.position_status === "loss")
    .sort(
      (a, b) =>
        new Date(a.timestamp).getTime() - new Date(b.timestamp).getTime()
    );

  const formatToIST = (timestamp: string) => {
    try {
      const date = new Date(timestamp);
      const tz = "Asia/Kolkata";
      const datePart = date.toLocaleDateString("en-IN", {
        timeZone: tz,
        day: "numeric",
        month: "short",
        year: "numeric",
      });
      const timePart = date.toLocaleTimeString("en-IN", {
        timeZone: tz,
        hour: "numeric",
        minute: "2-digit",
        second: "2-digit",
        hour12: true,
      });
      return { date: datePart, time: timePart };
    } catch {
      return { date: "Unknown", time: "" };
    }
  };

  const barData: TradeBar[] = closedTrades.map((trade, index) => {
    // Use backend-provided pnl (-1/0/+1) for chart bars, pnl_usd for display
    const pnl = trade.pnl || 0; // Backend provides -1, 0, or +1 for chart
    const pnl_usd = trade.pnl_usd || 0; // Backend provides actual dollar amounts
    const formatted = formatToIST(trade.timestamp);

    return {
      index: index + 1,
      value: pnl_usd, // Use actual dollar amounts for bar height
      pnl,
      pnlPercent: pnl, // Keep same for compatibility
      pnl_usd, // Add actual dollar amount
      status: trade.position_status as "win" | "loss",
      symbol: trade.symbol || "Unknown",
      pattern_type: trade.pattern_type,
      date: formatted.date,
      time: formatted.time,
    };
  });

  const displayData = barData.slice(-50);

  let cumulative = 0;
  const cumulativeData = displayData.map(bar => {
    cumulative += bar.pnl_usd; // Use actual dollar amounts for cumulative
    return { ...bar, cumulative };
  });

  const totalPnL_USD = displayData.reduce((sum, d) => sum + d.pnl_usd, 0);
  const totalWins = displayData.filter(d => d.pnl > 0).length;
  const totalLosses = displayData.filter(d => d.pnl < 0).length;
  const totalWinAmount = displayData
    .filter(d => d.pnl > 0)
    .reduce((sum, d) => sum + d.pnl_usd, 0);
  const totalLossAmount = Math.abs(
    displayData.filter(d => d.pnl < 0).reduce((sum, d) => sum + d.pnl_usd, 0)
  );
  let peak = 0;
  let maxDrawdown = 0;
  let runningPnL = 0;
  for (const bar of displayData) {
    runningPnL += bar.pnl;
    if (runningPnL > peak) peak = runningPnL;
    const drawdown = peak - runningPnL;
    if (drawdown > maxDrawdown) maxDrawdown = drawdown;
  }

  let currentStreakProfit = 0;
  let maxWinStreakProfit = 0;
  for (const bar of displayData) {
    if (bar.status === "win") {
      currentStreakProfit += bar.pnl;
      if (currentStreakProfit > maxWinStreakProfit)
        maxWinStreakProfit = currentStreakProfit;
    } else {
      currentStreakProfit = 0;
    }
  }

  const maxAbsValue = Math.max(
    ...displayData.map(d => Math.abs(d.pnl_usd)),
    1 // Minimum value to prevent zero domain
  );

  const CustomTooltip = ({ active, payload }: any) => {
    if (active && payload && payload.length) {
      const data = payload[0].payload;
      return (
        <div className="rounded-xl border border-slate-700/50 bg-slate-800 p-4 shadow-xl">
          <div className="mb-2 flex items-center gap-2">
            <span className="text-lg">
              {data.status === "win" ? "🟢" : "🔴"}
            </span>
            <span
              className={`font-semibold ${data.status === "win" ? "text-emerald-400" : "text-red-400"}`}
            >
              {data.status.toUpperCase()}
            </span>
          </div>
          <p className="text-sm font-medium text-white">{data.symbol}</p>
          {data.pattern_type && (
            <p className="mb-1 text-xs text-slate-400">
              Pattern:{" "}
              <span
                className={`font-semibold ${
                  data.pattern_type === "swing_point"
                    ? "text-purple-400"
                    : data.pattern_type === "displacement"
                      ? "text-orange-400"
                      : "text-blue-400"
                }`}
              >
                {data.pattern_type === "swing_point"
                  ? "Swing Point"
                  : data.pattern_type === "displacement"
                    ? "Displacement"
                    : data.pattern_type === "breakout_candle"
                      ? "Breakout Candle"
                      : data.pattern_type}
              </span>
            </p>
          )}
          <p
            className={`text-lg font-bold ${data.pnl >= 0 ? "text-emerald-400" : "text-red-400"}`}
          >
            {data.pnl > 0
              ? `WIN: +$${Math.abs(data.pnl_usd).toFixed(2)}`
              : data.pnl < 0
                ? `LOSS: -$${Math.abs(data.pnl_usd).toFixed(2)}`
                : "OPEN ($0.00)"}
          </p>
          <p className="mt-2 text-xs text-slate-500">
            {data.date} at {data.time}
          </p>
          <p className="text-xs text-slate-500">Trade #{data.index}</p>
        </div>
      );
    }
    return null;
  };

  if (closedTrades.length === 0) {
    return (
      <div className="rounded-2xl border border-slate-800/50 bg-slate-900/50 p-6 backdrop-blur-xl">
        <h3 className="mb-4 text-lg font-semibold text-white">
          Trade Sequence
        </h3>
        <div className="flex h-48 items-center justify-center">
          <div className="text-center">
            <div className="mb-2 text-4xl text-slate-500">📈</div>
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
        <div>
          <h3 className="text-lg font-semibold text-white">Trade Sequence</h3>
          <p className="text-xs text-slate-500">
            Last {displayData.length} closed trades • Win/Loss visualization
          </p>
        </div>

        <div className="flex items-center gap-4">
          {/* Stats */}
          <div className="flex items-center gap-2">
            <div className="rounded-lg border border-emerald-500/20 bg-emerald-500/10 px-3 py-1.5 text-center">
              <span className="text-xs font-bold text-emerald-400">
                +${totalWinAmount.toFixed(2)}
              </span>
              <span className="ml-1 text-xs text-slate-500">
                ({totalWins}W)
              </span>
            </div>
            <div className="rounded-lg border border-red-500/20 bg-red-500/10 px-3 py-1.5 text-center">
              <span className="text-xs font-bold text-red-400">
                -${totalLossAmount.toFixed(2)}
              </span>
              <span className="ml-1 text-xs text-slate-500">
                ({totalLosses}L)
              </span>
            </div>
            <div
              className={`rounded-lg border px-3 py-1.5 text-center ${
                totalPnL_USD > 0
                  ? "border-emerald-500/20 bg-emerald-500/10"
                  : totalPnL_USD < 0
                    ? "border-red-500/20 bg-red-500/10"
                    : "border-slate-700/30 bg-slate-800/50"
              }`}
            >
              <span
                className={`text-xs font-bold ${
                  totalPnL_USD > 0
                    ? "text-emerald-400"
                    : totalPnL_USD < 0
                      ? "text-red-400"
                      : "text-slate-400"
                }`}
              >
                {totalPnL_USD >= 0 ? "+" : ""}${totalPnL_USD.toFixed(2)}
              </span>
              <span className="ml-1 text-xs text-slate-500">Net P&L</span>
            </div>
          </div>
        </div>
      </div>

      {/* Bar Chart */}
      <div className="h-56">
        <ResponsiveContainer width="100%" height="100%">
          <BarChart
            data={cumulativeData}
            margin={{ top: 10, right: 10, left: 0, bottom: 0 }}
            barCategoryGap={1}
          >
            <ReferenceLine y={0} stroke="#64748b" strokeWidth={1} />
            <XAxis dataKey="index" hide={true} />
            <YAxis
              domain={[-maxAbsValue * 1.2, maxAbsValue * 1.2]}
              tickFormatter={value => {
                if (Math.abs(value) < 0.01) return "$0";
                return `$${value.toFixed(1)}`;
              }}
              tick={{ fontSize: 10, fill: "#64748b" }}
              axisLine={false}
              tickLine={false}
              width={45}
            />
            <Tooltip
              content={<CustomTooltip />}
              cursor={{ fill: "rgba(255,255,255,0.02)" }}
            />
            <Bar dataKey="value" maxBarSize={14} radius={[3, 3, 3, 3]}>
              {cumulativeData.map((entry, index) => (
                <Cell
                  key={`cell-${index}`}
                  fill={entry.status === "win" ? "#34d399" : "#f87171"}
                  stroke={entry.status === "win" ? "#10b981" : "#ef4444"}
                  strokeWidth={1}
                />
              ))}
            </Bar>
          </BarChart>
        </ResponsiveContainer>
      </div>

      {/* Max Drawdown & Max Win Streak Stats */}
      <div className="mt-4 grid grid-cols-2 gap-4">
        <div className="flex items-center justify-between rounded-xl border border-red-500/20 bg-red-500/10 p-4">
          <div>
            <p className="text-xs text-slate-500">Max Drawdown</p>
            <p className="text-lg font-bold text-red-400">
              -{maxDrawdown.toFixed(2)} USDT
            </p>
          </div>
          <div className="text-2xl">📉</div>
        </div>
        <div className="flex items-center justify-between rounded-xl border border-emerald-500/20 bg-emerald-500/10 p-4">
          <div>
            <p className="text-xs text-slate-500">Best Win Streak Profit</p>
            <p className="text-lg font-bold text-emerald-400">
              +{maxWinStreakProfit.toFixed(2)} USDT
            </p>
          </div>
          <div className="text-2xl">🔥</div>
        </div>
      </div>

      {/* Visual streak indicator */}
      <div className="mt-4 flex items-center gap-1 overflow-x-auto pb-2">
        <span className="mr-2 flex-shrink-0 text-xs text-slate-500">
          Recent:
        </span>
        {displayData.slice(-20).map((trade, index) => (
          <div
            key={index}
            className={`h-3 w-3 flex-shrink-0 rounded-sm ${
              trade.status === "win" ? "bg-emerald-400" : "bg-red-400"
            }`}
            title={`${trade.symbol} - ${trade.status} (${trade.pnl_usd >= 0 ? "+" : ""}$${trade.pnl_usd.toFixed(2)})`}
          />
        ))}
      </div>
    </div>
  );
}

// Memoize to prevent unnecessary re-renders
export default React.memo(TradeSequenceChart);
