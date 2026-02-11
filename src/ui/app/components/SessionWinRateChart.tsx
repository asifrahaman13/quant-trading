'use client';

import React from 'react';
import {
  BarChart,
  Bar,
  XAxis,
  YAxis,
  CartesianGrid,
  Tooltip,
  ResponsiveContainer,
  Cell,
} from 'recharts';

interface SessionHourData {
  _id: { hour: number };
  wins: number;
  losses: number;
  trades: number;
  win_rate: number;
}

interface SessionWinRateChartProps {
  trades: SessionHourData[];
}

const SESSIONS = [
  { id: 'asia', name: 'Asia', label: 'Asia', utcRange: '00:00–09:00 UTC', istRange: '5:30 am – 2:30 pm IST', emoji: '🌏', hourStart: 0, hourEnd: 9, color: '#60a5fa' },
  { id: 'london', name: 'London', label: 'London', utcRange: '07:00–16:00 UTC', istRange: '12:30 pm – 9:30 pm IST', emoji: '🇬🇧', hourStart: 7, hourEnd: 16, color: '#fbbf24' },
  { id: 'ny', name: 'NY', label: 'NY', utcRange: '12:00–21:00 UTC', istRange: '5:30 pm – 2:30 am IST', emoji: '🇺🇸', hourStart: 12, hourEnd: 21, color: '#34d399' },
  { id: 'others', name: 'Others (remaining times)', label: 'Others', utcRange: '21:00–01:00 UTC', istRange: '2:30 am – 5:30 am IST', emoji: '🕐', hourStart: 21, hourEnd: 1, color: '#94a3b8' },
] as const;

function inSession(hour: number, start: number, end: number): boolean {
  // Handle wrap-around sessions (like Others: 21:00-01:00)
  if (start > end) {
    return hour >= start || hour < end;
  }
  // Normal sessions (like Asia: 00:00-09:00)
  return hour >= start && hour < end;
}

