/**
 * Account Page - Displays account balance, positions, and trade analytics
 */

class AccountPage extends Core.Component {
    constructor() {
        super('#positions-container');
        
        this._tickerPrices = {};
        this._positionHistory = [];
        this._stats = null;
        this._baseEquity = 0;
        this._totalUnrealizedPnL = 0;
        this._selectedTradeCount = 100;
        
        this._charts = {
            pnlBar: null,
            winLoss: null,
            winLossCount: null,
            session: null,
        };
    }

    async init() {
        await ExchangeManager.getInstance().init();
        new ExchangeSelector('#exchange-selector-container').mount();
        
        Chart.defaults.color = '#9ca3af';
        Chart.defaults.borderColor = '#374151';
        
        await Promise.all([
            this._loadAccountData(),
            this._loadPositions(),
            this._loadTradeHistory(),
        ]);
        
        this._startAutoRefresh();
    }

    async _loadAccountData() {
        try {
            const res = await fetchWithExchange('/api/account/balance');
            if (!res.ok) throw new Error('Failed to fetch');
            
            const data = await res.json();
            
            Core.DOM.setText('#available-balance', 
                this._formatNumber(data.available_balance_cross || data.available_wallet_balance || 0));
            
            this._baseEquity = parseFloat(data.total_account_equity || data.total_wallet_balance || 0);
            Core.DOM.setText('#total-equity', this._formatNumber(this._baseEquity));
            
            Core.DOM.setText('#margin-used', 
                this._formatNumber(data.total_initial_margin || 0));
            
            this._setConnectionStatus(true);
        } catch (err) {
            console.error('Failed to load account data:', err);
            this._setConnectionStatus(false);
        }
    }

    async _loadTicker() {
        try {
            const res = await fetchWithExchange('/api/ticker');
            if (res.ok) {
                this._tickerPrices = await res.json();
            }
        } catch (err) {
            console.error('Failed to load ticker:', err);
        }
    }

    async _loadPositions() {
        try {
            await this._loadTicker();
            
            const res = await fetchWithExchange('/api/chart/positions');
            if (!res.ok) throw new Error('Failed to fetch');
            
            const allPositions = await res.json();
            const positions = allPositions.filter(p => p.active_pos && p.active_pos !== 0);
            
            this._totalUnrealizedPnL = 0;

            if (!positions?.length) {
                Core.DOM.setContent(this.container, '<div class="empty-state">No open positions</div>');
                this._updateUnrealizedPnL();
                return;
            }

            Core.DOM.setContent(this.container, `
                <table class="positions-table">
                    <thead>
                        <tr>
                            <th>Symbol</th>
                            <th>Side</th>
                            <th>Size</th>
                            <th>Entry</th>
                            <th>Current</th>
                            <th>PnL</th>
                            <th>TP / SL</th>
                            <th>Margin</th>
                        </tr>
                    </thead>
                    <tbody>
                        ${positions.map(pos => this._renderPositionRow(pos)).join('')}
                    </tbody>
                </table>
            `);

            this._updateUnrealizedPnL();
        } catch (err) {
            console.error('Failed to load positions:', err);
            Core.DOM.setContent(this.container, '<div class="empty-state">Failed to load positions</div>');
        }
    }

    _renderPositionRow(pos) {
        const activePos = pos.active_pos || 0;
        const side = activePos > 0 ? 'LONG' : 'SHORT';
        const sideClass = activePos > 0 ? 'side-long' : 'side-short';
        const size = Math.abs(activePos);
        const entryPrice = pos.avg_price || 0;
        const symbol = this._pairToSymbol(pos.pair);
        const currentPrice = this._tickerPrices[symbol] || pos.mark_price || 0;

        let pnl = 0;
        if (entryPrice > 0 && currentPrice > 0) {
            pnl = activePos > 0 
                ? (currentPrice - entryPrice) * size 
                : (entryPrice - currentPrice) * size;
        }
        this._totalUnrealizedPnL += pnl;

        const pnlClass = pnl >= 0 ? 'side-long' : 'side-short';
        const tp = pos.take_profit_trigger || 0;
        const sl = pos.stop_loss_trigger || 0;

        return `
            <tr>
                <td><strong>${pos.pair || '--'}</strong></td>
                <td class="${sideClass}">${side}</td>
                <td>${this._formatQty(size)}</td>
                <td>${Core.Formatters.price(entryPrice)}</td>
                <td>${Core.Formatters.price(currentPrice)}</td>
                <td class="${pnlClass}">${pnl >= 0 ? '+' : ''}${this._formatNumber(pnl)}</td>
                <td>
                    <span class="side-long">${Core.Formatters.price(tp)}</span> / 
                    <span class="side-short">${Core.Formatters.price(sl)}</span>
                </td>
                <td>${this._formatNumber(pos.locked_user_margin || pos.locked_margin || 0)}</td>
            </tr>
        `;
    }

