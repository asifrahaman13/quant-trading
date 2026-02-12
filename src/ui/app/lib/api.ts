// API client for backend analytics endpoints
// Replaces direct MongoDB calls with efficient backend aggregation

const BACKEND_API_URL = process.env.NEXT_PUBLIC_BACKEND_API_URL || 'http://localhost:4000/api';

export interface TradeStats {
  total_trades: number;
  winning_trades: number;
  losing_trades: number;
  win_rate: number;
  total_pnl: number;
  average_win: number;
  average_loss: number;
  profit_factor: number;
  largest_win: number;
  largest_loss: number;
}

export interface EntryTypeStats {
  pattern_type: string;
  total_trades: number;
  winning_trades: number;
  losing_trades: number;
  win_rate: number;
  average_rr: number;
  total_pnl: number;
}

export interface TradeRecord {
  _id: string;
  symbol: string;
  direction: string;
  pattern_type?: string;
  order_type?: string;
  entry_price?: number;
  stop_loss_price?: number;
  take_profit_price?: number;
  status: string;
  timestamp: string;
  market_structure?: string;
  position_status?: string;
  comment?: string;
  risk_reward_ratio?: number;
  
  // CHOCH Swing Point Information
  choch_swing_point?: {
    swing_price: number;
    swing_index: number;
    swing_type: 'higher_low' | 'lower_high';
    swing_timestamp: string;
    break_index: number;
    break_price: number;
    break_timestamp: string;
  };
}

export interface PaginationInfo {
  current_page: number;
  total_pages: number;
  total_count: number;
  limit: number;
  has_next_page: boolean;
  has_prev_page: boolean;
}

export interface TradesResponse {
  trades: TradeRecord[];
  pagination: PaginationInfo;
}

export interface PerformanceData {
  _id: {
    year: number;
    month?: number;
    day?: number;
    week?: number;
  };
  trades: number;
  wins: number;
  losses: number;
  pnl: number;
  win_rate: number;
}

export interface BalanceData {
  symbol: string;
  balance: number;
  available_balance: number;
  locked_balance: number;
  cross_order_margin?: number;
  cross_user_margin?: number;
}

// Trades API
export async function getTrades(params: {
  page?: number;
  limit?: number;
  symbol?: string;
  direction?: string;
  pattern_type?: string;
  position_status?: string;
  sort_by?: string;
  sort_order?: 'asc' | 'desc';
}): Promise<TradesResponse> {
  const searchParams = new URLSearchParams();
  
  Object.entries(params).forEach(([key, value]) => {
    if (value !== undefined && value !== '') {
      searchParams.append(key, value.toString());
    }
  });

  const response = await fetch(`${BACKEND_API_URL}/analytics/trades?${searchParams}`);
  
  if (!response.ok) {
    throw new Error(`Failed to fetch trades: ${response.statusText}`);
  }
  
  return response.json();
}

// Trade Statistics API
export async function getTradeStats(params?: {
  symbol?: string;
  direction?: string;
}): Promise<TradeStats> {
  const searchParams = new URLSearchParams();
  
  if (params) {
    Object.entries(params).forEach(([key, value]) => {
      if (value !== undefined && value !== '') {
        searchParams.append(key, value.toString());
      }
    });
  }

  const response = await fetch(`${BACKEND_API_URL}/analytics/stats?${searchParams}`);
  
  if (!response.ok) {
    throw new Error(`Failed to fetch trade stats: ${response.statusText}`);
  }
  
  return response.json();
}

// Entry Type Statistics API
export async function getEntryTypeStats(params?: {
  symbol?: string;
}): Promise<EntryTypeStats[]> {
  const searchParams = new URLSearchParams();
  
  if (params) {
    Object.entries(params).forEach(([key, value]) => {
      if (value !== undefined && value !== '') {
        searchParams.append(key, value.toString());
      }
    });
  }

  const response = await fetch(`${BACKEND_API_URL}/analytics/entry-types?${searchParams}`);
  
  if (!response.ok) {
    throw new Error(`Failed to fetch entry type stats: ${response.statusText}`);
  }
  
  return response.json();
}