function SessionWinRateChart({ trades }: SessionWinRateChartProps) {
  if (!trades || trades.length === 0) {
    return (
      <div className="bg-slate-900/50 backdrop-blur-xl rounded-2xl border border-slate-800/50 p-6">
        <h3 className="text-lg font-semibold text-white mb-4">Win Rate by Trading Session</h3>
        <div className="flex items-center justify-center h-48">
          <div className="text-center">
            <div className="text-slate-500 text-4xl mb-2">🕐</div>
            <div className="text-slate-400 text-sm">No session data to display</div>
          </div>
        </div>
      </div>
    );
  }

  // Backend provides hourly data: [{_id: {hour}, wins, losses, trades, win_rate}]
  // Map hourly data to sessions
  const sessionData = SESSIONS.map((session) => {
    let totalWins = 0;
    let totalLosses = 0;
    let totalTrades = 0;

    // Sum up the relevant hours for this session
    trades.forEach(hourData => {
      const hour = hourData._id.hour;
      if (inSession(hour, session.hourStart, session.hourEnd)) {
        totalWins += hourData.wins;
        totalLosses += hourData.losses;
        totalTrades += hourData.trades;
      }
    });

    const winRatePct = totalTrades > 0 ? Math.round((totalWins / totalTrades) * 1000) / 10 : 0;
    
    return {
      ...session,
      wins: totalWins,
      losses: totalLosses,
      total: totalTrades,
      winRatePct,
      displayLabel: `${session.emoji} ${session.label}`,
    };
  });

  const CustomTooltip = ({ active, payload }: { active?: boolean; payload?: Array<{ payload: typeof sessionData[0] }> }) => {
    if (!active || !payload?.length) return null;
    const d = payload[0].payload;
    return (
      <div className="bg-slate-800 border border-slate-700/50 rounded-xl shadow-xl p-4 min-w-[200px]">
        <p className="text-sm font-semibold text-white mb-1">
          {d.id === 'others' ? `${d.emoji} ${d.name}` : `${d.emoji} ${d.name} Session`}
        </p>
        <p className="text-xs font-medium text-slate-300 mb-0.5">{d.istRange}</p>
        <p className="text-xs text-slate-500 mb-3">({d.utcRange})</p>
        <div className="space-y-1.5 text-sm">
          <p>
            <span className="inline-block w-2.5 h-2.5 rounded-full bg-emerald-400 mr-2"></span>
            Wins: <span className="font-medium text-emerald-400">{d.wins}</span>
          </p>
          <p>
            <span className="inline-block w-2.5 h-2.5 rounded-full bg-red-400 mr-2"></span>
            Losses: <span className="font-medium text-red-400">{d.losses}</span>
          </p>
          <p className="text-slate-400">Total: {d.total}</p>
          <p className="pt-2 border-t border-slate-700 font-medium">
            Win rate: <span className="text-blue-400">{d.winRatePct}%</span>
          </p>
        </div>
      </div>
    );
  };

  if (!trades || trades.length === 0 || sessionData.every(s => s.total === 0)) {
    return (
      <div className="bg-slate-900/50 backdrop-blur-xl rounded-2xl border border-slate-800/50 p-6">
        <h3 className="text-lg font-semibold text-white mb-4">Win Rate by Trading Session (IST)</h3>
        <div className="flex items-center justify-center h-64">
          <div className="text-center">
            <div className="text-slate-500 text-4xl mb-2">🌐</div>
            <div className="text-slate-400 text-sm">No closed trades to display</div>
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className="bg-slate-900/50 backdrop-blur-xl rounded-2xl border border-slate-800/50 p-6">
      <div className="mb-4">
        <h3 className="text-lg font-semibold text-white">Win Rate by Trading Session</h3>
        <p className="text-xs text-slate-400 mt-1">
          Asia 5:30 am – 2:30 pm IST · London 12:30 pm – 9:30 pm IST · NY 5:30 pm – 2:30 am IST · Others 2:30 am – 5:30 am IST
        </p>
        <p className="text-xs text-slate-500 mt-0.5">
          (Times in Indian Standard Time. Trades are classified by UTC session.)
        </p>
      </div>

      <div className="h-64">
        <ResponsiveContainer width="100%" height="100%">
          <BarChart data={sessionData} margin={{ top: 28, right: 24, left: 24, bottom: 8 }}>
            <CartesianGrid strokeDasharray="3 3" stroke="#334155" />
            <XAxis
              type="category"
              dataKey="displayLabel"
              tick={{ fontSize: 11, fill: '#94a3b8' }}
              tickLine={false}
              axisLine={{ stroke: '#475569' }}
            />
            <YAxis
              type="number"
              domain={[0, 100]}
              tick={{ fontSize: 11, fill: '#94a3b8' }}
              tickLine={false}
              axisLine={{ stroke: '#475569' }}
              tickFormatter={(v) => `${v}%`}
            />
            <Tooltip content={<CustomTooltip />} cursor={{ fill: 'rgba(148, 163, 184, 0.1)' }} />
            <Bar
              dataKey="winRatePct"
              name="Win rate"
              radius={[6, 6, 0, 0]}
              maxBarSize={48}
              label={{ position: 'top', formatter: (v: unknown) => `${Number(v ?? 0)}%`, fontSize: 11, fill: '#e2e8f0' }}
            >
              {sessionData.map((entry) => (
                <Cell key={entry.id} fill={entry.color} />
              ))}
            </Bar>
          </BarChart>
        </ResponsiveContainer>
      </div>

      <div className="mt-4 flex flex-wrap gap-4 justify-center text-xs">
        {sessionData.map((s) => (
          <span key={s.id} title={s.istRange} className="cursor-help text-slate-400">
            <span className="font-medium text-slate-300">{s.emoji} {s.label}:</span> {s.winRatePct}% ({s.wins}W / {s.losses}L)
          </span>
        ))}
      </div>
      {sessionData.find((s) => s.id === 'others')?.total === 0 && (
        <p className="mt-3 text-xs text-slate-500 text-center">
          Others = 2:30–5:30 am IST. No trades in this window yet — that&apos;s normal (late night / early morning).
        </p>
      )}
    </div>
  );
}

// Memoize component for better performance
export default React.memo(SessionWinRateChart);
