"use client";

import { useState, useEffect } from "react";
import TradeSummaryChart from "../components/TradeSummaryChart";
import BalanceDisplay from "../components/BalanceDisplay";
import WinLossStreakChart from "../components/WinLossStreakChart";
import TradeSequenceChart from "../components/TradeSequenceChart";
import SessionWinRateChart from "../components/SessionWinRateChart";
import EntryTypeWinRateChart from "../components/EntryTypeWinRateChart";
import CHOCHSwingPointAnalytics from "../components/CHOCHSwingPointAnalytics";
import {
  getSummaryData,
  getEntryTypeStats,
  getTradeSequenceData,
  getStreakData,
  getSessionData,
  getTradesData,
  syncTrades as apiSyncTrades,
} from "../lib/api";

// Cache for API responses to improve performance
const CACHE_DURATION = 2 * 60 * 1000; // 2 minutes
const cache = new Map<string, { data: any; timestamp: number }>();

const getCachedData = (key: string) => {
  const cached = cache.get(key);
  if (cached && Date.now() - cached.timestamp < CACHE_DURATION) {
    return cached.data;
  }
  cache.delete(key);
  return null;
};

const setCachedData = (key: string, data: any) => {
  cache.set(key, { data, timestamp: Date.now() });
};

interface TradeRecord {
  _id: string;
  timestamp: string;
  symbol?: string;
  direction?: string;
  pattern_type?: string; // "swing_point" | "displacement" | "breakout_candle" | "choch"
  entry_price?: number;
  stop_loss_price?: number;
  take_profit_price?: number;
  sl_price?: number; // MongoDB field name
  tp_price?: number; // MongoDB field name
  quantity?: number;
  trade_value_usdt?: number;
  position_status?: string;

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

interface SyncResult {
  success: boolean;
  message?: string;
  result?: {
    synced: number;
    wins: number;
    losses: number;
  };
}

export default function AnalyticsPage() {
  // ⚡ OPTIMIZED: Each chart gets its own pre-aggregated data from backend
  const [summaryData, setSummaryData] = useState<any>(null);
  const [entryTypeData, setEntryTypeData] = useState<any[]>([]);
  const [sequenceData, setSequenceData] = useState<any>(null);
  const [streakData, setStreakData] = useState<any[]>([]);
  const [sessionData, setSessionData] = useState<any[]>([]);
  const [chochTrades, setChochTrades] = useState<TradeRecord[]>([]);

  const [loading, setLoading] = useState(true);
  const [syncing, setSyncing] = useState(false);
  const [syncMessage, setSyncMessage] = useState<string | null>(null);
  const [componentsReady, setComponentsReady] = useState({
    summary: false,
    sequence: false,
    entries: false,
    streaks: false,
    sessions: false,
    choch: false,
  });

  useEffect(() => {
    fetchAnalyticsData();
  }, []);

  const syncTrades = async (): Promise<SyncResult | null> => {
    try {
      setSyncing(true);
      setSyncMessage("Syncing trades from CoinDCX...");

      const data: SyncResult = await apiSyncTrades();
      if (data.success && data.result && data.result.synced > 0) {
        setSyncMessage(
          `Synced ${data.result.synced} trades (${data.result.wins} wins, ${data.result.losses} losses)`
        );
      } else {
        setSyncMessage(null);
      }
      return data;
    } catch (error) {
      console.error("Error syncing trades:", error);
      setSyncMessage(null);
      return null;
    } finally {
      setSyncing(false);
    }
  };

  const fetchAnalyticsData = async () => {
    try {
      setLoading(true);

      // Check cache first
      const cachedSummary = getCachedData("summary");
      const cachedEntries = getCachedData("entries");
      const cachedSequence = getCachedData("sequence");
      const cachedStreaks = getCachedData("streaks");
      const cachedSessions = getCachedData("sessions");
      const cachedChoch = getCachedData("choch");

      if (
        cachedSummary &&
        cachedEntries &&
        cachedSequence &&
        cachedStreaks &&
        cachedSessions &&
        cachedChoch
      ) {
        setSummaryData(cachedSummary);
        setEntryTypeData(cachedEntries);
        setSequenceData(cachedSequence);
        setStreakData(cachedStreaks);
        setSessionData(cachedSessions);
        setChochTrades(cachedChoch);

        setComponentsReady({
          summary: true,
          sequence: true,
          entries: true,
          streaks: true,
          sessions: true,
          choch: true,
        });
        setLoading(false);
        return;
      }

      // Fetch optimized data from backend using MongoDB aggregation
      console.log("🚀 Fetching optimized chart data from backend...");
      console.log("Backend API URL:", process.env.NEXT_PUBLIC_BACKEND_API_URL);

      // Parallel requests for all chart data
      const [
        summary,
        entryTypes,
        sequence,
        streaks,
        sessions,
        chochTradesData,
      ] = await Promise.all([
        getSummaryData(),
        getEntryTypeStats(),
        getTradeSequenceData(),
        getStreakData(),
        getSessionData(),
        getTradesData({ pattern_type: "choch", limit: 1000 }), // Get CHOCH trades for swing point analysis
      ]);

      console.log("✅ Fetched data:", {
        summaryCount: summary?.total_trades,
        entryTypesCount: entryTypes?.length,
        sequenceDataExists: !!sequence,
        streakDataCount: streaks?.length,
        sessionDataCount: sessions?.length,
        chochTradesCount: chochTradesData?.trades?.length,
      });

      // Update state with backend aggregated data
      setSummaryData(summary);
      setEntryTypeData(entryTypes);
      setSequenceData(sequence);
      setStreakData(streaks); // Backend aggregated daily data
      setSessionData(sessions); // Backend aggregated hourly data
      setChochTrades(chochTradesData?.trades || []); // CHOCH trades for swing point analysis

      // Cache the results
      setCachedData("summary", summary);
      setCachedData("entries", entryTypes);
      setCachedData("sequence", sequence);
      setCachedData("streaks", streaks);
      setCachedData("sessions", sessions);
      setCachedData("choch", chochTradesData?.trades || []);

      // Mark components as ready gradually
      setTimeout(
        () => setComponentsReady(prev => ({ ...prev, summary: true })),
        50
      );
      setTimeout(
        () => setComponentsReady(prev => ({ ...prev, sequence: true })),
        100
      );
      setTimeout(
        () => setComponentsReady(prev => ({ ...prev, entries: true })),
        150
      );
      setTimeout(
        () => setComponentsReady(prev => ({ ...prev, streaks: true })),
        200
      );
      setTimeout(
        () => setComponentsReady(prev => ({ ...prev, sessions: true })),
        250
      );
      setTimeout(
        () => setComponentsReady(prev => ({ ...prev, choch: true })),
        300
      );
    } catch (error) {
      console.error("Error fetching analytics data:", error);
    } finally {
      setLoading(false);
    }
  };

  const syncAndFetchData = async () => {
    try {
      setLoading(true);
      // Clear cache when syncing new data
      cache.clear();
      // First sync trades from CoinDCX
      await syncTrades();
      // Then fetch updated analytics data
      await fetchAnalyticsData();
    } finally {
      setLoading(false);
    }
  };

  const analytics = {
    totalTrades: summaryData?.total_trades || 0,
    wins: summaryData?.wins || 0,
    losses: summaryData?.losses || 0,
    openPositions: summaryData?.open_trades || 0,
  };

  if (loading) {
    return (
      <div className="min-h-screen bg-slate-950">
        <div className="w-full px-6 py-6">
          <div className="flex min-h-[400px] items-center justify-center">
            <div className="flex flex-col items-center gap-4">
              <div className="h-12 w-12 animate-spin rounded-full border-4 border-blue-500/30 border-t-blue-500"></div>
              <span className="text-slate-400">Loading analytics...</span>
            </div>
          </div>
        </div>
      </div>
    );
  }

  const handleManualSync = async () => {
    // Reset component ready states during manual sync
    setComponentsReady({
      summary: false,
      sequence: false,
      entries: false,
      streaks: false,
      sessions: false,
      choch: false,
    });
    await syncAndFetchData();
  };

  // Component loading skeleton
  const ChartSkeleton = ({ height = "h-64" }: { height?: string }) => (
    <div
      className={`rounded-xl border border-slate-700/50 bg-slate-800/50 p-6 ${height}`}
    >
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

  return (
    <div className="min-h-screen bg-slate-950">
      {/* Gradient background effect */}
      <div className="pointer-events-none fixed inset-0 bg-gradient-to-br from-blue-600/5 via-transparent to-purple-600/5" />

      <div className="relative w-full px-6 py-6">
        {/* Header */}
        <div className="mb-8 flex items-center justify-between">
          <div>
            <h1 className="mb-2 bg-gradient-to-r from-white to-slate-400 bg-clip-text text-3xl font-bold text-transparent">
              Trading Analytics
            </h1>
            <p className="text-slate-500">
              Performance overview and balance summary
            </p>
          </div>
          <div className="flex items-center gap-4">
            {syncMessage && (
              <span className="rounded-xl border border-emerald-500/20 bg-emerald-500/10 px-4 py-2 text-sm text-emerald-400">
                {syncMessage}
              </span>
            )}
            <button
              onClick={handleManualSync}
              disabled={syncing || loading}
              className={`flex items-center gap-2 rounded-xl px-5 py-2.5 font-medium transition-all duration-200 ${
                syncing || loading
                  ? "cursor-not-allowed bg-slate-800 text-slate-500"
                  : "cursor-pointer bg-gradient-to-r from-blue-600 to-purple-600 text-white hover:shadow-lg hover:shadow-blue-500/25"
              }`}
            >
              {syncing ? (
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
                  Syncing...
                </>
              ) : (
                <>
                  <svg
                    className="h-4 w-4"
                    fill="none"
                    viewBox="0 0 24 24"
                    stroke="currentColor"
                  >
                    <path
                      strokeLinecap="round"
                      strokeLinejoin="round"
                      strokeWidth={2}
                      d="M4 4v5h.582m15.356 2A8.001 8.001 0 004.582 9m0 0H9m11 11v-5h-.581m0 0a8.003 8.003 0 01-15.357-2m15.357 2H15"
                    />
                  </svg>
                  Sync from CoinDCX
                </>
              )}
            </button>
          </div>
        </div>

        {/* Trade Sequence Chart - Individual trades as bars (TOP) */}
        <div className="mb-6">
          {componentsReady.sequence ? (
            <TradeSequenceChart trades={sequenceData?.trades || []} />
          ) : (
            <ChartSkeleton height="h-80" />
          )}
        </div>

        {/* Entry Type Win Rates - Full Width */}
        <div className="mb-6">
          {componentsReady.entries ? (
            <EntryTypeWinRateChart trades={entryTypeData || []} />
          ) : (
            <ChartSkeleton height="h-96" />
          )}
        </div>

        {/* CHOCH Swing Point Analytics - Full Width */}
        <div className="mb-6">
          {componentsReady.choch ? (
            <CHOCHSwingPointAnalytics trades={chochTrades} />
          ) : (
            <ChartSkeleton height="h-96" />
          )}
        </div>

        {/* Analytics Content */}
        <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
          {componentsReady.summary ? (
            <TradeSummaryChart
              totalTrades={analytics.totalTrades}
              wins={analytics.wins}
              losses={analytics.losses}
              openPositions={analytics.openPositions}
            />
          ) : (
            <ChartSkeleton />
          )}
          <BalanceDisplay />
        </div>

        {/* Win/Loss by Day Chart - Full Width */}
        <div className="mt-6">
          {componentsReady.streaks ? (
            <WinLossStreakChart trades={streakData || []} />
          ) : (
            <ChartSkeleton height="h-80" />
          )}
        </div>

        {/* Win Rate by Trading Session (Asia / London / NY UTC) - Full Width */}
        <div className="mt-6">
          {componentsReady.sessions ? (
            <SessionWinRateChart trades={sessionData || []} />
          ) : (
            <ChartSkeleton height="h-80" />
          )}
        </div>
      </div>
    </div>
  );
}