    _updateUnrealizedPnL() {
        const pnlEl = Core.DOM.$('#unrealized-pnl');
        if (pnlEl) {
            pnlEl.textContent = (this._totalUnrealizedPnL >= 0 ? '+' : '') + this._formatNumber(this._totalUnrealizedPnL);
            pnlEl.className = 'stat-value ' + (this._totalUnrealizedPnL >= 0 ? 'positive' : 'negative');
        }

        const totalEquity = this._baseEquity + this._totalUnrealizedPnL;
        Core.DOM.setText('#total-equity', this._formatNumber(totalEquity));
    }

    async _loadTradeHistory() {
        try {
            const res = await fetchWithExchange('/api/trades/history');
            if (!res.ok) throw new Error('Failed to fetch');
            
            const data = await res.json() || {};
            this._positionHistory = data.positions || [];
            this._stats = data.stats || null;

            const count = Math.min(this._selectedTradeCount, this._positionHistory.length);
            Core.DOM.setText('#trade-count-info', `Showing ${count} of ${this._positionHistory.length} positions`);

            this._updateTradeStats();
            this._renderCharts();
        } catch (err) {
            console.error('Failed to load trade history:', err);
        }
    }

    _updateTradeStats() {
        if (!this._stats) return;

        Core.DOM.setText('#win-rate', this._stats.win_rate.toFixed(1) + '%');
        Core.DOM.setText('#win-loss-count', `${this._stats.wins} wins / ${this._stats.losses} losses`);

        const pnlEl = Core.DOM.$('#realized-pnl');
        if (pnlEl) {
            pnlEl.textContent = (this._stats.net_pnl >= 0 ? '+' : '') + this._stats.net_pnl.toFixed(2);
            pnlEl.className = 'stat-value ' + (this._stats.net_pnl >= 0 ? 'positive' : 'negative');
        }
    }

    setTradeCount(count) {
        document.querySelectorAll('.count-btn').forEach(btn => btn.classList.remove('active'));
        
        if (count === 'all') {
            this._selectedTradeCount = this._positionHistory.length;
            event.target.classList.add('active');
        } else {
            this._selectedTradeCount = count;
            document.querySelectorAll('.count-btn').forEach(btn => {
                if (btn.textContent === String(count)) btn.classList.add('active');
            });
        }
        
        Core.DOM.$('#custom-count').value = '';
        this._updateChartsWithCount();
    }

    setCustomCount() {
        const input = Core.DOM.$('#custom-count');
        const val = parseInt(input.value);
        if (val && val > 0) {
            this._selectedTradeCount = val;
            document.querySelectorAll('.count-btn').forEach(btn => btn.classList.remove('active'));
            this._updateChartsWithCount();
        }
    }

    async _updateChartsWithCount() {
        if (this._positionHistory.length === 0) return;
        
        const count = Math.min(this._selectedTradeCount, this._positionHistory.length);
        Core.DOM.setText('#trade-count-info', `Showing ${count} of ${this._positionHistory.length} positions`);
        
        await this._loadTradeStats(count);
        this._renderCharts();
    }

    async _loadTradeStats(count) {
        try {
            const res = await fetch(`/api/trades/history?count=${count}`);
            if (!res.ok) throw new Error('Failed to fetch');
            
            const data = await res.json() || {};
            this._stats = data.stats || null;
            this._updateTradeStats();
        } catch (err) {
            console.error('Failed to load trade stats:', err);
        }
    }

    _renderCharts() {
        this._renderPnLBarChart();
        this._renderWinLossChart();
        this._renderWinLossCountChart();
        this._renderSessionChart();
    }

    _hideLoader(chartId) {
        const loader = Core.DOM.$(`#${chartId}-loading`);
        if (loader) loader.style.display = 'none';
    }