// Performance Data API
export async function getPerformanceData(params?: {
  timeframe?: 'daily' | 'weekly' | 'monthly';
  symbol?: string;
}): Promise<PerformanceData[]> {
  const searchParams = new URLSearchParams();
  
  if (params) {
    Object.entries(params).forEach(([key, value]) => {
      if (value !== undefined && value !== '') {
        searchParams.append(key, value.toString());
      }
    });
  }

  const response = await fetch(`${BACKEND_API_URL}/analytics/performance?${searchParams}`);
  
  if (!response.ok) {
    throw new Error(`Failed to fetch performance data: ${response.statusText}`);
  }
  
  return response.json();
}

// Balance API
export async function getBalance(): Promise<BalanceData[]> {
  const response = await fetch(`${BACKEND_API_URL}/balance`);
  
  if (!response.ok) {
    throw new Error(`Failed to fetch balance: ${response.statusText}`);
  }
  
  const wallets = await response.json();
  
  // Transform CoinDCX wallet format to our BalanceData format
  return wallets.map((wallet: any) => ({
    symbol: wallet.currency_short_name || 'UNKNOWN',
    balance: parseFloat(wallet.balance || 0),
    available_balance: parseFloat(wallet.available_balance || 0),
    locked_balance: parseFloat(wallet.locked_balance || 0),
    cross_order_margin: parseFloat(wallet.cross_order_margin || 0),
    cross_user_margin: parseFloat(wallet.cross_user_margin || 0),
  }));
}

// Chart-specific APIs for optimized data
export async function getTradeSequenceData(symbol?: string): Promise<any> {
  const searchParams = new URLSearchParams();
  if (symbol) searchParams.append('symbol', symbol);
  
  const response = await fetch(`${BACKEND_API_URL}/analytics/trade-sequence?${searchParams}`);
  
  if (!response.ok) {
    throw new Error(`Failed to fetch trade sequence: ${response.statusText}`);
  }
  
  return response.json();
}

export async function getStreakData(symbol?: string): Promise<any> {
  const searchParams = new URLSearchParams();
  if (symbol) searchParams.append('symbol', symbol);
  
  const response = await fetch(`${BACKEND_API_URL}/analytics/streaks?${searchParams}`);
  
  if (!response.ok) {
    throw new Error(`Failed to fetch streak data: ${response.statusText}`);
  }
  
  return response.json();
}

export async function getSessionData(symbol?: string): Promise<any> {
  const searchParams = new URLSearchParams();
  if (symbol) searchParams.append('symbol', symbol);
  
  const response = await fetch(`${BACKEND_API_URL}/analytics/sessions?${searchParams}`);
  
  if (!response.ok) {
    throw new Error(`Failed to fetch session data: ${response.statusText}`);
  }
  
  return response.json();
}

export async function getSummaryData(symbol?: string): Promise<any> {
  const searchParams = new URLSearchParams();
  if (symbol) searchParams.append('symbol', symbol);
  
  const response = await fetch(`${BACKEND_API_URL}/analytics/summary?${searchParams}`);
  
  if (!response.ok) {
    throw new Error(`Failed to fetch summary data: ${response.statusText}`);
  }
  
  return response.json();
}

// Page-specific data APIs
export async function getDirections(): Promise<any> {
  const response = await fetch(`${BACKEND_API_URL}/directions`);
  
  if (!response.ok) {
    throw new Error(`Failed to fetch directions: ${response.statusText}`);
  }
  
  return response.json();
}

export async function getLiquidationData(): Promise<any> {
  const response = await fetch(`${BACKEND_API_URL}/liquidation`);
  
  if (!response.ok) {
    throw new Error(`Failed to fetch liquidation data: ${response.statusText}`);
  }
  
  return response.json();
}

