'use client';

import { useState, useEffect, useMemo } from 'react';
import { getTrades, getTradesData, TradeRecord as APITradeRecord, PaginationInfo as APIPaginationInfo, TradesResponse } from '../lib/api';

interface TradeRecord extends APITradeRecord {
  sl_price?: number;  // MongoDB field name for backward compatibility
  tp_price?: number;  // MongoDB field name for backward compatibility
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

interface ApiResponse {
  trades: TradeRecord[];
  pagination: PaginationInfo;
}

export default function TradeDashboard() {
  // ⚡ PERFORMANCE OPTIMIZED: Now uses efficient backend API with server-side filtering/pagination
  // Instead of fetching 200+ trades and processing client-side, we use MongoDB aggregation
  const [allTrades, setAllTrades] = useState<TradeRecord[]>([]);
  const [trades, setTrades] = useState<TradeRecord[]>([]);
  const [pagination, setPagination] = useState<PaginationInfo | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const [deleteModal, setDeleteModal] = useState<{ isOpen: boolean; tradeId: string | null; symbol: string }>({
    isOpen: false,
    tradeId: null,
    symbol: '',
  });
  const [deleting, setDeleting] = useState(false);

  const [toast, setToast] = useState<{ show: boolean; message: string; type: 'success' | 'error' }>({
    show: false,
    message: '',
    type: 'success',
  });

  const [filters, setFilters] = useState({
    symbol: '',
    direction: '',
    status: '',
    marketStructure: '',
    orderId: '',
    positionStatus: '',
    patternType: '',
    comment: '',
  });

  const [currentPage, setCurrentPage] = useState(1);
  const [limit] = useState(10);

  const showToast = (message: string, type: 'success' | 'error') => {
    setToast({ show: true, message, type });
    setTimeout(() => setToast({ show: false, message: '', type: 'success' }), 3000);
  };

  // Fetch trades using optimized backend API
  const fetchTrades = async (page: number = currentPage) => {
    setLoading(true);
    setError(null);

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
      setTrades(tradesArray);
      
      // Calculate pagination based on backend response
      const totalPages = Math.ceil(response.total / limit);
      setPagination({
        currentPage: page,
        totalPages,
        totalCount: response.total,
        limit: limit,
        hasNextPage: page < totalPages,
        hasPrevPage: page > 1,
        nextPage: page < totalPages ? page + 1 : null,
        prevPage: page > 1 ? page - 1 : null,
      });
    } catch (err) {
      console.error('Failed to fetch trades:', err);
      setError(err instanceof Error ? err.message : 'Failed to fetch trades');
      // Reset to empty arrays on error to prevent null reference errors
      setAllTrades([]);
      setTrades([]);
    } finally {
      setLoading(false);
    }
  };