    _renderPnLBarChart() {
        const ctx = Core.DOM.$('#pnlBarChart')?.getContext('2d');
        if (!ctx) return;
        
        if (this._charts.pnlBar) this._charts.pnlBar.destroy();
        this._hideLoader('pnlBarChart');

        const count = Math.min(this._selectedTradeCount, this._positionHistory.length);
        const sortedPositions = [...this._positionHistory]
            .sort((a, b) => a.exit_time - b.exit_time)
            .slice(-count);

        const labels = sortedPositions.map((_, i) => `#${i + 1}`);
        const data = sortedPositions.map(p => p.net_pnl || 0);
        const colors = data.map(v => v >= 0 ? 'rgba(34, 197, 94, 0.9)' : 'rgba(239, 68, 68, 0.9)');

        this._charts.pnlBar = new Chart(ctx, {
            type: 'bar',
            data: {
                labels,
                datasets: [{
                    label: 'PnL (USDT)',
                    data,
                    backgroundColor: colors,
                    borderColor: colors,
                    borderWidth: 0,
                    borderRadius: 1,
                    barPercentage: 0.9,
                    categoryPercentage: 0.95,
                }],
            },
            options: {
                responsive: true,
                maintainAspectRatio: false,
                plugins: {
                    legend: { display: false },
                    tooltip: {
                        callbacks: {
                            title: ctx => sortedPositions[ctx[0].dataIndex]?.symbol || '',
                            label: ctx => `Net PnL: ${ctx.raw >= 0 ? '+' : ''}${ctx.raw.toFixed(2)} USDT`,
                            afterLabel: ctx => {
                                const pos = sortedPositions[ctx.dataIndex];
                                if (!pos) return '';
                                const lines = [`Side: ${pos.side}`, `Entry: ${pos.entry_price}`, `Duration: ${pos.duration}`];
                                if (pos.trade_count > 1) lines.push(`Closes: ${pos.trade_count} (includes partials)`);
                                return lines;
                            },
                        },
                    },
                },
                scales: {
                    x: { display: false, grid: { display: false } },
                    y: { display: true, grid: { color: '#374151' }, ticks: { callback: v => v.toFixed(1) } },
                },
            },
        });
    }

    _renderWinLossChart() {
        const ctx = Core.DOM.$('#winLossChart')?.getContext('2d');
        if (!ctx) return;
        
        if (this._charts.winLoss) this._charts.winLoss.destroy();
        this._hideLoader('winLossChart');

        const count = Math.min(this._selectedTradeCount, this._positionHistory.length);
        const positions = this._positionHistory.slice(0, count);

        const wins = positions.filter(p => p.result === 'WIN');
        const losses = positions.filter(p => p.result === 'LOSS');

        const totalWinPnL = wins.reduce((sum, p) => sum + (p.net_pnl || 0), 0);
        const totalLossPnL = Math.abs(losses.reduce((sum, p) => sum + (p.net_pnl || 0), 0));

        this._charts.winLoss = new Chart(ctx, {
            type: 'pie',
            data: {
                labels: [`Wins (+${totalWinPnL.toFixed(2)})`, `Losses (-${totalLossPnL.toFixed(2)})`],
                datasets: [{
                    data: [totalWinPnL, totalLossPnL],
                    backgroundColor: ['rgba(34, 197, 94, 0.8)', 'rgba(239, 68, 68, 0.8)'],
                    borderColor: ['rgba(34, 197, 94, 1)', 'rgba(239, 68, 68, 1)'],
                    borderWidth: 2,
                }],
            },
            options: {
                responsive: true,
                maintainAspectRatio: false,
                plugins: {
                    legend: { display: true, position: 'bottom', labels: { padding: 15, usePointStyle: true, pointStyle: 'circle' } },
                    tooltip: {
                        callbacks: {
                            label: ctx => {
                                const total = totalWinPnL + totalLossPnL;
                                const pct = total > 0 ? ((ctx.raw / total) * 100).toFixed(1) : 0;
                                return `${ctx.raw.toFixed(2)} USDT (${pct}%)`;
                            },
                        },
                    },
                },
            },
        });
    }

    _renderWinLossCountChart() {
        const ctx = Core.DOM.$('#winLossCountChart')?.getContext('2d');
        if (!ctx) return;
        
        if (this._charts.winLossCount) this._charts.winLossCount.destroy();
        this._hideLoader('winLossCountChart');

        const count = Math.min(this._selectedTradeCount, this._positionHistory.length);
        const positions = this._positionHistory.slice(0, count);

        const winCount = positions.filter(p => p.result === 'WIN').length;
        const lossCount = positions.filter(p => p.result === 'LOSS').length;
        const total = winCount + lossCount;
        const winRate = total > 0 ? ((winCount / total) * 100).toFixed(1) : 0;

        this._charts.winLossCount = new Chart(ctx, {
            type: 'pie',
            data: {
                labels: [`Wins (${winCount})`, `Losses (${lossCount})`],
                datasets: [{
                    data: [winCount, lossCount],
                    backgroundColor: ['rgba(34, 197, 94, 0.8)', 'rgba(239, 68, 68, 0.8)'],
                    borderColor: ['rgba(34, 197, 94, 1)', 'rgba(239, 68, 68, 1)'],
                    borderWidth: 2,
                }],
            },
            options: {
                responsive: true,
                maintainAspectRatio: false,
                plugins: {
                    legend: { display: true, position: 'bottom', labels: { padding: 15, usePointStyle: true, pointStyle: 'circle' } },
                    tooltip: {
                        callbacks: {
                            label: ctx => {
                                const pct = total > 0 ? ((ctx.raw / total) * 100).toFixed(1) : 0;
                                return `${ctx.raw} trades (${pct}%)`;
                            },
                            afterBody: () => `Win Rate: ${winRate}%`,
                        },
                    },
                },
            },
        });
    }

