'use client';

import { useState, useEffect } from 'react';
import TradeDashboard from '../components/TradeDashboard';
import { ToastContainer, useToast } from '../components/Toast';

export default function TradesPage() {
  // Execution status state
  const [executionStatus, setExecutionStatus] = useState<'stopped' | 'starting' | 'running' | 'stopping'>('stopped');

  // Toast system
  const { toasts, showSuccess, showError, showInfo, hideToast } = useToast();

  useEffect(() => {
    // Check execution status on load
    checkExecutionStatus();
  }, []);

  const checkExecutionStatus = async () => {
    try {
      const response = await fetch('/api/services/execution/control');
      const result = await response.json();
      
      // Ensure we have a valid status
      const validStatuses = ['stopped', 'starting', 'running', 'stopping'] as const;
      const status = result.status || result.Status || 'stopped';
      
      if (validStatuses.includes(status)) {
        setExecutionStatus(status);
      } else {
        console.warn('Invalid status received:', status);
        setExecutionStatus('stopped');
      }
    } catch (error) {
      console.error('Failed to check execution status:', error);
      setExecutionStatus('stopped');
    }
  };

  const toggleExecution = async () => {
    try {
      const action = executionStatus === 'running' ? 'stop' : 'start';
      setExecutionStatus(action === 'start' ? 'starting' : 'stopping');
      
      const response = await fetch('/api/services/execution/control', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ action })
      });
      
      const result = await response.json();
      
      if (result.success) {
        setExecutionStatus(result.status);
        if (action === 'start') {
          showSuccess('Trading execution started successfully! ▶️');
        } else {
          showInfo('Trading execution stopped ⏹️');
        }
      } else {
        showError(`Execution control failed: ${result.message}`);
        // Recheck status if action failed
        await checkExecutionStatus();
      }
    } catch (error) {
      console.error('Execution control error:', error);
      showError('Failed to control execution service');
      await checkExecutionStatus();
    }
  };

  return (
    <div className="min-h-screen bg-slate-950">
      {/* Gradient background effect */}
      <div className="fixed inset-0 bg-gradient-to-br from-blue-600/5 via-transparent to-purple-600/5 pointer-events-none" />
      
      <div className="relative w-full px-6 py-6">
        {/* Header */}
        <div className="mb-8">
          <div className="flex flex-col md:flex-row md:items-center md:justify-between gap-4">
            <div>
              <h1 className="text-3xl font-bold bg-gradient-to-r from-white to-slate-400 bg-clip-text text-transparent mb-2">
                Recent Trades
              </h1>
              <p className="text-slate-500">Detailed view of your trading activity</p>
            </div>
            
            <div className="flex items-center gap-4">
              <span className={`text-sm font-medium ${
                executionStatus === 'running' ? 'text-green-400' : 
                executionStatus === 'starting' ? 'text-yellow-400' :
                executionStatus === 'stopping' ? 'text-orange-400' :
                'text-slate-400'
              }`}>
                Trading: {executionStatus?.toUpperCase() || 'STOPPED'}
              </span>
              
              <button
                onClick={toggleExecution}
                disabled={executionStatus === 'starting' || executionStatus === 'stopping'}
                className={`px-4 py-2 rounded-lg text-sm font-medium transition-colors cursor-pointer disabled:cursor-not-allowed flex items-center gap-2 ${
                  executionStatus === 'running' 
                    ? 'bg-red-600 hover:bg-red-700 text-white' 
                    : 'bg-green-600 hover:bg-green-700 text-white'
                } ${(executionStatus === 'starting' || executionStatus === 'stopping') ? 'opacity-50' : ''}`}
              >
                {executionStatus === 'starting' && (
                  <>
                    <div className="animate-spin w-4 h-4 border-2 border-white border-t-transparent rounded-full"></div>
                    Starting...
                  </>
                )}
                {executionStatus === 'stopping' && (
                  <>
                    <div className="animate-spin w-4 h-4 border-2 border-white border-t-transparent rounded-full"></div>
                    Stopping...
                  </>
                )}
                {executionStatus === 'running' && '⏹️ Stop Trading'}
                {executionStatus === 'stopped' && '▶️ Start Trading'}
              </button>
            </div>
          </div>
        </div>

        {/* Trades Content */}
        <TradeDashboard />
      </div>

      {/* Toast Container */}
      <ToastContainer toasts={toasts} onClose={hideToast} />
    </div>
  );
}
