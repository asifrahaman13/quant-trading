"use client";

import { useState, useEffect } from "react";
import TradeDashboard from "../components/TradeDashboard";
import { ToastContainer, useToast } from "../components/Toast";
import { getExecutionStatus, controlExecution } from "../lib/api";

export default function TradesPage() {
  // Execution status state
  const [executionStatus, setExecutionStatus] = useState<
    "stopped" | "starting" | "running" | "stopping"
  >("stopped");

  // Toast system
  const { toasts, showSuccess, showError, showInfo, hideToast } = useToast();

  useEffect(() => {
    // Check execution status on load
    checkExecutionStatus();
  }, []);

  const checkExecutionStatus = async () => {
    try {
      const result = await getExecutionStatus();

      // Ensure we have a valid status
      const validStatuses = [
        "stopped",
        "starting",
        "running",
        "stopping",
      ] as const;
      const status = result.status || result.Status || "stopped";

      if (validStatuses.includes(status)) {
        setExecutionStatus(status);
      } else {
        console.warn("Invalid status received:", status);
        setExecutionStatus("stopped");
      }
    } catch (error) {
      console.error("Failed to check execution status:", error);
      setExecutionStatus("stopped");
    }
  };

  const toggleExecution = async () => {
    try {
      const action = executionStatus === "running" ? "stop" : "start";
      setExecutionStatus(action === "start" ? "starting" : "stopping");

      const result = await controlExecution(action);

      if (result.success) {
        setExecutionStatus(result.status);
        if (action === "start") {
          showSuccess("Trading execution started successfully! ▶️");
        } else {
          showInfo("Trading execution stopped ⏹️");
        }
      } else {
        showError(`Execution control failed: ${result.message}`);
        // Recheck status if action failed
        await checkExecutionStatus();
      }
    } catch (error) {
      console.error("Execution control error:", error);
      showError("Failed to control execution service");
      await checkExecutionStatus();
    }
  };

  return (
    <div className="min-h-screen bg-slate-950">
      {/* Gradient background effect */}
      <div className="pointer-events-none fixed inset-0 bg-gradient-to-br from-blue-600/5 via-transparent to-purple-600/5" />

      <div className="relative w-full px-6 py-6">
        {/* Header */}
        <div className="mb-8">
          <div className="flex flex-col gap-4 md:flex-row md:items-center md:justify-between">
            <div>
              <h1 className="mb-2 bg-gradient-to-r from-white to-slate-400 bg-clip-text text-3xl font-bold text-transparent">
                Recent Trades
              </h1>
              <p className="text-slate-500">
                Detailed view of your trading activity
              </p>
            </div>

            <div className="flex items-center gap-4">
              <span
                className={`text-sm font-medium ${
                  executionStatus === "running"
                    ? "text-green-400"
                    : executionStatus === "starting"
                      ? "text-yellow-400"
                      : executionStatus === "stopping"
                        ? "text-orange-400"
                        : "text-slate-400"
                }`}
              >
                Trading: {executionStatus?.toUpperCase() || "STOPPED"}
              </span>

              <button
                onClick={toggleExecution}
                disabled={
                  executionStatus === "starting" ||
                  executionStatus === "stopping"
                }
                className={`flex cursor-pointer items-center gap-2 rounded-lg px-4 py-2 text-sm font-medium transition-colors disabled:cursor-not-allowed ${
                  executionStatus === "running"
                    ? "bg-red-600 text-white hover:bg-red-700"
                    : "bg-green-600 text-white hover:bg-green-700"
                } ${executionStatus === "starting" || executionStatus === "stopping" ? "opacity-50" : ""}`}
              >
                {executionStatus === "starting" && (
                  <>
                    <div className="h-4 w-4 animate-spin rounded-full border-2 border-white border-t-transparent"></div>
                    Starting...
                  </>
                )}
                {executionStatus === "stopping" && (
                  <>
                    <div className="h-4 w-4 animate-spin rounded-full border-2 border-white border-t-transparent"></div>
                    Stopping...
                  </>
                )}
                {executionStatus === "running" && "⏹️ Stop Trading"}
                {executionStatus === "stopped" && "▶️ Start Trading"}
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
