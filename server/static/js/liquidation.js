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
    const watchlist = allData.filter(d => d.has_watchlist).length;
    const inzone = allData.filter(d => isPriceInZone(d)).length;
    const lftbos = allData.filter(d => d.has_lftbos).length;

    document.getElementById('total-count').textContent = allData.length;
    document.getElementById('watchlist-count').textContent = watchlist;
    document.getElementById('inzone-count').textContent = inzone;
    document.getElementById('bullish-count').textContent = bullish;
    document.getElementById('bearish-count').textContent = bearish;
    document.getElementById('ranged-count').textContent = ranged;
    
    const lftbosCountEl = document.getElementById('lftbos-count');
    if (lftbosCountEl) {
        lftbosCountEl.textContent = lftbos;
    }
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
    document.getElementById('tab-lftbos').classList.toggle('active', tab === 'lftbos');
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
    const lftbosOnly = document.getElementById('tab-lftbos').classList.contains('active');
    const content = document.getElementById('content');

    let filtered = allData;
    
    if (watchlistOnly) {
        filtered = filtered.filter(d => d.has_watchlist);
    }
    
    if (inzoneOnly) {
        filtered = filtered.filter(d => isPriceInZone(d));
    }
    
    if (lftbosOnly) {
        filtered = filtered.filter(d => d.has_lftbos);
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
    const hasWatchlist = data.has_watchlist || false;
    const watchlistEntry = data.watchlist_entry || '';
    const hasLFTBOS = data.has_lftbos || false;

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
        const badgeClass = watchlistEntry === 'FVG' ? 'fvg' : watchlistEntry === 'OB' ? 'ob' : 'choch';
        watchlistBadge = `<span class="entry-badge ${badgeClass}">${watchlistEntry}</span>`;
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
                    <button class="btn-table ${hasLFTBOS ? 'btn-lftbos' : ''}" onclick="showBOSLevels('${data.symbol}')" ${hasLFTBOS ? '' : 'disabled'}>LTF BOS</button>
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
    window.location.href = `/chart?symbol=${symbol}`;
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

async function showBOSLevels(symbol) {
    const modal = document.getElementById('zones-modal');
    const title = document.getElementById('modal-title');
    const body = document.getElementById('modal-body');

    title.textContent = `${symbol} LTF BOS Levels`;
    body.innerHTML = '<div class="loading-spinner"><div class="spinner"></div></div>';
    modal.classList.add('active');

    try {
        const res = await fetchWithExchange(`/api/liquidation/lftbos?symbol=${symbol}`);
        if (!res.ok) throw new Error('Failed to fetch LFT BOS data');
        const data = await res.json();

        const bosLevels = data.bos_levels || [];
        const internalLevels = data.internal_levels || [];

        if (bosLevels.length === 0) {
            body.innerHTML = `
                <div class="empty-state">
                    <div>No BOS levels found</div>
                    <p style="margin-top: 0.5rem; font-size: 0.75rem; color: var(--text-muted);">
                        Direction: ${data.direction || 'unknown'}<br>
                        Timeframe: ${data.timeframe || 'unknown'}<br>
                        Candles analyzed: ${data.candles_used || 0}
                    </p>
                </div>
            `;
            return;
        }

        let currentIndex = 0;

        function renderBOSLevel(index) {
            const bos = bosLevels[index];
            const timestamp = new Date(bos.timestamp * 1000).toLocaleString();
            
            body.innerHTML = `
                <div style="margin-bottom: 1rem; padding: 0.75rem; background: var(--bg-secondary); border-radius: 0.5rem;">
                    <div style="display: flex; justify-content: space-between; font-size: 0.75rem; color: var(--text-muted);">
                        <span>Direction: <strong style="color: var(--text-primary);">${data.direction}</strong></span>
                        <span>Timeframe: <strong style="color: var(--text-primary);">${data.timeframe}</strong></span>
                    </div>
                    <div style="display: flex; justify-content: space-between; font-size: 0.75rem; color: var(--text-muted); margin-top: 0.25rem;">
                        <span>Internal Level: <strong style="color: var(--warning);">${formatPrice(data.internal_level)}</strong></span>
                        <span>Candles: <strong style="color: var(--text-primary);">${data.candles_used}</strong></span>
                    </div>
                </div>
                <div style="text-align: center; margin-bottom: 1rem;">
                    <span style="font-size: 0.875rem; color: var(--text-muted);">
                        BOS ${index + 1} of ${bosLevels.length}
                    </span>
                </div>
                <div class="zone-item" style="flex-direction: column; gap: 0.75rem; padding: 1rem;">
                    <div style="display: flex; justify-content: space-between; width: 100%;">
                        <span style="color: var(--text-muted);">Swing Level:</span>
                        <span class="table-value" style="color: var(--warning);">${formatPrice(bos.price)}</span>
                    </div>
                    <div style="display: flex; justify-content: space-between; width: 100%;">
                        <span style="color: var(--text-muted);">BOS Close:</span>
                        <span class="table-value">${formatPrice(bos.bos_price)}</span>
                    </div>
                    <div style="display: flex; justify-content: space-between; width: 100%;">
                        <span style="color: var(--text-muted);">Candle Index:</span>
                        <span class="table-value">${bos.index}</span>
                    </div>
                    <div style="display: flex; justify-content: space-between; width: 100%;">
                        <span style="color: var(--text-muted);">Time:</span>
                        <span class="table-value" style="font-size: 0.75rem;">${timestamp}</span>
                    </div>
                </div>
                <div style="display: flex; justify-content: center; gap: 1rem; margin-top: 1.5rem;">
                    <button class="btn-table" onclick="navigateBOS(-1)" ${index === 0 ? 'disabled' : ''}>← Previous</button>
                    <button class="btn-table" onclick="navigateBOS(1)" ${index === bosLevels.length - 1 ? 'disabled' : ''}>Next →</button>
                </div>
                <div style="margin-top: 1.5rem; padding-top: 1rem; border-top: 1px solid var(--border-color);">
                    <div style="font-size: 0.75rem; color: var(--text-muted); margin-bottom: 0.5rem;">All BOS Levels:</div>
                    <div style="display: flex; flex-wrap: wrap; gap: 0.5rem;">
                        ${bosLevels.map((b, i) => `
                            <button class="btn-table ${i === index ? 'active' : ''}" 
                                    onclick="selectBOS(${i})"
                                    style="${i === index ? 'background: var(--success); color: white; border-color: var(--success);' : ''}">
                                ${formatPrice(b.price)}
                            </button>
                        `).join('')}
                    </div>
                </div>
                ${internalLevels.length > 0 ? `
                <div style="margin-top: 1rem; padding-top: 1rem; border-top: 1px solid var(--border-color);">
                    <div style="font-size: 0.75rem; color: var(--text-muted); margin-bottom: 0.5rem;">Internal Levels (${internalLevels.length}):</div>
                    <div style="display: flex; flex-wrap: wrap; gap: 0.5rem;">
                        ${internalLevels.map(il => `
                            <span class="entry-badge" style="background: rgba(255, 193, 7, 0.2); color: var(--warning);">
                                ${formatPrice(il.price)}
                            </span>
                        `).join('')}
                    </div>
                </div>
                ` : ''}
            `;
        }

        window.navigateBOS = function(delta) {
            currentIndex = Math.max(0, Math.min(bosLevels.length - 1, currentIndex + delta));
            renderBOSLevel(currentIndex);
        };

        window.selectBOS = function(index) {
            currentIndex = index;
            renderBOSLevel(currentIndex);
        };

        renderBOSLevel(0);

    } catch (err) {
        console.error(err);
        body.innerHTML = '<div class="empty-state">Failed to load BOS levels</div>';
    }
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