  // Server-side filtering eliminates need for complex client-side filtering
  const filteredTrades = useMemo(() => allTrades || [], [allTrades]);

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
      limit: limit,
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
    if (currentPage > 1) { // Avoid double fetch on initial load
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
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ status }),
      });

      if (!response.ok) {
        throw new Error('Failed to update trade status');
      }

      // Update both allTrades (for filtering) and any existing trades array
      setAllTrades(prevTrades =>
        prevTrades.map(trade =>
          trade._id === tradeId ? { ...trade, position_status: status } : trade
        )
      );
    } catch (err) {
      console.error('Error updating trade status:', err);
    }
  };

  const updateTradeComment = async (tradeId: string, comment: string) => {
    try {
      const response = await fetch(`/api/trades/${tradeId}/comment`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ comment }),
      });

      if (!response.ok) {
        throw new Error('Failed to update trade comment');
      }

      // Update allTrades array
      setAllTrades(prevTrades =>
        prevTrades.map(trade =>
          trade._id === tradeId ? { ...trade, comment: comment } : trade
        )
      );
    } catch (err) {
      console.error('Error updating trade comment:', err);
    }
  };

  const updateIdealRR = async (tradeId: string, idealRR: number | undefined) => {
    try {
      // Update allTrades array immediately for responsive UI
      setAllTrades(prevTrades =>
        prevTrades.map(trade =>
          trade._id === tradeId ? { ...trade, ideal_risk_reward_ratio: idealRR } : trade
        )
      );

      const response = await fetch(`/api/trades/${tradeId}/ideal-rr`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ ideal_risk_reward_ratio: idealRR }),
      });

      if (!response.ok) {
        throw new Error('Failed to update ideal R:R');
      }
    } catch (err) {
      console.error('Error updating ideal R:R:', err);
    }
  };

  const openDeleteModal = (tradeId: string, symbol: string) => {
    setDeleteModal({ isOpen: true, tradeId, symbol });
  };

  const closeDeleteModal = () => {
    setDeleteModal({ isOpen: false, tradeId: null, symbol: '' });
  };

  const confirmDelete = async () => {
    if (!deleteModal.tradeId) return;

    setDeleting(true);
    try {
      const response = await fetch(`/api/trades/${deleteModal.tradeId}`, {
        method: 'DELETE',
      });

      if (!response.ok) {
        throw new Error('Failed to delete trade');
      }

      setAllTrades(prevTrades => prevTrades.filter(trade => trade._id !== deleteModal.tradeId));

      showToast(`Trade ${deleteModal.symbol} deleted successfully`, 'success');
      closeDeleteModal();
    } catch (err) {
      console.error('Error deleting trade:', err);
      showToast('Failed to delete trade. Please try again.', 'error');
    } finally {
      setDeleting(false);
    }
  };

  const handlePageChange = (page: number) => {
    setCurrentPage(page);
  };

  const formatCurrency = (value: number) => {
    return new Intl.NumberFormat('en-US', {
      style: 'currency',
      currency: 'USD',
      minimumFractionDigits: 2,
      maximumFractionDigits: 6,
    }).format(value);
  };

  const formatDate = (timestamp: string) => {
    try {
      const date = new Date(timestamp);
      return date.toLocaleString('en-IN', {
        timeZone: 'Asia/Kolkata',
        day: 'numeric',
        month: 'short',
        year: 'numeric',
        hour: 'numeric',
        minute: '2-digit',
        second: '2-digit',
        hour12: true,
      });
    } catch {
      return timestamp;
    }
  };

  const getDirectionColor = (direction: string) => {
    switch (direction.toLowerCase()) {
      case 'long':
        return 'bg-emerald-500/20 text-emerald-400 border border-emerald-500/30';
      case 'short':
        return 'bg-red-500/20 text-red-400 border border-red-500/30';
      default:
        return 'bg-slate-700/50 text-slate-400 border border-slate-600/30';
    }
  };

  return (
    <div className="relative">
      {/* Toast Notification */}
      {toast.show && (
        <div className={`fixed top-20 right-6 z-50 flex items-center gap-3 px-5 py-4 rounded-xl shadow-2xl transition-all duration-300 backdrop-blur-xl ${
          toast.type === 'success' 
            ? 'bg-emerald-500/20 border border-emerald-500/30 text-emerald-400' 
            : 'bg-red-500/20 border border-red-500/30 text-red-400'
        }`}>
          {toast.type === 'success' ? (
            <svg className="w-5 h-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M5 13l4 4L19 7" />
            </svg>
          ) : (
            <svg className="w-5 h-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M6 18L18 6M6 6l12 12" />
            </svg>
          )}
          <span className="font-medium">{toast.message}</span>
        </div>
      )}

      {/* Delete Confirmation Modal */}
      {deleteModal.isOpen && (
        <div className="fixed inset-0 z-50 flex items-center justify-center">
          <div className="absolute inset-0 bg-black/60 backdrop-blur-sm" onClick={closeDeleteModal} />
          <div className="relative bg-slate-900 border border-slate-700/50 rounded-2xl shadow-2xl p-6 w-full max-w-md mx-4">
            <div className="flex items-center gap-4 mb-4">
              <div className="flex-shrink-0 w-12 h-12 rounded-xl bg-red-500/20 flex items-center justify-center">
                <svg className="w-6 h-6 text-red-400" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                  <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16" />
                </svg>
              </div>
              <div>
                <h3 className="text-lg font-semibold text-white">Delete Trade</h3>
                <p className="text-sm text-slate-400">This action cannot be undone</p>
              </div>
            </div>
            <p className="text-slate-300 mb-6">
              Are you sure you want to delete the trade for <span className="font-semibold text-white">{deleteModal.symbol}</span>?
            </p>
            <div className="flex gap-3 justify-end">
              <button
                onClick={closeDeleteModal}
                disabled={deleting}
                className="px-4 py-2.5 text-sm font-medium text-slate-300 bg-slate-800 hover:bg-slate-700 rounded-xl transition-colors cursor-pointer disabled:opacity-50"
              >
                Cancel
              </button>
              <button
                onClick={confirmDelete}
                disabled={deleting}
                className="px-4 py-2.5 text-sm font-medium text-white bg-red-600 hover:bg-red-500 rounded-xl transition-colors cursor-pointer disabled:opacity-50 flex items-center gap-2"
              >
                {deleting ? (
                  <>
                    <svg className="animate-spin h-4 w-4" viewBox="0 0 24 24">
                      <circle className="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" strokeWidth="4" fill="none" />
                      <path className="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z" />
                    </svg>
                    Deleting...
                  </>
                ) : (
                  'Delete'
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
          <div className="bg-slate-900/50 backdrop-blur-xl rounded-2xl border border-slate-800/50 overflow-hidden h-[calc(100vh-220px)] flex flex-col">
            <div className="px-6 py-4 border-b border-slate-800/50 flex-shrink-0">
              <h2 className="text-lg font-semibold text-white">Trades</h2>
            </div>

            {loading ? (
              <div className="flex items-center justify-center py-12">
                <div className="w-8 h-8 border-4 border-blue-500/30 border-t-blue-500 rounded-full animate-spin"></div>
              </div>
            ) : paginatedTrades.length === 0 ? (
              <div className="text-center py-12">
                <div className="text-slate-400 text-lg">No trades found</div>
                <div className="text-slate-500 text-sm mt-2">Try adjusting your filters</div>
              </div>
            ) : (
              <div className="flex-1 overflow-auto scrollbar-thin scrollbar-thumb-slate-700 scrollbar-track-slate-900">
                <table className="min-w-full divide-y divide-slate-800/50 table-fixed">
                  <thead className="bg-slate-800/30 sticky top-0">
                    <tr>
                      <th className="px-4 py-3 text-left text-xs font-medium text-slate-400 uppercase tracking-wider w-32">Order ID</th>
                      <th className="px-4 py-3 text-left text-xs font-medium text-slate-400 uppercase tracking-wider w-40">Symbol & Time</th>
                      <th className="px-4 py-3 text-left text-xs font-medium text-slate-400 uppercase tracking-wider w-20">Direction</th>
                      <th className="px-4 py-3 text-left text-xs font-medium text-slate-400 uppercase tracking-wider w-28">Pattern</th>
                      <th className="px-4 py-3 text-left text-xs font-medium text-slate-400 uppercase tracking-wider w-28">Entry Price</th>
                      <th className="px-4 py-3 text-left text-xs font-medium text-slate-400 uppercase tracking-wider w-28">POI Zone</th>
                      <th className="px-4 py-3 text-left text-xs font-medium text-slate-400 uppercase tracking-wider w-24">Actual R:R</th>
                      <th className="px-4 py-3 text-left text-xs font-medium text-slate-400 uppercase tracking-wider w-20">Ideal R:R</th>
                      <th className="px-4 py-3 text-left text-xs font-medium text-slate-400 uppercase tracking-wider w-24">Market</th>
                      <th className="px-4 py-3 text-left text-xs font-medium text-slate-400 uppercase tracking-wider w-20">Status</th>
                      <th className="px-4 py-3 text-left text-xs font-medium text-slate-400 uppercase tracking-wider min-w-[400px]">Comment</th>
                      <th className="px-4 py-3 text-center text-xs font-medium text-slate-400 uppercase tracking-wider w-16">Delete</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-800/30">
                    {paginatedTrades.map((trade) => (
                      <tr key={trade._id} className="hover:bg-slate-800/30 transition-colors duration-150">
                        <td className="px-4 py-4">
                          <div className="flex items-center space-x-2">
                            <span className="text-xs font-mono text-slate-400 truncate max-w-[100px]" title={trade.order_id}>
                              {trade.order_id ? `${trade.order_id.slice(0, 8)}...` : 'N/A'}
                            </span>
                            <button
                              onClick={() => navigator.clipboard.writeText(trade.order_id || '')}
                              className="text-slate-500 hover:text-slate-300 transition-colors cursor-pointer"
                              title="Copy Order ID"
                            >
                              <svg className="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                                <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M8 16H6a2 2 0 01-2-2V6a2 2 0 012-2h8a2 2 0 012 2v2m-6 12h8a2 2 0 002-2v-8a2 2 0 00-2-2h-8a2 2 0 00-2 2v8a2 2 0 002 2z" />
                              </svg>
                            </button>
                          </div>
                        </td>
                        <td className="px-4 py-4">
                          <div className="flex flex-col">
                            <div className="text-sm font-medium text-white">{trade.symbol}</div>
                            <div className="text-xs text-slate-500">{formatDate(trade.timestamp)}</div>
                          </div>
                        </td>
                        <td className="px-4 py-4">
                          <span className={`inline-flex px-2.5 py-1 text-xs font-semibold rounded-lg ${getDirectionColor(trade.direction)}`}>
                            {trade.direction.toUpperCase()}
                          </span>
                        </td>
                        <td className="px-4 py-4">
                          {trade.pattern_type ? (
                            <span className={`inline-flex px-2.5 py-1 text-xs font-semibold rounded-lg ${
                              trade.pattern_type === 'swing_point'
                                ? 'bg-purple-500/20 text-purple-400 border border-purple-500/30'
                                : trade.pattern_type === 'displacement'
                                  ? 'bg-orange-500/20 text-orange-400 border border-orange-500/30'
                                  : trade.pattern_type === 'breakout_candle'
                                    ? 'bg-red-500/20 text-red-400 border border-red-500/30'
                                    : trade.pattern_type === 'fvg'
                                      ? 'bg-emerald-500/20 text-emerald-400 border border-emerald-500/30'
                                      : trade.pattern_type === 'touch_and_go'
                                        ? 'bg-cyan-500/20 text-cyan-400 border border-cyan-500/30'
                                        : trade.pattern_type === 'order_block'
                                          ? 'bg-indigo-500/20 text-indigo-400 border border-indigo-500/30'
                                          : trade.pattern_type === 'choch'
                                            ? 'bg-yellow-500/20 text-yellow-400 border border-yellow-500/30'
                                            : 'bg-blue-500/20 text-blue-400 border border-blue-500/30'
                            }`}>
                              {trade.pattern_type === 'swing_point' ? 'Swing Point'
                                : trade.pattern_type === 'displacement' ? 'Displacement'
                                : trade.pattern_type === 'breakout_candle' ? 'Breakout'
                                : trade.pattern_type === 'fvg' ? 'FVG'
                                : trade.pattern_type === 'touch_and_go' ? 'Touch & Go'
                                : trade.pattern_type === 'order_block' ? 'Order Block'
                                : trade.pattern_type === 'choch' ? 'CHOCH'
                                : trade.pattern_type.split('_').map(word => 
                                    word.charAt(0).toUpperCase() + word.slice(1)
                                  ).join(' ')}
                            </span>
                          ) : (
                            <span className="text-xs text-slate-500">N/A</span>
                          )}
                        </td>
                        <td className="px-4 py-4">
                          <div className="text-sm font-medium text-white">
                            {trade.entry_price ? formatCurrency(trade.entry_price) : 'N/A'}
                          </div>
                          <div className="text-xs text-slate-500">
                            Order: {trade.order_type ? trade.order_type.toUpperCase() : 'N/A'}
                          </div>
                          <div className="text-xs text-slate-500">
                            SL: {(trade.stop_loss_price ?? trade.sl_price) != null ? formatCurrency(trade.stop_loss_price ?? trade.sl_price ?? 0) : 'N/A'}
                          </div>
                          <div className="text-xs text-slate-500">
                            TP: {(trade.take_profit_price ?? trade.tp_price) != null ? formatCurrency(trade.take_profit_price ?? trade.tp_price ?? 0) : 'N/A'}
                          </div>
                          {trade.pattern_sl_price != null && (
                            <div className="text-xs text-slate-600 mt-0.5">
                              Pattern SL: {formatCurrency(trade.pattern_sl_price)}
                            </div>
                          )}
                        </td>
                        <td className="px-4 py-4">
                          <div className="text-xs text-slate-400">
                            {trade.poi_zone ? (
                              <div className="space-y-1">
                                <div className="font-medium capitalize text-slate-300">{trade.poi_zone.type || 'Unknown'}</div>
                                <div>{formatCurrency(trade.poi_zone.low)} - {formatCurrency(trade.poi_zone.high)}</div>
                                <div className="text-slate-500">
                                  Conf: {(trade.poi_zone.confidence * 100).toFixed(1)}% | Size: {trade.poi_zone.size_percent?.toFixed(2)}%
                                </div>
                              </div>
                            ) : 'N/A'}
                          </div>
                        </td>
                        <td className="px-4 py-4">
                          <div className="text-sm font-medium text-white">
                            {trade.risk_reward_ratio != null ? (
                              <div className="space-y-1">
                                <div>{trade.risk_reward_ratio.toFixed(2)}</div>
                                <div className="text-xs text-slate-500">
                                  TP: + {trade.tp_distance != null && trade.entry_price 
                                    ? `${((trade.tp_distance / trade.entry_price) * 100).toFixed(2)}%` 
                                    : 'N/A'}
                                </div>
                                <div className="text-xs text-slate-500">
                                  SL: - {trade.sl_distance != null && trade.entry_price 
                                    ? `${((trade.sl_distance / trade.entry_price) * 100).toFixed(2)}%` 
                                    : 'N/A'}
                                </div>
                                {(trade.tp_multiplier_used != null || trade.tp_multiplier_source) && (
                                  <div className="text-xs text-slate-500">
                                    Mult: {trade.tp_multiplier_used ?? '—'} ({trade.tp_multiplier_source ?? 'fixed'})
                                  </div>
                                )}
                              </div>
                            ) : 'N/A'}
                          </div>
                        </td>
                        <td className="px-4 py-4">
                          <input
                            type="number"
                            step="0.01"
                            value={trade.ideal_risk_reward_ratio || ''}
                            onChange={(e) => {
                              const value = e.target.value;
                              const numValue = value === '' ? undefined : parseFloat(value);
                              if (numValue === undefined || (!isNaN(numValue) && numValue >= 0)) {
                                updateIdealRR(trade._id, numValue);
                              }
                            }}
                            placeholder="2.0"
                            className="w-16 px-2 py-1.5 text-xs bg-slate-800/50 border border-slate-700/50 rounded-lg text-white placeholder-slate-500 focus:outline-none focus:ring-2 focus:ring-blue-500/50 focus:border-blue-500/50"
                          />
                        </td>
                        <td className="px-4 py-4">
                          {(() => {
                            let displayText = 'Unknown';
                            let isRanged = false;

                            if (trade.market_structure === 'futures' || trade.market_structure === 'unknown') {
                              displayText = 'Unknown';
                            } else if (trade.market_structure === 'range' || trade.market_structure === 'ranged' ||
                                      trade.trend_direction === 'ranged' || trade.trend_direction === 'range') {
                              displayText = 'Ranged';
                              isRanged = true;
                            } else if (trade.market_structure === 'bullish' || trade.trend_direction === 'bullish') {
                              displayText = 'Bullish';
                            } else if (trade.market_structure === 'bearish' || trade.trend_direction === 'bearish') {
                              displayText = 'Bearish';
                            } else {
                              displayText = (trade.market_structure || trade.trend_direction || 'Unknown');
                              isRanged = displayText.toLowerCase() === 'ranged' || displayText.toLowerCase() === 'range';
                            }

                            let colorClass = 'bg-slate-700/50 text-slate-400 border border-slate-600/30';
                            if (displayText === 'Bullish') {
                              colorClass = 'bg-emerald-500/20 text-emerald-400 border border-emerald-500/30';
                            } else if (displayText === 'Bearish') {
                              colorClass = 'bg-red-500/20 text-red-400 border border-red-500/30';
                            } else if (displayText === 'Ranged' || isRanged) {
                              colorClass = 'bg-blue-500/20 text-blue-400 border border-blue-500/30';
                            }

                            return (
                              <span className={`inline-flex px-2.5 py-1 text-xs font-semibold rounded-lg capitalize ${colorClass}`}>
                                {displayText}
                              </span>
                            );
                          })()}
                        </td>
                        <td className="px-4 py-4">
                          <select
                            value={trade.position_status || 'open'}
                            onChange={(e) => updateTradeStatus(trade._id, e.target.value)}
                            className={`text-xs px-3 py-1.5 rounded-lg font-semibold cursor-pointer transition-colors focus:outline-none focus:ring-2 focus:ring-offset-2 focus:ring-offset-slate-900 ${
                              trade.position_status === 'win'
                                ? 'bg-emerald-500/20 text-emerald-400 border border-emerald-500/30 focus:ring-emerald-500'
                                : trade.position_status === 'loss'
                                ? 'bg-red-500/20 text-red-400 border border-red-500/30 focus:ring-red-500'
                                : 'bg-amber-500/20 text-amber-400 border border-amber-500/30 focus:ring-amber-500'
                            }`}
                          >
                            <option value="open">Open</option>
                            <option value="win">Win</option>
                            <option value="loss">Loss</option>
                          </select>
                        </td>
                        <td className="px-4 py-4">
                          <div className="relative group">
                            <textarea
                              value={trade.comment || ''}
                              onChange={(e) => updateTradeComment(trade._id, e.target.value)}
                              placeholder="Add notes..."
                              className="w-full min-h-[100px] text-sm px-4 py-3 bg-slate-800/50 border border-slate-700/50 rounded-xl 
                                hover:border-slate-600 hover:bg-slate-800
                                focus:outline-none focus:ring-2 focus:ring-blue-500/30 focus:border-blue-500/50 focus:bg-slate-800
                                resize-y leading-relaxed placeholder-slate-500 text-slate-200
                                transition-all duration-200"
                              rows={4}
                            />
                            <div className="absolute bottom-2 right-2 opacity-0 group-hover:opacity-100 transition-opacity">
                              <span className="text-xs text-slate-500">
                                {(trade.comment || '').length > 0 ? `${(trade.comment || '').length} chars` : ''}
                              </span>
                            </div>
                          </div>
                        </td>
                        <td className="px-4 py-4 text-center">
                          <button
                            onClick={() => openDeleteModal(trade._id, trade.symbol)}
                            className="p-2 text-slate-500 hover:text-red-400 hover:bg-red-500/10 rounded-lg transition-colors cursor-pointer"
                            title="Delete trade"
                          >
                            <svg className="w-5 h-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                              <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16" />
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
              <div className="px-6 py-4 border-t border-slate-800/50 flex-shrink-0">
                <div className="flex items-center justify-between">
                  <div className="text-sm text-slate-400">
                    Showing {((clientPagination.currentPage - 1) * clientPagination.limit) + 1} to{' '}
                    {Math.min(clientPagination.currentPage * clientPagination.limit, clientPagination.totalCount)} of{' '}
                    {clientPagination.totalCount} results
                  </div>
                  <div className="flex items-center space-x-2">
                    <button
                      onClick={() => handlePageChange(clientPagination.currentPage - 1)}
                      disabled={!clientPagination.hasPrevPage}
                      className="px-3 py-2 text-sm font-medium text-slate-400 bg-slate-800/50 border border-slate-700/50 rounded-lg hover:bg-slate-700/50 disabled:opacity-50 disabled:cursor-not-allowed cursor-pointer transition-colors"
                    >
                      Previous
                    </button>
                    <div className="flex space-x-1">
                      {Array.from({ length: Math.min(5, clientPagination.totalPages) }, (_, i) => {
                        const pageNum = Math.max(1, Math.min(clientPagination.totalPages - 4, clientPagination.currentPage - 2)) + i;
                        if (pageNum > clientPagination.totalPages) return null;
                        return (
                          <button
                            key={pageNum}
                            onClick={() => handlePageChange(pageNum)}
                            className={`px-3 py-2 text-sm font-medium rounded-lg cursor-pointer transition-colors ${
                              pageNum === clientPagination.currentPage
                                ? 'text-blue-400 bg-blue-500/20 border border-blue-500/30'
                                : 'text-slate-400 bg-slate-800/50 border border-slate-700/50 hover:bg-slate-700/50'
                            }`}
                          >
                            {pageNum}
                          </button>
                        );
                      })}
                    </div>
                    <button
                      onClick={() => handlePageChange(clientPagination.currentPage + 1)}
                      disabled={!clientPagination.hasNextPage}
                      className="px-3 py-2 text-sm font-medium text-slate-400 bg-slate-800/50 border border-slate-700/50 rounded-lg hover:bg-slate-700/50 disabled:opacity-50 disabled:cursor-not-allowed cursor-pointer transition-colors"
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
          <div className="bg-slate-900/50 backdrop-blur-xl rounded-2xl border border-slate-800/50 p-6 sticky top-24 h-[calc(100vh-220px)] overflow-y-auto scrollbar-thin scrollbar-thumb-slate-700 scrollbar-track-transparent">
            <h2 className="text-lg font-semibold text-white mb-6">Filters</h2>
            <div className="space-y-5">
              <div>
                <label className="block text-sm font-medium text-slate-400 mb-2">Symbol</label>
                <input
                  type="text"
                  value={filters.symbol}
                  onChange={(e) => handleFilterChange('symbol', e.target.value)}
                  placeholder="e.g., BTCUSDT"
                  className="w-full px-4 py-2.5 bg-slate-800/50 border border-slate-700/50 rounded-xl text-white placeholder-slate-500 focus:outline-none focus:ring-2 focus:ring-blue-500/50 focus:border-blue-500/50"
                />
              </div>
              <div>
                <label className="block text-sm font-medium text-slate-400 mb-2">Direction</label>
                <select
                  value={filters.direction}
                  onChange={(e) => handleFilterChange('direction', e.target.value)}
                  className="w-full px-4 py-2.5 bg-slate-800/50 border border-slate-700/50 rounded-xl text-white focus:outline-none focus:ring-2 focus:ring-blue-500/50 focus:border-blue-500/50"
                >
                  <option value="">All</option>
                  <option value="long">Long</option>
                  <option value="short">Short</option>
                </select>
              </div>
              <div>
                <label className="block text-sm font-medium text-slate-400 mb-2">Status</label>
                <select
                  value={filters.status}
                  onChange={(e) => handleFilterChange('status', e.target.value)}
                  className="w-full px-4 py-2.5 bg-slate-800/50 border border-slate-700/50 rounded-xl text-white focus:outline-none focus:ring-2 focus:ring-blue-500/50 focus:border-blue-500/50"
                >
                  <option value="">All</option>
                  <option value="executed">Executed</option>
                  <option value="pending">Pending</option>
                  <option value="cancelled">Cancelled</option>
                </select>
              </div>
              <div>
                <label className="block text-sm font-medium text-slate-400 mb-2">Order ID</label>
                <input
                  type="text"
                  value={filters.orderId}
                  onChange={(e) => handleFilterChange('orderId', e.target.value)}
                  placeholder="e.g., c87ca633..."
                  className="w-full px-4 py-2.5 bg-slate-800/50 border border-slate-700/50 rounded-xl text-white placeholder-slate-500 focus:outline-none focus:ring-2 focus:ring-blue-500/50 focus:border-blue-500/50"
                />
              </div>
              <div>
                <label className="block text-sm font-medium text-slate-400 mb-2">Market Structure</label>
                <select
                  value={filters.marketStructure}
                  onChange={(e) => handleFilterChange('marketStructure', e.target.value)}
                  className="w-full px-4 py-2.5 bg-slate-800/50 border border-slate-700/50 rounded-xl text-white focus:outline-none focus:ring-2 focus:ring-blue-500/50 focus:border-blue-500/50"
                >
                  <option value="">All</option>
                  <option value="bullish">Bullish</option>
                  <option value="bearish">Bearish</option>
                  <option value="ranged">Ranged</option>
                </select>
              </div>
              <div>
                <label className="block text-sm font-medium text-slate-400 mb-2">Position Status</label>
                <select
                  value={filters.positionStatus}
                  onChange={(e) => handleFilterChange('positionStatus', e.target.value)}
                  className="w-full px-4 py-2.5 bg-slate-800/50 border border-slate-700/50 rounded-xl text-white focus:outline-none focus:ring-2 focus:ring-blue-500/50 focus:border-blue-500/50"
                >
                  <option value="">All</option>
                  <option value="open">Open</option>
                  <option value="win">Win</option>
                  <option value="loss">Loss</option>
                </select>
              </div>
              <div>
                <label className="block text-sm font-medium text-slate-400 mb-2">Pattern Type</label>
                <select
                  value={filters.patternType}
                  onChange={(e) => handleFilterChange('patternType', e.target.value)}
                  className="w-full px-4 py-2.5 bg-slate-800/50 border border-slate-700/50 rounded-xl text-white focus:outline-none focus:ring-2 focus:ring-blue-500/50 focus:border-blue-500/50"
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
                <label className="block text-sm font-medium text-slate-400 mb-2">Comment Search</label>
                <input
                  type="text"
                  value={filters.comment}
                  onChange={(e) => handleFilterChange('comment', e.target.value)}
                  placeholder="Search in comments..."
                  className="w-full px-4 py-2.5 bg-slate-800/50 border border-slate-700/50 rounded-xl text-white placeholder-slate-500 focus:outline-none focus:ring-2 focus:ring-blue-500/50 focus:border-blue-500/50"
                />
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