    _renderSessionChart() {
        const ctx = Core.DOM.$('#sessionChart')?.getContext('2d');
        if (!ctx) return;
        
        if (this._charts.session) this._charts.session.destroy();
        this._hideLoader('sessionChart');

        const count = Math.min(this._selectedTradeCount, this._positionHistory.length);
        const positions = this._positionHistory.slice(0, count);

        const sessions = ['Asia', 'London', 'New York', 'Others'];
        const sessionData = {};
        sessions.forEach(s => { sessionData[s] = { wins: 0, losses: 0, winPnL: 0, lossPnL: 0 }; });

        for (const pos of positions) {
            const session = this._getSession(pos.exit_time * 1000);
            if (pos.result === 'WIN') {
                sessionData[session].wins++;
                sessionData[session].winPnL += pos.net_pnl || 0;
            } else {
                sessionData[session].losses++;
                sessionData[session].lossPnL += Math.abs(pos.net_pnl || 0);
            }
        }

        this._charts.session = new Chart(ctx, {
            type: 'bar',
            data: {
                labels: sessions,
                datasets: [
                    {
                        label: 'Wins (USDT)',
                        data: sessions.map(s => sessionData[s].winPnL),
                        backgroundColor: 'rgba(34, 197, 94, 0.8)',
                        borderColor: 'rgba(34, 197, 94, 1)',
                        borderWidth: 1,
                        borderRadius: 4,
                    },
                    {
                        label: 'Losses (USDT)',
                        data: sessions.map(s => sessionData[s].lossPnL),
                        backgroundColor: 'rgba(239, 68, 68, 0.8)',
                        borderColor: 'rgba(239, 68, 68, 1)',
                        borderWidth: 1,
                        borderRadius: 4,
                    },
                ],
            },
            options: {
                responsive: true,
                maintainAspectRatio: false,
                plugins: {
                    legend: { display: true, position: 'top', labels: { boxWidth: 12, padding: 15 } },
                    tooltip: {
                        callbacks: {
                            afterLabel: ctx => {
                                const session = sessions[ctx.dataIndex];
                                const data = sessionData[session];
                                return ctx.datasetIndex === 0 
                                    ? `${data.wins} winning trades` 
                                    : `${data.losses} losing trades`;
                            },
                        },
                    },
                },
                scales: {
                    x: { display: true, grid: { display: false } },
                    y: { display: true, grid: { color: '#374151' }, beginAtZero: true, ticks: { callback: v => v.toFixed(1) } },
                },
            },
        });
    }

    _getSession(timestamp) {
        const date = new Date(timestamp);
        const utcHour = date.getUTCHours();
        const utcMinute = date.getUTCMinutes();
        const timeInMinutes = utcHour * 60 + utcMinute;

        if (timeInMinutes >= 0 && timeInMinutes < 360) return 'Asia';
        if (timeInMinutes >= 450 && timeInMinutes < 930) return 'London';
        if (timeInMinutes >= 810 && timeInMinutes < 1200) return 'New York';
        return 'Others';
    }

    _setConnectionStatus(connected) {
        Core.DOM.setText('#status-text', connected ? 'Connected' : 'Offline');
        Core.DOM.toggleClass('#connection-status', 'offline', !connected);
    }

    _startAutoRefresh() {
        setInterval(() => {
            this._loadAccountData();
            this._loadPositions();
        }, 30000);
    }

    _pairToSymbol(pair) {
        if (!pair) return '';
        return pair.replace('B-', '').replace('_', '');
    }

    _formatNumber(num) {
        if (num === null || num === undefined) return '--';
        return parseFloat(num).toFixed(2);
    }

    _formatQty(qty) {
        if (!qty) return '--';
        if (qty < 0.001) return qty.toFixed(6);
        if (qty < 1) return qty.toFixed(4);
        if (qty < 100) return qty.toFixed(2);
        return qty.toFixed(0);
    }
}

// Global functions for HTML event handlers
function setTradeCount(count) {
    accountPage.setTradeCount(count);
}

function setCustomCount() {
    accountPage.setCustomCount();
}

// Initialize
let accountPage;

document.addEventListener('DOMContentLoaded', async () => {
    accountPage = new AccountPage();
    await accountPage.init();
});

window.setTradeCount = setTradeCount;
window.setCustomCount = setCustomCount;
