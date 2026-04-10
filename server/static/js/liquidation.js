/**
 * Liquidation Page - Displays liquidation zones and watchlist data
 */

class LiquidationPage extends Core.Component {
    constructor() {
        super('#content');
        
        this._data = [];
        this._currentTab = 'all';
        this._filters = {
            direction: '',
            search: '',
        };
        
        this._modal = new ZonesModal();
    }

    async init() {
        await ExchangeManager.getInstance().init();
        new ExchangeSelector('#exchange-selector-container').mount();
        
        this._bindPageEvents();
        await this.loadData();
    }

    _bindPageEvents() {
        Core.DOM.$('#direction-filter')?.addEventListener('change', () => {
            this._filters.direction = Core.DOM.$('#direction-filter').value;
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
            const res = await fetchWithExchange('/api/liquidation/all');
            if (!res.ok) throw new Error('Failed to fetch');
            
            this._data = await res.json();
            this._updateStats();
            this.render();
            this._setConnectionStatus(true);
        } catch (err) {
            console.error(err);
            this._setConnectionStatus(false);
            this._showError('Unable to connect to Redis', 
                'Make sure the liquidation service is running and Redis is accessible.');
        }
    }

    _showLoading() {
        Core.DOM.setContent(this.container, `
            <div class="loading-spinner"><div class="spinner"></div></div>
        `);
    }

    _showError(title, message) {
        Core.DOM.setContent(this.container, `
            <div class="empty-state">
                <div class="empty-state-icon">📡</div>
                <div>${title}</div>
                <p style="margin-top: 0.5rem; font-size: 0.875rem;">${message}</p>
            </div>
        `);
    }

    _setConnectionStatus(connected) {
        Core.DOM.setText('#status-text', connected ? 'Connected' : 'Offline');
        Core.DOM.toggleClass('#connection-status', 'offline', !connected);
    }

    _updateStats() {
        const bullish = this._data.filter(d => this._getDirection(d) === 'bullish').length;
        const bearish = this._data.filter(d => this._getDirection(d) === 'bearish').length;
        const ranged = this._data.filter(d => this._getDirection(d) === 'ranged').length;
        const watchlist = this._data.filter(d => d.has_choch).length;
        const inzone = this._data.filter(d => this._isPriceInZone(d)).length;

        Core.DOM.setText('#total-count', this._data.length);
        Core.DOM.setText('#watchlist-count', watchlist);
        Core.DOM.setText('#inzone-count', inzone);
        Core.DOM.setText('#bullish-count', bullish);
        Core.DOM.setText('#bearish-count', bearish);
        Core.DOM.setText('#ranged-count', ranged);
    }

    _getDirection(data) {
        if (!data.direction) return 'ranged';
        if (typeof data.direction === 'string') return data.direction.toLowerCase();
        if (typeof data.direction === 'object' && data.direction.direction) {
            return data.direction.direction.toLowerCase();
        }
        return 'ranged';
    }

    _isPriceInZone(data) {
        const price = data.current_price || 0;
        const zones = data.liquidation_zones || [];
        if (price === 0 || zones.length === 0) return false;

        return zones.some(zone => price >= zone.low && price <= zone.high);
    }

    switchTab(tab) {
        this._currentTab = tab;
        
        Core.DOM.toggleClass('#tab-all', 'active', tab === 'all');
        Core.DOM.toggleClass('#tab-watchlist', 'active', tab === 'watchlist');
        Core.DOM.toggleClass('#tab-inzone', 'active', tab === 'inzone');
        
        this.render();
    }

    render() {
        let filtered = this._data;

        if (this._currentTab === 'watchlist') {
            filtered = filtered.filter(d => d.has_choch);
        } else if (this._currentTab === 'inzone') {
            filtered = filtered.filter(d => this._isPriceInZone(d));
        }

        if (this._filters.search) {
            filtered = filtered.filter(d => d.symbol?.toUpperCase().includes(this._filters.search));
        }

        if (this._filters.direction) {
            filtered = filtered.filter(d => this._getDirection(d) === this._filters.direction);
        }

        if (filtered.length === 0) {
            Core.DOM.setContent(this.container, `
                <div class="empty-state">
                    <div class="empty-state-icon">📭</div>
                    <div>No liquidation data found</div>
                </div>
            `);
            return;
        }

        Core.DOM.setContent(this.container, `
            <div class="table-card">
                <table class="symbols-table">
                    <thead>
                        <tr>
                            <th>Symbol</th>
                            <th>Direction</th>
                            <th>Price</th>
                            <th>Support</th>
                            <th>Resistance</th>
                            <th>Zones</th>
                            <th>Watchlist</th>
                            <th>Actions</th>
                        </tr>
                    </thead>
                    <tbody>
                        ${filtered.map(data => this._renderRow(data)).join('')}
                    </tbody>
                </table>
            </div>
        `);
    }

    _renderRow(data) {
        const direction = this._getDirection(data);
        const zones = data.liquidation_zones || [];
        const price = data.current_price || 0;
        const nearestSupport = data.nearest_support;
        const nearestResistance = data.nearest_resistance;

        const supportDist = nearestSupport ? nearestSupport.distance_pct.toFixed(2) + '%' : '--';
        const resistanceDist = nearestResistance ? nearestResistance.distance_pct.toFixed(2) + '%' : '--';

        const watchlistBadge = this._getWatchlistBadge(data);
        const directionIcon = direction === 'bullish' ? '↑' : direction === 'bearish' ? '↓' : '↔';

        return `
            <tr>
                <td><span class="symbol-name">${data.symbol}</span></td>
                <td>
                    <span class="direction-badge ${direction}">
                        ${directionIcon} ${direction}
                    </span>
                </td>
                <td><span class="table-value">${Core.Formatters.price(price)}</span></td>
                <td><span class="table-value positive">${supportDist}</span></td>
                <td><span class="table-value negative">${resistanceDist}</span></td>
                <td><span class="table-value">${zones.length}</span></td>
                <td>${watchlistBadge}</td>
                <td>
                    <div class="table-actions">
                        <button class="btn-table" onclick="liquidationPage.openChart('${data.symbol}')">Chart</button>
                        <button class="btn-table" onclick="liquidationPage.showZones('${data.symbol}')">Zones</button>
                    </div>
                </td>
            </tr>
        `;
    }

    _getWatchlistBadge(data) {
        if (!data.has_choch) return '-';

        const entry = data.watchlist_entry || '';
        if (!entry) return '<span class="table-value positive symbol">✓</span>';

        const badgeMap = {
            'volume_rejection': { text: 'Vol Reject', class: 'volume-rejection' },
            'Volume Rejection': { text: 'Vol Reject', class: 'volume-rejection' },
            'volume_profile': { text: 'Vol Profile', class: 'volume-profile' },
            'Volume Profile': { text: 'Vol Profile', class: 'volume-profile' },
            'FVG': { text: 'FVG', class: 'fvg' },
            'OB': { text: 'OB', class: 'ob' },
            'CHOCH': { text: 'CHOCH', class: 'structure-break' },
            'structure_break': { text: 'CHOCH', class: 'structure-break' },
            'Change of Character': { text: 'CHOCH', class: 'structure-break' },
            'liquidity_sweep': { text: 'Liq Sweep', class: 'liquidity-sweep' },
            'Liquidity Sweep': { text: 'Liq Sweep', class: 'liquidity-sweep' },
        };

        const badge = badgeMap[entry] || { text: entry, class: 'watchlist' };
        return `<span class="entry-badge ${badge.class}">${badge.text}</span>`;
    }

    openChart(symbol) {
        window.location.href = ExchangeManager.getInstance().appendToUrl(`/chart?symbol=${symbol}`);
    }

    showZones(symbol) {
        const data = this._data.find(d => d.symbol === symbol);
        if (data) {
            this._modal.show(data);
        }
    }
}

/**
 * Zones Modal Component
 */

class ZonesModal {
    constructor() {
        this._modal = Core.DOM.$('#zones-modal');
        this._bindEvents();
    }

