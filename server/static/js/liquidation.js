let allData = [];

async function loadData() {
    const content = document.getElementById('content');
    content.innerHTML = '<div class="loading-spinner"><div class="spinner"></div></div>';

    try {
        const res = await fetchWithExchange('/api/liquidation/all');
        if (!res.ok) throw new Error('Failed to fetch');
        allData = await res.json();

        updateStats();
        renderCards();

        document.getElementById('status-text').textContent = 'Connected';
        document.getElementById('connection-status').classList.remove('offline');
    } catch (err) {
        console.error(err);
        document.getElementById('status-text').textContent = 'Offline';
        document.getElementById('connection-status').classList.add('offline');
        content.innerHTML = `
            <div class="empty-state">
                <div class="empty-state-icon">📡</div>
                <div>Unable to connect to Redis</div>
                <p style="margin-top: 0.5rem; font-size: 0.875rem;">
                    Make sure the liquidation service is running and Redis is accessible.
                </p>
            </div>
        `;
    }
}

function updateStats() {
    const bullish = allData.filter(d => getDirection(d) === 'bullish').length;
    const bearish = allData.filter(d => getDirection(d) === 'bearish').length;
    const ranged = allData.filter(d => getDirection(d) === 'ranged').length;
    const watchlist = allData.filter(d => d.has_choch).length;
    const inzone = allData.filter(d => isPriceInZone(d)).length;

    document.getElementById('total-count').textContent = allData.length;
    document.getElementById('watchlist-count').textContent = watchlist;
    document.getElementById('inzone-count').textContent = inzone;
    document.getElementById('bullish-count').textContent = bullish;
    document.getElementById('bearish-count').textContent = bearish;
    document.getElementById('ranged-count').textContent = ranged;
}

function isPriceInZone(data) {
    const price = data.current_price || 0;
    const zones = data.liquidation_zones || [];
    if (price === 0 || zones.length === 0) return false;
    
    for (const zone of zones) {
        if (price >= zone.low && price <= zone.high) {
            return true;
        }
    }
    return false;
}

function switchTab(tab) {
    document.getElementById('tab-all').classList.toggle('active', tab === 'all');
    document.getElementById('tab-watchlist').classList.toggle('active', tab === 'watchlist');
    document.getElementById('tab-inzone').classList.toggle('active', tab === 'inzone');
    renderCards();
}

function getDirection(data) {
    if (!data.direction) return 'ranged';
    if (typeof data.direction === 'string') return data.direction.toLowerCase();
    if (typeof data.direction === 'object' && data.direction.direction) {
        return data.direction.direction.toLowerCase();
    }
    return 'ranged';
}

function renderCards() {
    const filter = document.getElementById('direction-filter').value;
    const search = document.getElementById('search-input').value.toUpperCase().trim();
    const watchlistOnly = document.getElementById('tab-watchlist').classList.contains('active');
    const inzoneOnly = document.getElementById('tab-inzone').classList.contains('active');
    const content = document.getElementById('content');

    let filtered = allData;

    if (watchlistOnly) {
        filtered = filtered.filter(d => d.has_choch);
    }
    
    if (inzoneOnly) {
        filtered = filtered.filter(d => isPriceInZone(d));
    }
    
    if (search) {
        filtered = filtered.filter(d => d.symbol && d.symbol.toUpperCase().includes(search));
    }
    
    if (filter) {
        filtered = filtered.filter(d => getDirection(d) === filter);
    }

    if (filtered.length === 0) {
        content.innerHTML = `
            <div class="empty-state">
                <div class="empty-state-icon">📭</div>
                <div>No liquidation data found</div>
            </div>
        `;
        return;
    }

    const html = `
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
                ${filtered.map(data => renderRow(data)).join('')}
            </tbody>
        </table>
        </div>
    `;
    content.innerHTML = html;
}

