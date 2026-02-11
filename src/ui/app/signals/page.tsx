'use client';

import { useState, useEffect } from 'react';
import { ToastContainer, useToast } from '../components/Toast';
import { formatPriceWithPrecision, formatPercentage } from '../utils/precision';

interface Signal {
  id: string;
  symbol: string;
  direction: string;
  pattern: string;
  entry_price: number;
  stop_loss: number;
  take_profit: number;
  zone_type: string;
  zone_low: number;
  zone_high: number;
  // SMC Structure Details (Order Block/FVG range used for entry calculation)
  structure_high?: number;
  structure_low?: number;
  structure_range?: number;
  market_structure: string;
  order_status: string;
  order_error?: string;
  order_id?: string;
  timestamp: string;
  created_at: string;
}

interface SignalsResponse {
  success: boolean;
  signals: Signal[];
  total: number;
  limit: number;
  offset: number;
}

export default function SignalsPage() {
  const [signals, setSignals] = useState<Signal[]>([]);
  const [loading, setLoading] = useState(true);
  const [total, setTotal] = useState(0);
  const [currentPage, setCurrentPage] = useState(1);
  const [filters, setFilters] = useState({
    symbol: '',
    direction: '',
    pattern: '',
    status: ''
  });
  const [showDeleteModal, setShowDeleteModal] = useState(false);
  const [deleteTarget, setDeleteTarget] = useState<{id: string, symbol: string} | null>(null);

  const { toasts, showSuccess, showError, showInfo, hideToast } = useToast();

  const pageSize = 50;

  const fetchSignals = async () => {
    setLoading(true);
    try {
      const params = new URLSearchParams({
        limit: pageSize.toString(),
        offset: ((currentPage - 1) * pageSize).toString(),
      });

      // Add filters
      if (filters.symbol) params.append('symbol', filters.symbol);
      if (filters.direction) params.append('direction', filters.direction);
      if (filters.pattern) params.append('pattern', filters.pattern);
      if (filters.status) params.append('status', filters.status);

      const response = await fetch(`/api/signals?${params}`);
      const result: SignalsResponse = await response.json();

      if (result.success) {
        setSignals(result.signals || []);
        setTotal(result.total || 0);
      } else {
        showError('Failed to fetch signals');
      }
    } catch (error) {
      console.error('Failed to fetch signals:', error);
      showError('Failed to fetch signals');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    fetchSignals();
  }, [currentPage]);

  const handleFilterChange = (field: string, value: string) => {
    setFilters(prev => ({ ...prev, [field]: value }));
  };

  const applyFilters = () => {
    setCurrentPage(1);
    fetchSignals();
  };

  const resetFilters = () => {
    setFilters({ symbol: '', direction: '', pattern: '', status: '' });
    setCurrentPage(1);
    fetchSignals();
  };

  const getStatusBadge = (status: string) => {
    const baseClasses = 'px-2 py-1 rounded text-xs font-medium';
    switch (status) {
      case 'placed':
        return `${baseClasses} bg-green-900 text-green-200`;
      case 'failed':
        return `${baseClasses} bg-red-900 text-red-200`;
      default:
        return `${baseClasses} bg-gray-700 text-gray-300`;
    }
  };

  const getDirectionBadge = (direction: string) => {
    const baseClasses = 'px-2 py-1 rounded text-xs font-medium';
    switch (direction) {
      case 'long':
        return `${baseClasses} bg-green-900 text-green-200`;
      case 'short':
        return `${baseClasses} bg-red-900 text-red-200`;
      default:
        return `${baseClasses} bg-gray-700 text-gray-300`;
    }
  };

  const formatPrice = (price: number, symbol?: string) => {
    if (symbol) {
      return formatPriceWithPrecision(price, symbol);
    }
    return price.toFixed(6);
  };

  const formatDateTime = (dateStr: string) => {
    return new Date(dateStr).toLocaleString();
  };

  const deleteSignal = async (signalId: string, symbol: string) => {
    try {
      const response = await fetch(`/api/signals/${signalId}`, {
        method: 'DELETE',
      });

      const result = await response.json();

      if (result.success) {
        showSuccess(`Signal for ${symbol} deleted successfully`);
        // Refresh the signals list
        fetchSignals();
        setShowDeleteModal(false);
        setDeleteTarget(null);
      } else {
        showError(result.message || 'Failed to delete signal');
      }
    } catch (error) {
      console.error('Failed to delete signal:', error);
      showError('Failed to delete signal');
    }
  };

  const handleDelete = (signalId: string, symbol: string) => {
    setDeleteTarget({id: signalId, symbol});
    setShowDeleteModal(true);
  };

  const confirmDelete = () => {
    if (deleteTarget) {
      deleteSignal(deleteTarget.id, deleteTarget.symbol);
    }
  };

  const cancelDelete = () => {
    setShowDeleteModal(false);
    setDeleteTarget(null);
  };

  const totalPages = Math.ceil(total / pageSize);

  return (
    <div className="min-h-screen bg-gray-900 text-white p-6">
      <ToastContainer toasts={toasts} onClose={hideToast} />
      
      <div className="max-w-7xl mx-auto">
        <div className="mb-6">
          <h1 className="text-3xl font-bold mb-4">📊 Trading Signals</h1>
          
          {/* Filters */}
          <div className="bg-gray-800 rounded-lg p-4 mb-6">
            <h2 className="text-lg font-semibold mb-3">Filters</h2>
            <div className="grid grid-cols-1 md:grid-cols-4 gap-4">
              <div>
                <label className="block text-sm font-medium mb-1">Symbol</label>
                <input
                  type="text"
                  value={filters.symbol}
                  onChange={(e) => handleFilterChange('symbol', e.target.value)}
                  placeholder="e.g., BTCUSDT"
                  className="w-full px-3 py-2 bg-gray-700 rounded text-white placeholder-gray-400"
                />
              </div>
              <div>
                <label className="block text-sm font-medium mb-1">Direction</label>
                <select
                  value={filters.direction}
                  onChange={(e) => handleFilterChange('direction', e.target.value)}
                  className="w-full px-3 py-2 bg-gray-700 rounded text-white"
                >
                  <option value="">All</option>
                  <option value="long">Long</option>
                  <option value="short">Short</option>
                </select>
              </div>
              <div>
                <label className="block text-sm font-medium mb-1">Pattern</label>
                <select
                  value={filters.pattern}
                  onChange={(e) => handleFilterChange('pattern', e.target.value)}
                  className="w-full px-3 py-2 bg-gray-700 rounded text-white"
                >
                  <option value="">All</option>
                  <option value="choch">CHOCH</option>
                  <option value="order_block">Order Block</option>
                  <option value="fvg">Fair Value Gap</option>
                  <option value="swing_point">Swing Point (Legacy)</option>
                  <option value="touch_and_go">Touch & Go (Legacy)</option>
                  <option value="breakout">Breakout (Legacy)</option>
                </select>
              </div>
              <div>
                <label className="block text-sm font-medium mb-1">Status</label>
                <select
                  value={filters.status}
                  onChange={(e) => handleFilterChange('status', e.target.value)}
                  className="w-full px-3 py-2 bg-gray-700 rounded text-white"
                >
                  <option value="">All</option>
                  <option value="placed">Placed</option>
                  <option value="failed">Failed</option>
                </select>
              </div>
            </div>
            <div className="flex gap-2 mt-4">
              <button
                onClick={applyFilters}
                className="px-4 py-2 bg-blue-600 hover:bg-blue-700 rounded text-white font-medium cursor-pointer transition-colors"
              >
                Apply Filters
              </button>
              <button
                onClick={resetFilters}
                className="px-4 py-2 bg-gray-600 hover:bg-gray-700 rounded text-white font-medium cursor-pointer transition-colors"
              >
                Reset
              </button>
            </div>
          </div>

          {/* Stats */}
          <div className="grid grid-cols-1 md:grid-cols-3 gap-4 mb-6">
            <div className="bg-gray-800 rounded-lg p-4">
              <div className="text-2xl font-bold text-blue-400">{total}</div>
              <div className="text-sm text-gray-400">Total Signals</div>
            </div>
            <div className="bg-gray-800 rounded-lg p-4">
              <div className="text-2xl font-bold text-green-400">
                {signals.filter(s => s.order_status === 'placed').length}
              </div>
              <div className="text-sm text-gray-400">Orders Placed</div>
            </div>
            <div className="bg-gray-800 rounded-lg p-4">
              <div className="text-2xl font-bold text-red-400">
                {signals.filter(s => s.order_status === 'failed').length}
              </div>
              <div className="text-sm text-gray-400">Orders Failed</div>
            </div>
          </div>
        </div>

        {/* Signals Table */}
        <div className="bg-gray-800 rounded-lg overflow-hidden">
          {loading ? (
            <div className="p-8 text-center">
              <div className="animate-spin w-8 h-8 border-2 border-blue-500 border-t-transparent rounded-full mx-auto mb-4"></div>
              <p>Loading signals...</p>
            </div>
          ) : signals.length === 0 ? (
            <div className="p-8 text-center text-gray-400">
              No signals found
            </div>
          ) : (
            <>
              <div className="overflow-x-auto">
                <table className="w-full">
                  <thead className="bg-gray-700">
                    <tr>
                      <th className="px-4 py-3 text-left text-xs font-medium text-gray-300 uppercase">Symbol</th>
                      <th className="px-4 py-3 text-left text-xs font-medium text-gray-300 uppercase">Direction</th>
                      <th className="px-4 py-3 text-left text-xs font-medium text-gray-300 uppercase">Pattern</th>
                      <th className="px-4 py-3 text-left text-xs font-medium text-gray-300 uppercase">Entry</th>
                      <th className="px-4 py-3 text-left text-xs font-medium text-gray-300 uppercase">Structure</th>
                      <th className="px-4 py-3 text-left text-xs font-medium text-gray-300 uppercase">SL</th>
                      <th className="px-4 py-3 text-left text-xs font-medium text-gray-300 uppercase">TP</th>
                      <th className="px-4 py-3 text-left text-xs font-medium text-gray-300 uppercase">Zone</th>
                      <th className="px-4 py-3 text-left text-xs font-medium text-gray-300 uppercase">Status</th>
                      <th className="px-4 py-3 text-left text-xs font-medium text-gray-300 uppercase">Time</th>
                      <th className="px-4 py-3 text-left text-xs font-medium text-gray-300 uppercase">Actions</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-gray-700">
                    {signals.map((signal, index) => (
                      <tr key={signal.id || index} className="hover:bg-gray-750">
                        <td className="px-4 py-3 font-medium text-white">{signal.symbol}</td>
                        <td className="px-4 py-3">
                          <span className={getDirectionBadge(signal.direction)}>
                            {signal.direction.toUpperCase()}
                          </span>
                        </td>
                        <td className="px-4 py-3 text-sm text-gray-300">
                          {signal.pattern.replace('_', ' ').toUpperCase()}
                        </td>
                        <td className="px-4 py-3 font-mono text-sm">{formatPrice(signal.entry_price, signal.symbol)}</td>
                        <td className="px-4 py-3 text-sm">
                          {signal.structure_high && signal.structure_low ? (
                            <div className="text-gray-300">
                              <div className="font-medium text-blue-400">
                                {signal.pattern === 'order_block' ? '📦 Order Block' : 
                                 signal.pattern === 'fvg' ? '🔥 FVG' : 
                                 signal.pattern === 'touch_and_go' ? '👆 Touch & Go' :
                                 signal.pattern === 'choch' ? '🚀 CHOCH' : 
                                 signal.pattern === 'swing_point' ? '🎯 Swing Point' :
                                 signal.pattern === 'displacement' ? '⚡ Displacement' :
                                 signal.pattern === 'breakout_candle' ? '💥 Breakout' :
                                 `📊 ${signal.pattern?.split('_').map(word => 
                                   word.charAt(0).toUpperCase() + word.slice(1)
                                 ).join(' ') || 'Unknown'}`}
                              </div>
                              <div className="text-xs">
                                {formatPrice(signal.structure_low, signal.symbol)} - {formatPrice(signal.structure_high, signal.symbol)}
                              </div>
                              <div className="text-xs text-gray-500">
                                Range: {signal.structure_range ? formatPrice(signal.structure_range, signal.symbol) : 'N/A'}
                              </div>
                            </div>
                          ) : (
                            <div className="text-gray-500 text-xs">No structure data</div>
                          )}
                        </td>
                        <td className="px-4 py-3 font-mono text-sm text-red-400">{formatPrice(signal.stop_loss, signal.symbol)}</td>
                        <td className="px-4 py-3 font-mono text-sm text-green-400">{formatPrice(signal.take_profit, signal.symbol)}</td>
                        <td className="px-4 py-3 text-sm">
                          <div className="text-gray-300">
                            {signal.zone_type.toUpperCase()}<br/>
                            <span className="text-xs text-gray-500">
                              {formatPrice(signal.zone_low, signal.symbol)} - {formatPrice(signal.zone_high, signal.symbol)}
                            </span>
                          </div>
                        </td>
                        <td className="px-4 py-3">
                          <span className={getStatusBadge(signal.order_status)}>
                            {signal.order_status.toUpperCase()}
                          </span>
                          {signal.order_error && (
                            <div className="text-xs text-red-400 mt-1 truncate max-w-32" title={signal.order_error}>
                              {signal.order_error}
                            </div>
                          )}
                        </td>
                        <td className="px-4 py-3 text-xs text-gray-400">
                          {formatDateTime(signal.created_at)}
                        </td>
                        <td className="px-4 py-3">
                          <button
                            onClick={() => handleDelete(signal.id, signal.symbol)}
                            className="px-3 py-1 bg-red-600 hover:bg-red-700 text-white text-xs rounded transition-colors cursor-pointer"
                            title="Delete Signal"
                          >
                            🗑️ Delete
                          </button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>

              {/* Pagination */}
              <div className="bg-gray-700 px-4 py-3 flex items-center justify-between border-t border-gray-600">
                <div className="text-sm text-gray-300">
                  Showing {((currentPage - 1) * pageSize) + 1} to {Math.min(currentPage * pageSize, total)} of {total} signals
                </div>
                <div className="flex items-center gap-2">
                  <button
                    onClick={() => setCurrentPage(Math.max(1, currentPage - 1))}
                    disabled={currentPage === 1}
                    className="px-3 py-1 bg-gray-600 hover:bg-gray-500 disabled:opacity-50 disabled:cursor-not-allowed cursor-pointer rounded text-sm transition-colors"
                  >
                    Previous
                  </button>
                  <span className="px-3 py-1 text-sm">
                    Page {currentPage} of {totalPages}
                  </span>
                  <button
                    onClick={() => setCurrentPage(Math.min(totalPages, currentPage + 1))}
                    disabled={currentPage === totalPages}
                    className="px-3 py-1 bg-gray-600 hover:bg-gray-500 disabled:opacity-50 disabled:cursor-not-allowed cursor-pointer rounded text-sm transition-colors"
                  >
                    Next
                  </button>
                </div>
              </div>
            </>
          )}
        </div>
      </div>

      {/* Custom Delete Confirmation Modal */}
      {showDeleteModal && (
        <div className="fixed inset-0 bg-black bg-opacity-50 flex items-center justify-center z-50">
          <div className="bg-gray-800 rounded-lg p-6 max-w-md w-full mx-4 border border-gray-700">
            <div className="flex items-center mb-4">
              <div className="w-10 h-10 bg-red-600 rounded-full flex items-center justify-center mr-3">
                <span className="text-white text-lg">⚠️</span>
              </div>
              <h3 className="text-lg font-semibold text-white">Confirm Delete</h3>
            </div>
            
            <p className="text-gray-300 mb-6">
              Are you sure you want to delete the signal for{' '}
              <span className="font-semibold text-white">{deleteTarget?.symbol}</span>?
              <br />
              <span className="text-sm text-gray-400">This action cannot be undone.</span>
            </p>
            
            <div className="flex justify-end space-x-3">
              <button
                onClick={cancelDelete}
                className="px-4 py-2 bg-gray-600 hover:bg-gray-700 text-white rounded transition-colors cursor-pointer"
              >
                Cancel
              </button>
              <button
                onClick={confirmDelete}
                className="px-4 py-2 bg-red-600 hover:bg-red-700 text-white rounded transition-colors cursor-pointer"
              >
                Delete Signal
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}