    _bindEvents() {
        document.addEventListener('keydown', e => {
            if (e.key === 'Escape') this.hide();
        });

        this._modal?.addEventListener('click', e => {
            if (e.target.classList.contains('modal-overlay')) this.hide();
        });
    }

    show(data) {
        const zones = data.liquidation_zones || [];
        const currentPrice = data.current_price || 0;

        Core.DOM.setText('#modal-title', `${data.symbol} Liquidation Zones (${zones.length})`);

        if (zones.length === 0) {
            Core.DOM.setContent('#modal-body', '<div class="empty-state">No zones found</div>');
        } else {
            Core.DOM.setContent('#modal-body', `
                <div class="zones-list">
                    ${zones.map(zone => this._renderZone(zone, currentPrice)).join('')}
                </div>
            `);
        }

        this._modal?.classList.add('active');
    }

    hide() {
        this._modal?.classList.remove('active');
    }

    _renderZone(zone, currentPrice) {
        const zoneType = zone.type || 'Zone';
        const isSupport = zoneType.includes('support');
        const origin = zone.origin || 'SWING';

        let distPct = 0;
        if (currentPrice > 0) {
            distPct = isSupport
                ? ((currentPrice - zone.high) / currentPrice) * 100
                : ((zone.low - currentPrice) / currentPrice) * 100;
        }

        return `
            <div class="zone-item">
                <div class="zone-header">
                    <span class="zone-type ${isSupport ? 'support' : 'resistance'}">${zoneType}</span>
                    <span class="zone-origin">${origin}</span>
                    <span class="zone-distance ${distPct >= 0 ? 'positive' : 'negative'}">
                        ${distPct >= 0 ? '+' : ''}${distPct.toFixed(2)}%
                    </span>
                </div>
                <div class="zone-range">
                    ${Core.Formatters.price(zone.low)} - ${Core.Formatters.price(zone.high)}
                </div>
                ${zone.size_percent ? `<div class="zone-size">Size: ${zone.size_percent.toFixed(2)}%</div>` : ''}
            </div>
        `;
    }
}

// Global functions for HTML event handlers
function switchTab(tab) {
    liquidationPage.switchTab(tab);
}

function closeModal() {
    liquidationPage._modal.hide();
}

// Initialize
let liquidationPage;

document.addEventListener('DOMContentLoaded', async () => {
    liquidationPage = new LiquidationPage();
    await liquidationPage.init();
});

window.switchTab = switchTab;
window.closeModal = closeModal;