function renderRow(data) {
    const direction = getDirection(data);
    const zones = data.liquidation_zones || [];
    const price = data.current_price || 0;
    const nearestSupport = data.nearest_support;
    const nearestResistance = data.nearest_resistance;
    const hasWatchlist = data.has_choch || false;
    const watchlistEntry = data.watchlist_entry || '';

    let supportDist = '--';
    let resistanceDist = '--';

    if (nearestSupport) {
        supportDist = nearestSupport.distance_pct.toFixed(2) + '%';
    }
    if (nearestResistance) {
        resistanceDist = nearestResistance.distance_pct.toFixed(2) + '%';
    }

    let watchlistBadge = '-';
    if (hasWatchlist && watchlistEntry) {
        // Show the entry type (FVG, OB, or algorithm like structure_break/liquidity_sweep)
        let displayText = watchlistEntry;
        let badgeClass = 'watchlist';
        
        if (watchlistEntry === 'volume_rejection' || watchlistEntry === 'Volume Rejection') {
            displayText = 'Vol Reject';
            badgeClass = 'volume-rejection';
        } else if (watchlistEntry === 'volume_profile' || watchlistEntry === 'Volume Profile') {
            displayText = 'Vol Profile';
            badgeClass = 'volume-profile';
        } else if (watchlistEntry === 'FVG') {
            badgeClass = 'fvg';
        } else if (watchlistEntry === 'OB') {
            badgeClass = 'ob';
        } else if (watchlistEntry === 'CHOCH' || watchlistEntry === 'structure_break' || watchlistEntry === 'Change of Character') {
            displayText = 'CHOCH';
            badgeClass = 'structure-break';
        } else if (watchlistEntry === 'liquidity_sweep' || watchlistEntry === 'Liquidity Sweep') {
            displayText = 'Liq Sweep';
            badgeClass = 'liquidity-sweep';
        }
        
        watchlistBadge = `<span class="entry-badge ${badgeClass}">${displayText}</span>`;
    } else if (hasWatchlist) {
        watchlistBadge = '<span class="table-value positive symbol">✓</span>';
    }

    return `
        <tr>
            <td><span class="symbol-name">${data.symbol}</span></td>
            <td>
                <span class="direction-badge ${direction}">
                    ${direction === 'bullish' ? '↑' : direction === 'bearish' ? '↓' : '↔'}
                    ${direction}
                </span>
            </td>
            <td><span class="table-value">${formatPrice(price)}</span></td>
            <td><span class="table-value positive">${supportDist}</span></td>
            <td><span class="table-value negative">${resistanceDist}</span></td>
            <td><span class="table-value">${zones.length}</span></td>
            <td>${watchlistBadge}</td>
            <td>
                <div class="table-actions">
                    <button class="btn-table" onclick="openChart('${data.symbol}')">Chart</button>
                    <button class="btn-table" onclick="showZones('${data.symbol}')">Zones</button>
                </div>
            </td>
        </tr>
    `;
}

function formatPrice(price) {
    if (!price) return '--';
    if (price < 0.01) return price.toFixed(6);
    if (price < 1) return price.toFixed(4);
    if (price < 100) return price.toFixed(3);
    return price.toFixed(2);
}

function openChart(symbol) {
    // Preserve current exchange selection when navigating.
    window.location.href = ExchangeManager.appendToUrl(`/chart?symbol=${symbol}`);
}

function showZones(symbol) {
    const data = allData.find(d => d.symbol === symbol);
    if (!data) return;

    const zones = data.liquidation_zones || [];
    const modal = document.getElementById('zones-modal');
    const title = document.getElementById('modal-title');
    const body = document.getElementById('modal-body');
    const currentPrice = data.current_price || 0;

    title.textContent = `${symbol} Liquidation Zones (${zones.length})`;

    if (zones.length === 0) {
        body.innerHTML = '<div class="empty-state">No zones found</div>';
    } else {
        body.innerHTML = `
            <div class="zones-list">
                ${zones.map((zone, idx) => {
                    const zoneType = zone.type || 'Zone';
                    const isSupport = zoneType.includes('support');
                    const origin = zone.origin || 'SWING';
                    
                    // Calculate distance from current price
                    let distPct = 0;
                    if (currentPrice > 0) {
                        if (isSupport) {
                            distPct = ((currentPrice - zone.high) / currentPrice) * 100;
                        } else {
                            distPct = ((zone.low - currentPrice) / currentPrice) * 100;
                        }
                    }
                    
                    return `
                    <div class="zone-item">
                        <div class="zone-header">
                            <span class="zone-type ${isSupport ? 'support' : 'resistance'}">
                                ${zoneType}
                            </span>
                            <span class="zone-origin">${origin}</span>
                            <span class="zone-distance ${distPct >= 0 ? 'positive' : 'negative'}">
                                ${distPct >= 0 ? '+' : ''}${distPct.toFixed(2)}%
                            </span>
                        </div>
                        <div class="zone-range">
                            ${formatPrice(zone.low)} - ${formatPrice(zone.high)}
                        </div>
                        ${zone.size_percent ? `<div class="zone-size">Size: ${zone.size_percent.toFixed(2)}%</div>` : ''}
                    </div>
                `}).join('')}
            </div>
        `;
    }

    modal.classList.add('active');
}

function closeModal() {
    document.getElementById('zones-modal').classList.remove('active');
}

document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape') closeModal();
});

document.getElementById('zones-modal').addEventListener('click', (e) => {
    if (e.target.classList.contains('modal-overlay')) closeModal();
});

document.getElementById('direction-filter').addEventListener('change', renderCards);
document.getElementById('search-input').addEventListener('input', renderCards);

document.addEventListener('DOMContentLoaded', async () => {
    await ExchangeManager.init();
    ExchangeManager.renderSelector('exchange-selector-container');
    loadData();
});
