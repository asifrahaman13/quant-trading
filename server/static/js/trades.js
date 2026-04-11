/**
 * Trades Page - Displays trade history and active trades
 */

class TradesPage extends Core.Component {
    constructor() {
        super('#trades-container');
        
        this._historyTrades = [];
        this._activeTrades = [];
        this._stats = null;
        this._currentTab = 'history';
        this._filters = {
            result: '',
            search: '',
        };
    }

    async init() {
        await ExchangeManager.getInstance().init();
        new ExchangeSelector('#exchange-selector-container').mount();
        
        this._bindPageEvents();
        await this.loadData();
    }

    _bindPageEvents() {
        Core.DOM.$('#result-filter')?.addEventListener('change', () => {
            this._filters.result = Core.DOM.$('#result-filter').value;
            this.render();
        });

        Core.DOM.$('#search-input')?.addEventListener('input', () => {
            this._filters.search = Core.DOM.$('#search-input').value.toUpperCase().trim();
            this.render();
        });
    }

    async loadData() {
        this._showLoading();

        try {
            const [historyRes, activeRes] = await Promise.all([
                fetchWithExchange('/api/trades/history'),
                fetchWithExchange('/api/trades'),
            ]);

            if (historyRes.ok) {
                const data = await historyRes.json() || {};
                this._historyTrades = data.trades || [];
                this._stats = data.stats || null;
            }

            if (activeRes.ok) {
                this._activeTrades = await activeRes.json() || [];
            }

            this._updateStats();
            this.render();
            this._setConnectionStatus(true);
        } catch (err) {
            console.error('Failed to load trades:', err);
            this._setConnectionStatus(false);
            this._showError('Failed to load trades');
        }
    }

    _showLoading() {
        Core.DOM.setContent(this.container, `
            <div class="empty-state">
                <div class="empty-state-icon">⏳</div>
                <div>Loading trades...</div>
            </div>
        `);
    }

    _showError(message) {
        Core.DOM.setContent(this.container, `
            <div class="empty-state">
                <div class="empty-state-icon">⚠️</div>
                <div>${message}</div>
            </div>
        `);
    }

    _setConnectionStatus(connected) {
        Core.DOM.setText('#status-text', connected ? 'Connected' : 'Offline');
        Core.DOM.toggleClass('#connection-status', 'offline', !connected);
    }

    _updateStats() {
        if (!this._stats) return;

        const partialText = this._stats.partial_count > 0 ? ` (${this._stats.partial_count} partial)` : '';
        Core.DOM.setText('#total-count', this._stats.total_trades + partialText);
        Core.DOM.setText('#wins-count', this._stats.wins);
        Core.DOM.setText('#losses-count', this._stats.losses);
        Core.DOM.setText('#winrate', this._stats.win_rate.toFixed(1) + '%');

        const pnlEl = Core.DOM.$('#total-pnl');
        if (pnlEl) {
            pnlEl.textContent = (this._stats.net_pnl >= 0 ? '+' : '') + this._stats.net_pnl.toFixed(2);
            pnlEl.parentElement.classList.toggle('profit', this._stats.net_pnl >= 0);
            pnlEl.parentElement.classList.toggle('loss', this._stats.net_pnl < 0);
        }

        Core.DOM.setText('#total-fees', this._stats.total_fees.toFixed(2));
    }

    switchTab(tab) {
        this._currentTab = tab;
        
        Core.DOM.toggleClass('#tab-history', 'active', tab === 'history');
        Core.DOM.toggleClass('#tab-active', 'active', tab === 'active');
        Core.DOM.toggle('#result-filter', tab === 'history', 'block');
        Core.DOM.toggle('#stats-row', tab === 'history', 'flex');
        
        this.render();
    }

    render() {
        if (this._currentTab === 'active') {
            this._renderActiveTrades();
        } else {
            this._renderHistoryTrades();
        }
    }

    _renderHistoryTrades() {
        let filtered = this._historyTrades;

        if (this._filters.search) {
            filtered = filtered.filter(t => t.symbol?.toUpperCase().includes(this._filters.search));
        }

        if (this._filters.result) {
            filtered = filtered.filter(t => t.result === this._filters.result);
        }

        if (!filtered?.length) {
            Core.DOM.setContent(this.container, `
                <div class="empty-state">
                    <div class="empty-state-icon">📭</div>
                    <div>No completed trades found</div>
                </div>
            `);
            return;
        }

        Core.DOM.setContent(this.container, `
            <table class="trades-table">
                <thead>
                    <tr>
                        <th>Exit Time</th>
                        <th>Symbol</th>
                        <th>Side</th>
                        <th>Entry</th>
                        <th>Exit</th>
                        <th>Qty</th>
                        <th>PnL</th>
                        <th>Net PnL</th>
                        <th>Fees</th>
                        <th>Result</th>
                        <th>Exit Reason</th>
                        <th>Duration</th>
                    </tr>
                </thead>
                <tbody>
                    ${filtered.map(trade => this._renderHistoryRow(trade)).join('')}
                </tbody>
            </table>
        `);
    }