export async function getTradesData(params?: {
  limit?: number;
  offset?: number;
  symbol?: string;
  direction?: string;
  pattern_type?: string;
  position_status?: string;
}): Promise<any> {
  const searchParams = new URLSearchParams();
  
  if (params) {
    Object.entries(params).forEach(([key, value]) => {
      if (value !== undefined && value !== '') {
        searchParams.append(key, value.toString());
      }
    });
  }

  const response = await fetch(`${BACKEND_API_URL}/trades?${searchParams}`);
  
  if (!response.ok) {
    throw new Error(`Failed to fetch trades data: ${response.statusText}`);
  }
  
  return response.json();
}

// Service control APIs
export async function getExecutionStatus(): Promise<any> {
  const response = await fetch(`${BACKEND_API_URL}/services/execution/control`);
  
  if (!response.ok) {
    throw new Error(`Failed to get execution status: ${response.statusText}`);
  }
  
  return response.json();
}

export async function controlExecution(action: 'start' | 'stop'): Promise<any> {
  const response = await fetch(`${BACKEND_API_URL}/services/execution/control`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ action })
  });
  
  if (!response.ok) {
    throw new Error(`Failed to ${action} execution: ${response.statusText}`);
  }
  
  return response.json();
}

export async function runDirectionAnalysis(): Promise<any> {
  const response = await fetch(`${BACKEND_API_URL}/services/direction/run`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' }
  });
  
  if (!response.ok) {
    throw new Error(`Failed to run direction analysis: ${response.statusText}`);
  }
  
  return response.json();
}

export async function runLiquidationAnalysis(): Promise<any> {
  const response = await fetch(`${BACKEND_API_URL}/services/liquidation/run`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' }
  });
  
  if (!response.ok) {
    throw new Error(`Failed to run liquidation analysis: ${response.statusText}`);
  }
  
  return response.json();
}

// Signals APIs
export async function getSignals(params?: {
  limit?: number;
  offset?: number;
  symbol?: string;
  direction?: string;
  pattern?: string;
  status?: string;
}): Promise<any> {
  const searchParams = new URLSearchParams();
  
  if (params) {
    Object.entries(params).forEach(([key, value]) => {
      if (value !== undefined && value !== '') {
        searchParams.append(key, value.toString());
      }
    });
  }

  const response = await fetch(`${BACKEND_API_URL}/signals?${searchParams}`);
  
  if (!response.ok) {
    throw new Error(`Failed to fetch signals: ${response.statusText}`);
  }
  
  return response.json();
}

export async function deleteSignal(signalId: string): Promise<any> {
  const response = await fetch(`${BACKEND_API_URL}/signals/${signalId}`, {
    method: 'DELETE'
  });
  
  if (!response.ok) {
    throw new Error(`Failed to delete signal: ${response.statusText}`);
  }
  
  return response.json();
}

// Trade sync API
export async function syncTrades(): Promise<any> {
  const response = await fetch(`${BACKEND_API_URL}/trades/sync`, {
    method: 'POST'
  });
  
  if (!response.ok) {
    throw new Error(`Failed to sync trades: ${response.statusText}`);
  }
  
  return response.json();
}

// Error handling helper
export class APIError extends Error {
  constructor(
    message: string,
    public status?: number,
    public response?: Response
  ) {
    super(message);
    this.name = 'APIError';
  }
}

// Generic API call with error handling
async function apiCall<T>(url: string, options?: RequestInit): Promise<T> {
  try {
    const response = await fetch(url, {
      ...options,
      headers: {
        'Content-Type': 'application/json',
        ...options?.headers,
      },
    });

    if (!response.ok) {
      throw new APIError(
        `API call failed: ${response.statusText}`,
        response.status,
        response
      );
    }

    return response.json();
  } catch (error) {
    if (error instanceof APIError) {
      throw error;
    }
    throw new APIError(`Network error: ${error}`);
  }
}