    _renderHistoryRow(trade) {
        const exitTime = trade.exit_time ? new Date(trade.exit_time).toLocaleString() : '--';
        const sideClass = trade.side === 'LONG' ? 'side-long' : 'side-short';
        const pnlClass = trade.pnl >= 0 ? 'side-long' : 'side-short';
        const netPnlClass = trade.net_pnl >= 0 ? 'side-long' : 'side-short';
        const resultClass = trade.result === 'WIN' ? 'result-win' : 'result-loss';
        const partialBadge = trade.is_partial ? '<span class="partial-badge">PARTIAL</span>' : '';

        return `
            <tr>
                <td class="mono">${exitTime}</td>
                <td><strong>${trade.symbol || '--'}</strong>${partialBadge}</td>
                <td class="${sideClass}">${trade.side}</td>
                <td class="mono">${Core.Formatters.price(trade.entry_price)}</td>
                <td class="mono">${Core.Formatters.price(trade.exit_price)}</td>
                <td class="mono">${this._formatQty(trade.quantity)}</td>
                <td class="mono ${pnlClass}">${trade.pnl >= 0 ? '+' : ''}${trade.pnl.toFixed(2)}</td>
                <td class="mono ${netPnlClass}">${trade.net_pnl >= 0 ? '+' : ''}${trade.net_pnl.toFixed(2)}</td>
                <td class="mono">${trade.fees.toFixed(3)}</td>
                <td><span class="result-badge ${resultClass}">${trade.result}</span></td>
                <td class="exit-badge">${trade.exit_reason}</td>
                <td class="mono">${trade.duration}</td>
            </tr>
        `;
    }

    _renderActiveTrades() {
        let filtered = this._activeTrades;

        if (this._filters.search) {
            filtered = filtered.filter(t => {
                const symbol = t.symbol || t.pair || '';
                return symbol.toUpperCase().includes(this._filters.search);
            });
        }

        if (!filtered?.length) {
            Core.DOM.setContent(this.container, `
                <div class="empty-state">
                    <div class="empty-state-icon">📭</div>
                    <div>No active trades${this._filters.search ? ` matching "${this._filters.search}"` : ''}</div>
                </div>
            `);
            return;
        }

        Core.DOM.setContent(this.container, `
            <table class="trades-table">
                <thead>
                    <tr>
                        <th>Time</th>
                        <th>Symbol</th>
                        <th>Direction</th>
                        <th>Entry</th>
                        <th>Quantity</th>
                        <th>Stop Loss</th>
                        <th>Take Profit</th>
                        <th>Zone Type</th>
                    </tr>
                </thead>
                <tbody>
                    ${filtered.map(trade => this._renderActiveRow(trade)).join('')}
                </tbody>
            </table>
        `);
    }

    _renderActiveRow(trade) {
        const time = trade.created_at ? new Date(trade.created_at).toLocaleString() : '--';
        const direction = (trade.direction || trade.side || 'long').toLowerCase();
        const dirClass = direction === 'long' || direction === 'buy' ? 'side-long' : 'side-short';
        const dirLabel = direction === 'long' || direction === 'buy' ? 'LONG' : 'SHORT';

        return `
            <tr>
                <td class="mono">${time}</td>
                <td><strong>${trade.symbol || trade.pair || '--'}</strong></td>
                <td class="${dirClass}">${dirLabel}</td>
                <td class="mono">${Core.Formatters.price(trade.entry)}</td>
                <td class="mono">${this._formatQty(trade.quantity)}</td>
                <td class="mono side-short">${Core.Formatters.price(trade.original_sl)}</td>
                <td class="mono side-long">${Core.Formatters.price(trade.original_tp)}</td>
                <td>${trade.entry_zone_type || '--'}</td>
            </tr>
        `;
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
function switchTab(tab) {
    tradesPage.switchTab(tab);
}

// Initialize
let tradesPage;

document.addEventListener('DOMContentLoaded', async () => {
    tradesPage = new TradesPage();
    await tradesPage.init();
});

window.switchTab = switchTab;
