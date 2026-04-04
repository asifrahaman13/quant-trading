let chart = null;
let candleSeries = null;
let volumeSeries = null;
let liquidationZones = [];
let zoneSeriesList = [];

let showZones = false;
let showTargets = false;
let showWatchlist = true;
let showMarketStructure = false;
let showBOS = false;
let showOMBOS = false;
let showExecution = false;
let showSessions = false;
let showFootprint = false;
let showVolumeProfile = false;
let activeZoneFilters = new Set(['OTE', 'OB', 'FVG', 'SWING', 'EQH', 'EQL']);
let showFVG = true;
let showOB = true;
let showPOI = true;
let sessionSeriesList = [];
let footprintOverlay = null;
let binanceFootprintData = [];

// Auto-refresh state
let autoRefreshInterval = null;
let lastCandleTime = 0;

// Historical data loading state
let isLoadingHistory = false;
let oldestCandleTime = 0;
let allCandles = [];
let hasMoreHistory = true;

function toggleFilterPill(btn) {
    btn.classList.toggle('active');
    const group = btn.dataset.filter;
    if (group === 'zone') {
        activeZoneFilters = new Set();
        document.querySelectorAll('#zone-filters .filter-pill.active').forEach(b => activeZoneFilters.add(b.dataset.value));
    } else if (group === 'watchlist') {
        document.querySelectorAll('#watchlist-filters .filter-pill').forEach(b => {
            const on = b.classList.contains('active');
            if (b.dataset.value === 'fvg') showFVG = on;
            else if (b.dataset.value === 'ob') showOB = on;
            else if (b.dataset.value === 'poi') showPOI = on;
        });
    }
    loadChart();
}

function toggleOverlay(type) {
    if (type === 'zones') {
        showZones = !showZones;
        document.getElementById('toggle-zones').classList.toggle('active', showZones);
        document.getElementById('zone-filters').style.display = showZones ? 'flex' : 'none';
        document.getElementById('legend-support').style.display = showZones ? 'flex' : 'none';
        document.getElementById('legend-resistance').style.display = showZones ? 'flex' : 'none';
    } else if (type === 'targets') {
        showTargets = !showTargets;
        document.getElementById('toggle-targets').classList.toggle('active', showTargets);
        document.getElementById('legend-bsl').style.display = showTargets ? 'flex' : 'none';
        document.getElementById('legend-ssl').style.display = showTargets ? 'flex' : 'none';
    } else if (type === 'watchlist') {
        showWatchlist = !showWatchlist;
        document.getElementById('toggle-watchlist').classList.toggle('active', showWatchlist);
        document.getElementById('watchlist-filters').style.display = showWatchlist ? 'flex' : 'none';
        document.getElementById('legend-fvg').style.display = showWatchlist ? 'flex' : 'none';
        document.getElementById('legend-ob').style.display = showWatchlist ? 'flex' : 'none';
    } else if (type === 'marketstructure') {
        showMarketStructure = !showMarketStructure;
        document.getElementById('toggle-marketstructure').classList.toggle('active', showMarketStructure);
        document.getElementById('legend-ms-swing').style.display = showMarketStructure ? 'flex' : 'none';
        document.getElementById('legend-ms-bos').style.display = showMarketStructure ? 'flex' : 'none';
        document.getElementById('legend-ms-choch').style.display = showMarketStructure ? 'flex' : 'none';
    } else if (type === 'bos') {
        showBOS = !showBOS;
        document.getElementById('toggle-bos').classList.toggle('active', showBOS);
        document.getElementById('legend-bos').style.display = showBOS ? 'flex' : 'none';
    } else if (type === 'ombos') {
        showOMBOS = !showOMBOS;
        document.getElementById('toggle-ombos').classList.toggle('active', showOMBOS);
        document.getElementById('legend-ombos-entry').style.display = showOMBOS ? 'flex' : 'none';
        document.getElementById('legend-ombos-bos').style.display = showOMBOS ? 'flex' : 'none';
        document.getElementById('legend-ombos-internal').style.display = showOMBOS ? 'flex' : 'none';
    } else if (type === 'execution') {
        showExecution = !showExecution;
        document.getElementById('toggle-execution').classList.toggle('active', showExecution);
        document.getElementById('legend-execution-bos').style.display = showExecution ? 'flex' : 'none';
        document.getElementById('legend-execution-internal').style.display = showExecution ? 'flex' : 'none';
        document.getElementById('legend-execution-choch').style.display = showExecution ? 'flex' : 'none';
        document.getElementById('legend-execution-sl').style.display = showExecution ? 'flex' : 'none';
        document.getElementById('legend-execution-sweep').style.display = showExecution ? 'flex' : 'none';
        document.getElementById('legend-execution-ls-int').style.display = showExecution ? 'flex' : 'none';
        
        // When execution is toggled ON, switch to the execution timeframe (LTF)
        if (showExecution) {
            switchToExecutionTimeframe();
        }
    } else if (type === 'sessions') {
        showSessions = !showSessions;
        document.getElementById('toggle-sessions').classList.toggle('active', showSessions);
        document.getElementById('legend-session-asia').style.display = showSessions ? 'flex' : 'none';
        document.getElementById('legend-session-london').style.display = showSessions ? 'flex' : 'none';
        document.getElementById('legend-session-newyork').style.display = showSessions ? 'flex' : 'none';
    } else if (type === 'footprint') {
        showFootprint = !showFootprint;
        const btn = document.getElementById('toggle-footprint');
        if (btn) btn.classList.toggle('active', showFootprint);
        
        if (showFootprint) {
            // Hide the candlestick chart, show footprint
            hideMainChart();
            loadFootprintData();
        } else {
            // Show candlestick chart again
            showMainChart();
            clearFootprintOverlay();
        }
        return; // Don't call loadChart when toggling footprint
    } else if (type === 'volumeprofile') {
        showVolumeProfile = !showVolumeProfile;
        const btn = document.getElementById('toggle-volumeprofile');
        if (btn) btn.classList.toggle('active', showVolumeProfile);
        
        // Show/hide legend items
        const legendPoc = document.getElementById('legend-vp-poc');
        const legendVa = document.getElementById('legend-vp-va');
        const legendOutside = document.getElementById('legend-vp-outside');
        if (legendPoc) legendPoc.style.display = showVolumeProfile ? 'flex' : 'none';
        if (legendVa) legendVa.style.display = showVolumeProfile ? 'flex' : 'none';
        if (legendOutside) legendOutside.style.display = showVolumeProfile ? 'flex' : 'none';
        
        // Remove overlay if toggled off
        if (!showVolumeProfile) {
            removeVolumeProfileOverlays();
        }
    }
    loadChart();
}

// Switch chart to execution timeframe (LTF) when execution toggle is enabled
async function switchToExecutionTimeframe() {
    const symbol = document.getElementById('symbol').value;
    if (!symbol) return;
    
    try {
        const execRes = await fetchWithExchange(`/api/liquidation/execution?symbol=${symbol}`);
        const execData = execRes.ok ? await execRes.json() : null;
        
        if (execData && execData.timeframe) {
            const timeframeSelect = document.getElementById('timeframe');
            const execTimeframe = execData.timeframe;
            
            // Check if the execution timeframe exists in the dropdown
            const options = Array.from(timeframeSelect.options).map(o => o.value);
            if (options.includes(execTimeframe) && timeframeSelect.value !== execTimeframe) {
                console.log(`Switching to execution timeframe: ${execTimeframe}`);
                timeframeSelect.value = execTimeframe;
            }
        }
    } catch (e) {
        console.error('Failed to fetch execution timeframe:', e);
    }
}

// Trading Sessions in IST (India Standard Time = UTC+5:30)
// Asia:     5:30 AM - 11:30 AM IST (00:00 - 06:00 UTC)
// London:  11:30 AM - 14:30 PM IST (06:00 - 09:00 UTC)
// New York: 17:30 PM - 20:30 PM IST (12:00 - 15:00 UTC)
function drawTradingSessions(candles, firstTime, lastTime) {
    // Session times in UTC hours
    const sessions = [
        { name: 'Asia', startHour: 0, endHour: 6, color: 'rgba(147, 197, 253, 0.2)', borderColor: 'rgba(147, 197, 253, 0.6)' },
        { name: 'London', startHour: 6, endHour: 9, color: 'rgba(253, 224, 71, 0.2)', borderColor: 'rgba(253, 224, 71, 0.6)' },
        { name: 'NY', startHour: 12, endHour: 15, color: 'rgba(134, 239, 172, 0.2)', borderColor: 'rgba(134, 239, 172, 0.6)' }
    ];
    
    // Build a map of candle timestamps for quick lookup
    const candleMap = new Map();
    candles.forEach(c => candleMap.set(c.time, c));
    
    // Group candles by day and session
    const sessionBoxes = [];
    
    // Iterate through each day in the data range
    const startDate = new Date(firstTime * 1000);
    const endDate = new Date(lastTime * 1000);
    
    // Start from the beginning of the first day
    let currentDate = new Date(Date.UTC(startDate.getUTCFullYear(), startDate.getUTCMonth(), startDate.getUTCDate()));
    
    while (currentDate <= endDate) {
        sessions.forEach(session => {
            const sessionStart = new Date(currentDate);
            sessionStart.setUTCHours(session.startHour, 0, 0, 0);
            
            const sessionEnd = new Date(currentDate);
            sessionEnd.setUTCHours(session.endHour, 0, 0, 0);
            
            const startTs = Math.floor(sessionStart.getTime() / 1000);
            const endTs = Math.floor(sessionEnd.getTime() / 1000);
            
            // Only process if session overlaps with our data range
            if (endTs >= firstTime && startTs <= lastTime) {
                // Find candles within this session
                const sessionCandles = candles.filter(c => c.time >= startTs && c.time < endTs);
                
                if (sessionCandles.length > 0) {
                    // Calculate actual high/low for this session
                    let sessionHigh = -Infinity;
                    let sessionLow = Infinity;
                    
                    sessionCandles.forEach(c => {
                        if (c.high > sessionHigh) sessionHigh = c.high;
                        if (c.low < sessionLow) sessionLow = c.low;
                    });
                    
                    // Get actual start and end times from candles
                    const actualStart = sessionCandles[0].time;
                    const actualEnd = sessionCandles[sessionCandles.length - 1].time;
                    
                    sessionBoxes.push({
                        name: session.name,
                        startTime: actualStart,
                        endTime: actualEnd,
                        high: sessionHigh,
                        low: sessionLow,
                        color: session.color,
                        borderColor: session.borderColor
                    });
                }
            }
        });
        
        // Move to next day
        currentDate.setUTCDate(currentDate.getUTCDate() + 1);
    }
    
    // Draw each session box using baseline series
    sessionBoxes.forEach(box => {
        // Create a baseline series for the session box (fills from low to high)
        const sessionSeries = chart.addBaselineSeries({
            baseValue: { type: 'price', price: box.low },
            topLineColor: box.borderColor,
            topFillColor1: box.color,
            topFillColor2: box.color,
            bottomLineColor: box.borderColor,
            bottomFillColor1: box.color,
            bottomFillColor2: box.color,
            lineWidth: 1,
            priceLineVisible: false,
            lastValueVisible: false,
        });
        
        // Create data points for the session box top line
        const sessionData = [
            { time: box.startTime, value: box.high },
            { time: box.endTime, value: box.high }
        ];
        
        sessionSeries.setData(sessionData);
        sessionSeriesList.push(sessionSeries);
    });
}

function formatPrice(price) {
    if (!price) return '--';
    if (price < 0.01) return price.toFixed(6);
    if (price < 1) return price.toFixed(4);
    if (price < 100) return price.toFixed(3);
    return price.toFixed(2);
}

function updateInfoPanel(watchData, symbol) {
    const panel = document.getElementById('chart-info-panel');
    
    // Show panel if we have watchlist data
    const hasWatchData = watchData && watchData.symbol;
    
    if (!hasWatchData) { 
        panel.style.display = 'none'; 
        return; 
    }
    panel.style.display = 'block';
    
    document.getElementById('info-symbol').textContent = symbol;
    
    const htfDir = document.getElementById('info-htf-direction');
    const marketStructure = watchData.market_structure || '--';
    htfDir.textContent = marketStructure.toUpperCase();
    htfDir.className = 'info-panel-value ' + marketStructure;
    
    const tradeDir = document.getElementById('info-trade-direction');
    const direction = watchData.direction || '--';
    tradeDir.textContent = direction.toUpperCase();
    tradeDir.className = 'info-panel-value ' + direction;
    
    document.getElementById('info-zone-type').textContent = watchData.zone ? (watchData.zone.type || '--') : '--';
    document.getElementById('info-zone-range').textContent = watchData.zone ? `${formatPrice(watchData.zone.low)} - ${formatPrice(watchData.zone.high)}` : '--';
    
    const algoBadge = document.getElementById('info-algorithm');
    if (watchData.volume_rejection) {
        algoBadge.style.display = 'inline-block';
        algoBadge.textContent = 'Volume Rejection';
        algoBadge.className = 'info-badge volume-rejection';
    } else if (watchData.choch && watchData.choch.poi_zone && watchData.choch.poi_zone.algorithm) {
        const algo = watchData.choch.poi_zone.algorithm;
        algoBadge.style.display = 'inline-block';
        algoBadge.textContent = algo === 'structure_break' ? 'Structure Break' : algo === 'liquidity_sweep' ? 'Liquidity Sweep' : algo;
        algoBadge.className = 'info-badge ' + (algo === 'structure_break' ? 'structure-break' : algo === 'liquidity_sweep' ? 'liquidity-sweep' : '');
    } else { algoBadge.style.display = 'none'; }
    
    const chochRow = document.getElementById('info-choch-row');
    if (watchData.choch && watchData.choch.has_choch) {
        chochRow.style.display = 'flex';
        document.getElementById('info-choch-tf').textContent = (watchData.choch.timeframe || '--').toUpperCase();
    } else { chochRow.style.display = 'none'; }
    
    const bosRow = document.getElementById('info-bos-row');
    const bosLevels = watchData.choch?.bos_levels;
    const internalLevel = watchData.choch?.internal_level;
    const tradeDirection = watchData.direction;
    
    if (bosLevels && bosLevels.length > 0) {
        bosRow.style.display = 'flex';
        document.getElementById('info-bos-count').textContent = bosLevels.length;
        if (internalLevel && internalLevel > 0) {
            const isShort = tradeDirection === 'short' || tradeDirection === 'bearish';
            document.getElementById('info-bos-count').textContent = 
                `${bosLevels.length} (${isShort ? 'INT-H' : 'INT-L'}: ${formatPrice(internalLevel)})`;
        }
    } else { bosRow.style.display = 'none'; }
}

function initChart() {
    const container = document.getElementById('chart');
    chart = LightweightCharts.createChart(container, {
        layout: { background: { type: 'solid', color: '#0a0a0a' }, textColor: '#a1a1a1', fontFamily: 'Inter, sans-serif' },
        grid: { vertLines: { color: '#1a1a1a' }, horzLines: { color: '#1a1a1a' } },
        crosshair: { mode: LightweightCharts.CrosshairMode.Normal, vertLine: { color: '#525252', labelBackgroundColor: '#262626' }, horzLine: { color: '#525252', labelBackgroundColor: '#262626' } },
        rightPriceScale: { borderColor: '#262626', scaleMargins: { top: 0.1, bottom: 0.2 } },
        timeScale: { borderColor: '#262626', timeVisible: true, secondsVisible: false },
        localization: { timeFormatter: (timestamp) => {
            const date = new Date(timestamp * 1000);
            const istOffset = 5.5 * 60 * 60 * 1000;
            const istDate = new Date(date.getTime() + istOffset);
            const hours = istDate.getUTCHours().toString().padStart(2, '0');
            const minutes = istDate.getUTCMinutes().toString().padStart(2, '0');
            const day = istDate.getUTCDate();
            const months = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
            const month = months[istDate.getUTCMonth()];
            return `${day} ${month} ${hours}:${minutes}`;
        }},
    });

    candleSeries = chart.addCandlestickSeries({
        upColor: '#22c55e', downColor: '#ef4444', borderDownColor: '#ef4444', borderUpColor: '#22c55e', wickDownColor: '#ef4444', wickUpColor: '#22c55e',
    });

    // Add volume histogram series at the bottom
    volumeSeries = chart.addHistogramSeries({
        priceFormat: { type: 'volume' },
        priceScaleId: 'volume',
    });
    
    // Configure volume scale to be at the bottom (20% of chart height)
    chart.priceScale('volume').applyOptions({
        scaleMargins: { top: 0.85, bottom: 0 },
        borderVisible: false,
    });

    window.addEventListener('resize', () => { chart.applyOptions({ width: container.clientWidth, height: container.clientHeight }); });

    chart.subscribeCrosshairMove((param) => {
        const priceInfo = document.getElementById('price-info');
        if (param.time) {
            const data = param.seriesData.get(candleSeries);
            const volData = param.seriesData.get(volumeSeries);
            if (data) {
                const prec = window.currentPrecision || 2;
                const fp = (p) => p.toFixed(prec);
                const fv = (v) => {
                    if (v >= 1e9) return (v / 1e9).toFixed(2) + 'B';
                    if (v >= 1e6) return (v / 1e6).toFixed(2) + 'M';
                    if (v >= 1e3) return (v / 1e3).toFixed(2) + 'K';
                    return v.toFixed(2);
                };
                let html = `<span><span class="label">O</span> ${fp(data.open)}</span><span><span class="label">H</span> ${fp(data.high)}</span><span><span class="label">L</span> ${fp(data.low)}</span><span><span class="label">C</span> ${fp(data.close)}</span>`;
                if (volData && volData.value) {
                    html += `<span><span class="label">V</span> ${fv(volData.value)}</span>`;
                }
                priceInfo.innerHTML = html;
            }
        } else { priceInfo.innerHTML = ''; }
    });

    // Subscribe to visible range changes to load more history when scrolling back
    chart.timeScale().subscribeVisibleLogicalRangeChange(async (logicalRange) => {
        if (!logicalRange || isLoadingHistory || !hasMoreHistory) return;
        
        // logicalRange.from can be negative when scrolled past the first candle
        // Load more when the visible range includes or is near the first candle
        if (logicalRange.from < 50) {
            console.log('Triggering history load, logicalRange:', logicalRange);
            await loadMoreHistory();
        }
    });
}

async function loadSymbols() {
    try {
        const res = await fetchWithExchange('/api/config/symbols');
        const symbols = await res.json();
        document.getElementById('symbol').innerHTML = symbols.map(s => `<option value="${s}">${s}</option>`).join('');
    } catch (err) { console.error('Failed to load symbols:', err); }
}

async function loadChartConfig() {
    try {
        const res = await fetchWithExchange('/api/config/chart');
        const config = await res.json();
        
        // Candle count is now fixed at 1000 (infinite scrolling handles history)
        window.defaultCandleCount = 1000;
        
        const timeframeSelect = document.getElementById('timeframe');
        const timeframeOptions = config.chart.timeframe_options || ['1m', '5m', '15m', '1h', '4h', '1d'];
        const defaultTimeframe = config.chart.default_timeframe || '15m';
        timeframeSelect.innerHTML = timeframeOptions.map(tf => `<option value="${tf}" ${tf === defaultTimeframe ? 'selected' : ''}>${tf.toUpperCase()}</option>`).join('');
        
        window.chartConfig = config;
        return config;
    } catch (err) { console.error('Failed to load chart config:', err); return null; }
}

// Load more historical candles when scrolling back
async function loadMoreHistory() {
    if (isLoadingHistory || !hasMoreHistory || oldestCandleTime === 0) {
        console.log('loadMoreHistory skipped:', { isLoadingHistory, hasMoreHistory, oldestCandleTime });
        return;
    }
    
    isLoadingHistory = true;
    const statusMsg = document.getElementById('status-message');
    const originalStatus = statusMsg.textContent;
    statusMsg.textContent = 'Loading more history...';
    
    try {
        const symbol = document.getElementById('symbol').value.toUpperCase();
        const timeframe = document.getElementById('timeframe').value;
        const batchSize = 500; // Load 500 candles at a time
        
        // Fetch candles before the oldest one we have
        const endTime = oldestCandleTime - 1;
        console.log('Fetching history before:', new Date(endTime * 1000), 'endTime:', endTime);
        const res = await fetchWithExchange(`/api/chart/candles?symbol=${symbol}&timeframe=${timeframe}&limit=${batchSize}&end_time=${endTime}`);
        
        if (!res.ok) {
            console.log('API response not ok:', res.status);
            hasMoreHistory = false;
            return;
        }
        
        const newCandles = await res.json();
        console.log('Received candles:', newCandles?.length || 0);
        
        if (!newCandles || newCandles.length === 0) {
            hasMoreHistory = false;
            statusMsg.textContent = originalStatus + ' (no more history)';
            return;
        }
        
        // Filter out any duplicates and merge
        const existingTimes = new Set(allCandles.map(c => c.time));
        const uniqueNewCandles = newCandles.filter(c => !existingTimes.has(c.time));
        console.log('Unique new candles:', uniqueNewCandles.length);
        
        if (uniqueNewCandles.length === 0) {
            hasMoreHistory = false;
            return;
        }
        
        // Prepend new candles to our array
        allCandles = [...uniqueNewCandles, ...allCandles];
        oldestCandleTime = allCandles[0].time;
        console.log('Total candles now:', allCandles.length, 'oldest:', new Date(oldestCandleTime * 1000));
        
        // Update the chart with all candles
        candleSeries.setData(allCandles);
        
        // Update volume data
        const volumeData = allCandles.map(c => ({
            time: c.time,
            value: c.volume,
            color: c.close >= c.open ? 'rgba(34, 197, 94, 0.5)' : 'rgba(239, 68, 68, 0.5)'
        }));
        volumeSeries.setData(volumeData);
        
        // Update sessions if enabled
        if (showSessions) {
            sessionSeriesList.forEach(s => chart.removeSeries(s));
            sessionSeriesList = [];
            const firstTime = allCandles[0].time;
            const lastTime = allCandles[allCandles.length - 1].time;
            drawTradingSessions(allCandles, firstTime, lastTime);
        }
        
        statusMsg.textContent = `${allCandles.length} candles loaded`;
        
        // If we got fewer candles than requested, we've reached the end
        if (newCandles.length < batchSize) {
            hasMoreHistory = false;
        }
    } catch (err) {
        console.error('Failed to load history:', err);
        statusMsg.textContent = originalStatus;
    } finally {
        isLoadingHistory = false;
    }
}

async function loadChart() {
    const symbol = document.getElementById('symbol').value.toUpperCase();
    const timeframe = document.getElementById('timeframe').value;
    const candleCount = window.defaultCandleCount || 1000;
    const loading = document.getElementById('loading');
    const statusMsg = document.getElementById('status-message');

    loading.classList.add('visible');
    statusMsg.textContent = `Loading ${symbol} ${timeframe}...`;

    // Reset history state for new chart load
    allCandles = [];
    oldestCandleTime = 0;
    hasMoreHistory = true;
    isLoadingHistory = false;

    try {
        const [candleRes, precisionRes] = await Promise.all([
            fetchWithExchange(`/api/chart/candles?symbol=${symbol}&timeframe=${timeframe}&limit=${candleCount}`),
            fetchWithExchange(`/api/market/precision?symbol=${symbol}`)
        ]);
        
        if (!candleRes.ok) throw new Error('Failed to fetch candles');
        const candles = await candleRes.json();

        // Store candles for history tracking
        allCandles = [...candles];
        oldestCandleTime = candles.length > 0 ? candles[0].time : 0;

        let precision = 2;
        if (precisionRes.ok) { const pd = await precisionRes.json(); precision = pd.precision || 2; }

        candleSeries.applyOptions({ priceFormat: { type: 'price', precision: precision, minMove: Math.pow(10, -precision) } });
        window.currentPrecision = precision;

        liquidationZones.forEach(zone => { if (zone.priceLine) candleSeries.removePriceLine(zone.priceLine); });
        liquidationZones = [];
        zoneSeriesList.forEach(s => chart.removeSeries(s));
        zoneSeriesList = [];
        sessionSeriesList.forEach(s => chart.removeSeries(s));
        sessionSeriesList = [];
        
        // Clear VP overlays when loading new chart
        removeVolumeProfileOverlays();

        candleSeries.setData(candles);
        
        // Set volume data with colors based on candle direction
        const volumeData = candles.map(c => ({
            time: c.time,
            value: c.volume,
            color: c.close >= c.open ? 'rgba(34, 197, 94, 0.5)' : 'rgba(239, 68, 68, 0.5)'
        }));
        volumeSeries.setData(volumeData);
        
        lastCandleTime = candles.length > 0 ? candles[candles.length - 1].time : 0;
        
        const firstTime = candles.length > 0 ? candles[0].time : 0;
        const lastTime = candles.length > 0 ? candles[candles.length - 1].time : 0;

        // Draw trading sessions if enabled
        if (showSessions && candles.length > 0) {
            drawTradingSessions(candles, firstTime, lastTime);
        }

        const liqRes = await fetchWithExchange(`/api/chart/liquidation?symbol=${symbol}`);
        const allZones = liqRes.ok ? await liqRes.json() : [];
        
        let zoneCount = 0, targetCount = 0;

        allZones.forEach(zone => {
            const isBuy = zone.side === 'buy';
            const isZone = zone.low && zone.high && zone.low !== zone.high;
            const isTarget = zone.type === 'liquidity_target';
            
            if (isZone && !showZones) return;
            if (isTarget && !showTargets) return;
            if (isZone && zone.origin && !activeZoneFilters.has(zone.origin)) return;
            
            const lineColor = isBuy ? 'rgba(34, 197, 94, 0.8)' : 'rgba(239, 68, 68, 0.8)';
            const fillColor = isBuy ? 'rgba(34, 197, 94, 0.15)' : 'rgba(239, 68, 68, 0.15)';
            
            if (isZone) {
                const zoneSeries = chart.addBaselineSeries({ baseValue: { type: 'price', price: zone.low }, topLineColor: lineColor, topFillColor1: fillColor, topFillColor2: fillColor, bottomLineColor: lineColor, bottomFillColor1: fillColor, bottomFillColor2: fillColor, lineWidth: 1, priceLineVisible: false, lastValueVisible: false });
                const zoneData = [];
                const step = Math.max(1, Math.floor((lastTime - firstTime) / 100));
                for (let t = firstTime; t <= lastTime; t += step) zoneData.push({ time: Math.floor(t), value: zone.high });
                if (zoneData.length > 0 && zoneData[zoneData.length - 1].time < lastTime) zoneData.push({ time: lastTime, value: zone.high });
                if (zoneData.length > 1) { zoneSeries.setData(zoneData); zoneSeriesList.push(zoneSeries); }
                const label = zone.origin ? `${isBuy ? 'Support' : 'Resistance'} (${zone.origin})` : (isBuy ? 'Support' : 'Resistance');
                const priceLine = candleSeries.createPriceLine({ price: (zone.low + zone.high) / 2, color: lineColor, lineWidth: 0, axisLabelVisible: true, title: label });
                liquidationZones.push({ ...zone, priceLine });
                zoneCount++;
            } else {
                const priceLine = candleSeries.createPriceLine({ price: zone.price, color: lineColor, lineWidth: 1, lineStyle: LightweightCharts.LineStyle.Dashed, axisLabelVisible: true, title: isBuy ? 'BSL' : 'SSL' });
                liquidationZones.push({ ...zone, priceLine });
                targetCount++;
            }
        });

        let fvgCount = 0, obCount = 0, poiZoneCount = 0, bosCount = 0;
        
        // Fetch watchlist data
        const watchRes = await fetchWithExchange(`/api/chart/watchlist?symbol=${symbol}`);
        const watchData = watchRes.ok ? await watchRes.json() : {};
        updateInfoPanel(watchData, symbol);
        
        if (showWatchlist) {
            if (showFVG && watchData.fvgs && watchData.fvgs.length > 0) {
                watchData.fvgs.forEach(fvg => {
                    const zoneTop = (fvg.refined_top && fvg.refined_top > 0) ? fvg.refined_top : fvg.gap_top;
                    const zoneBottom = (fvg.refined_bottom && fvg.refined_bottom > 0) ? fvg.refined_bottom : fvg.gap_bottom;
                    const fvgSeries = chart.addBaselineSeries({ baseValue: { type: 'price', price: zoneBottom }, topLineColor: 'rgba(59, 130, 246, 0.8)', topFillColor1: 'rgba(59, 130, 246, 0.2)', topFillColor2: 'rgba(59, 130, 246, 0.2)', bottomLineColor: 'rgba(59, 130, 246, 0.8)', bottomFillColor1: 'rgba(59, 130, 246, 0.2)', bottomFillColor2: 'rgba(59, 130, 246, 0.2)', lineWidth: 1, priceLineVisible: false, lastValueVisible: false });
                    const fvgData = [];
                    const step = Math.max(1, Math.floor((lastTime - firstTime) / 100));
                    for (let t = firstTime; t <= lastTime; t += step) fvgData.push({ time: Math.floor(t), value: zoneTop });
                    if (fvgData.length > 0 && fvgData[fvgData.length - 1].time < lastTime) fvgData.push({ time: lastTime, value: zoneTop });
                    if (fvgData.length > 1) { fvgSeries.setData(fvgData); zoneSeriesList.push(fvgSeries); }
                    if (fvg.entry_price) { const pl = candleSeries.createPriceLine({ price: fvg.entry_price, color: 'rgba(59, 130, 246, 0.9)', lineWidth: 1, lineStyle: LightweightCharts.LineStyle.Dotted, axisLabelVisible: true, title: 'FVG' }); liquidationZones.push({ priceLine: pl }); }
                    fvgCount++;
                });
            }
            
            if (showOB && watchData.order_blocks && watchData.order_blocks.length > 0) {
                watchData.order_blocks.forEach(ob => {
                    const obSeries = chart.addBaselineSeries({ baseValue: { type: 'price', price: ob.low }, topLineColor: 'rgba(249, 115, 22, 0.8)', topFillColor1: 'rgba(249, 115, 22, 0.2)', topFillColor2: 'rgba(249, 115, 22, 0.2)', bottomLineColor: 'rgba(249, 115, 22, 0.8)', bottomFillColor1: 'rgba(249, 115, 22, 0.2)', bottomFillColor2: 'rgba(249, 115, 22, 0.2)', lineWidth: 1, priceLineVisible: false, lastValueVisible: false });
                    const obData = [];
                    const step = Math.max(1, Math.floor((lastTime - firstTime) / 100));
                    for (let t = firstTime; t <= lastTime; t += step) obData.push({ time: Math.floor(t), value: ob.high });
                    if (obData.length > 0 && obData[obData.length - 1].time < lastTime) obData.push({ time: lastTime, value: ob.high });
                    if (obData.length > 1) { obSeries.setData(obData); zoneSeriesList.push(obSeries); }
                    if (ob.entry_price) { const pl = candleSeries.createPriceLine({ price: ob.entry_price, color: 'rgba(249, 115, 22, 0.9)', lineWidth: 1, lineStyle: LightweightCharts.LineStyle.Dotted, axisLabelVisible: true, title: 'OB' }); liquidationZones.push({ priceLine: pl }); }
                    obCount++;
                });
            }
            
            if (showPOI && watchData.choch && watchData.choch.poi_zone) {
                const poi = watchData.choch.poi_zone;
                const poiSeries = chart.addBaselineSeries({ baseValue: { type: 'price', price: poi.low }, topLineColor: 'rgba(147, 51, 234, 0.8)', topFillColor1: 'rgba(147, 51, 234, 0.15)', topFillColor2: 'rgba(147, 51, 234, 0.15)', bottomLineColor: 'rgba(147, 51, 234, 0.8)', bottomFillColor1: 'rgba(147, 51, 234, 0.15)', bottomFillColor2: 'rgba(147, 51, 234, 0.15)', lineWidth: 2, priceLineVisible: false, lastValueVisible: false });
                const poiData = [];
                const step = Math.max(1, Math.floor((lastTime - firstTime) / 100));
                for (let t = firstTime; t <= lastTime; t += step) poiData.push({ time: Math.floor(t), value: poi.high });
                if (poiData.length > 0 && poiData[poiData.length - 1].time < lastTime) poiData.push({ time: lastTime, value: poi.high });
                if (poiData.length > 1) { poiSeries.setData(poiData); zoneSeriesList.push(poiSeries); }
                liquidationZones.push({ priceLine: candleSeries.createPriceLine({ price: poi.high, color: 'rgba(147, 51, 234, 0.9)', lineWidth: 1, lineStyle: LightweightCharts.LineStyle.Dashed, axisLabelVisible: true, title: `POI-${poi.algorithm === 'structure_break' ? 'SB' : 'LS'}` }) });
                liquidationZones.push({ priceLine: candleSeries.createPriceLine({ price: poi.low, color: 'rgba(147, 51, 234, 0.9)', lineWidth: 1, lineStyle: LightweightCharts.LineStyle.Dashed, axisLabelVisible: false, title: '' }) });
                poiZoneCount = 1;
            }
        }
        
        let swingMarkers = [];
        
        if (showBOS && watchData.choch && watchData.choch.bos_levels && watchData.choch.bos_levels.length > 0) {
            const direction = watchData.direction;
            const isShort = direction === 'short';
            
            // Draw BOS markers with validity coloring
            watchData.choch.bos_levels.forEach((bos, idx) => {
                if (bos.timestamp >= firstTime && bos.timestamp <= lastTime) {
                    // Gray for invalid BOS, pink for valid
                    const isValid = bos.is_valid !== false; // Default to valid if not specified
                    const color = isValid ? '#f472b6' : '#6b7280';
                    swingMarkers.push({ 
                        time: bos.timestamp, 
                        position: isShort ? 'aboveBar' : 'belowBar', 
                        color: color, 
                        shape: isShort ? 'arrowDown' : 'arrowUp', 
                        text: isValid ? `B${idx + 1}` : `B${idx + 1}*`
                    });
                    bosCount++;
                }
            });
            
            // Draw internal levels between BOS pairs as markers with validity coloring
            if (watchData.choch.internal_levels && watchData.choch.internal_levels.length > 0) {
                watchData.choch.internal_levels.forEach((il, idx) => {
                    if (il.price && il.price > 0) {
                        // Gray for invalid internal levels, cyan for valid
                        const isValid = il.is_valid !== false; // Default to valid if not specified
                        const color = isValid ? '#22d3ee' : '#6b7280';
                        // For bearish (short), internal level is the LOW between BOS - mark below bar
                        // For bullish (long), internal level is the HIGH between BOS - mark above bar
                        let text = isValid ? `I${idx + 1}` : `I${idx + 1}*`;
                        // Add retracement percentage if available and invalid due to no retracement
                        if (!isValid && il.invalid_reason === 'no_retracement' && il.retracement_pct !== undefined) {
                            text = `I${idx + 1}(${Math.round(il.retracement_pct * 100)}%)`;
                        }
                        swingMarkers.push({
                            time: il.timestamp,
                            position: isShort ? 'belowBar' : 'aboveBar',
                            color: color,
                            shape: 'square',
                            text: text
                        });
                    }
                });
            }
            
            // Draw Liquidity Sweep markers if this is a liquidity sweep CHOCH
            if (watchData.choch.poi_zone && watchData.choch.poi_zone.algorithm === 'liquidity_sweep') {
                // Draw sweep candle marker
                if (watchData.choch.sweep_candle_time && watchData.choch.sweep_candle_time > 0) {
                    const sweepTime = watchData.choch.sweep_candle_time;
                    const sweepPrice = isShort ? watchData.choch.sweep_high : watchData.choch.sweep_low;
                    
                    if (sweepTime >= firstTime && sweepTime <= lastTime) {
                        swingMarkers.push({
                            time: sweepTime,
                            position: isShort ? 'aboveBar' : 'belowBar',
                            color: '#a855f7',
                            shape: 'circle',
                            text: 'SWEEP'
                        });
                        
                        // Draw sweep level as price line
                        if (sweepPrice && sweepPrice > 0) {
                            liquidationZones.push({
                                priceLine: candleSeries.createPriceLine({
                                    price: sweepPrice,
                                    color: '#a855f7',
                                    lineWidth: 1,
                                    lineStyle: LightweightCharts.LineStyle.Dotted,
                                    axisLabelVisible: true,
                                    title: 'SWEEP'
                                })
                            });
                        }
                    }
                }
                
                // Draw internal level (confirmation level) for liquidity sweep
                if (watchData.choch.internal_level && watchData.choch.internal_level > 0) {
                    liquidationZones.push({
                        priceLine: candleSeries.createPriceLine({
                            price: watchData.choch.internal_level,
                            color: '#f97316',
                            lineWidth: 2,
                            lineStyle: LightweightCharts.LineStyle.Dashed,
                            axisLabelVisible: true,
                            title: 'LS-INT'
                        })
                    });
                }
            }
        }

        // Volume Rejection visualization
        if (watchData.volume_rejection) {
            const vr = watchData.volume_rejection;
            const isShort = vr.direction === 'bearish' || watchData.direction === 'short';
            
            // Draw rejection candle marker
            if (vr.rejection_candle_time && vr.rejection_candle_time > 0) {
                const rejTime = vr.rejection_candle_time;
                const rejPrice = isShort ? vr.rejection_high : vr.rejection_low;
                
                if (rejTime >= firstTime && rejTime <= lastTime) {
                    // Marker on the rejection candle
                    swingMarkers.push({
                        time: rejTime,
                        position: isShort ? 'aboveBar' : 'belowBar',
                        color: '#ef4444',
                        shape: 'circle',
                        text: 'REJ'
                    });
                    
                    // Draw rejection level (SL level)
                    if (rejPrice && rejPrice > 0) {
                        liquidationZones.push({
                            priceLine: candleSeries.createPriceLine({
                                price: rejPrice,
                                color: '#ef4444',
                                lineWidth: 2,
                                lineStyle: LightweightCharts.LineStyle.Dotted,
                                axisLabelVisible: true,
                                title: 'VR-SL'
                            })
                        });
                    }
                }
            }
            
            // Draw confirmation candle marker
            if (vr.confirmation_candle_time && vr.confirmation_candle_time > 0) {
                const confTime = vr.confirmation_candle_time;
                
                if (confTime >= firstTime && confTime <= lastTime) {
                    swingMarkers.push({
                        time: confTime,
                        position: isShort ? 'belowBar' : 'aboveBar',
                        color: '#22c55e',
                        shape: 'square',
                        text: 'CONF'
                    });
                    
                    // Draw entry level
                    if (vr.entry_price && vr.entry_price > 0) {
                        liquidationZones.push({
                            priceLine: candleSeries.createPriceLine({
                                price: vr.entry_price,
                                color: '#22c55e',
                                lineWidth: 2,
                                lineStyle: LightweightCharts.LineStyle.Dashed,
                                axisLabelVisible: true,
                                title: 'VR-Entry'
                            })
                        });
                    }
                }
            }
        }

        // Show/hide volume rejection legend based on data
        const hasVolumeRejection = watchData.volume_rejection != null;
        document.getElementById('legend-vr-rejection').style.display = hasVolumeRejection ? 'flex' : 'none';
        document.getElementById('legend-vr-confirmation').style.display = hasVolumeRejection ? 'flex' : 'none';

        // Order Manager BOS visualization
        let omBosCount = 0;
        let omInternalCount = 0;
        if (showOMBOS) {
            try {
                const omRes = await fetchWithExchange(`/api/chart/ordermanager-bos?symbol=${symbol}&timeframe=${document.getElementById('timeframe').value}&limit=${window.defaultCandleCount || 1000}`);
                const omData = omRes.ok ? await omRes.json() : null;
                
                if (omData && omData.has_trade_data) {
                    const isShort = omData.side === 'short' || omData.side === 'sell';
                    
                    // Draw BOS chain markers
                    // LONG: BOS tracks higher HIGHS → mark above bar with up arrow
                    // SHORT: BOS tracks lower LOWS → mark below bar with down arrow
                    if (omData.bos_chain && omData.bos_chain.length > 0) {
                        omData.bos_chain.forEach((bos, idx) => {
                            const bosTime = bos.timestamp;
                            if (bosTime >= firstTime && bosTime <= lastTime) {
                                const isEntry = bos.type === 'entry';
                                swingMarkers.push({
                                    time: bosTime,
                                    position: isShort ? 'belowBar' : 'aboveBar',
                                    color: isEntry ? '#22c55e' : '#3b82f6',
                                    shape: isEntry ? 'circle' : (isShort ? 'arrowDown' : 'arrowUp'),
                                    text: isEntry ? 'E' : `B${idx}`
                                });
                                omBosCount++;
                            }
                        });
                    }
                    
                    // Draw internal levels as markers
                    // LONG: Internal is the LOW between BOS → mark below bar
                    // SHORT: Internal is the HIGH between BOS → mark above bar
                    if (omData.internal_levels && omData.internal_levels.length > 0) {
                        omData.internal_levels.forEach((il, idx) => {
                            const ilTime = il.timestamp;
                            if (ilTime >= firstTime && ilTime <= lastTime) {
                                swingMarkers.push({
                                    time: ilTime,
                                    position: isShort ? 'aboveBar' : 'belowBar',
                                    color: '#f59e0b',
                                    shape: 'square',
                                    text: `I${idx + 1}`
                                });
                                omInternalCount++;
                            }
                        });
                    }
                    
                    // Draw entry price line
                    if (omData.entry_price > 0) {
                        liquidationZones.push({
                            priceLine: candleSeries.createPriceLine({
                                price: omData.entry_price,
                                color: '#22c55e',
                                lineWidth: 2,
                                lineStyle: LightweightCharts.LineStyle.Dashed,
                                axisLabelVisible: true,
                                title: `Entry (${omData.side})`
                            })
                        });
                    }
                }
            } catch (e) {
                console.error('Failed to fetch order manager BOS:', e);
            }
        }

        // Execution CHOCH visualization (from Redis execution data)
        let execBosCount = 0;
        let execInternalCount = 0;
        if (showExecution) {
            try {
                const execRes = await fetchWithExchange(`/api/liquidation/execution?symbol=${symbol}`);
                const execData = execRes.ok ? await execRes.json() : null;
                
                if (execData && execData.bos_levels && execData.bos_levels.length > 0) {
                    const isBearish = execData.htf_direction === 'bearish' || execData.choch_direction === 'bearish';
                    
                    // Draw BOS markers with validity coloring
                    execData.bos_levels.forEach((bos, idx) => {
                        if (bos.timestamp >= firstTime && bos.timestamp <= lastTime) {
                            // Gray for invalid BOS, amber for valid
                            const isValid = bos.is_valid !== false;
                            const color = isValid ? '#f59e0b' : '#6b7280';
                            swingMarkers.push({
                                time: bos.timestamp,
                                position: isBearish ? 'aboveBar' : 'belowBar',
                                color: color,
                                shape: isBearish ? 'arrowDown' : 'arrowUp',
                                text: isValid ? `B${idx + 1}` : `B${idx + 1}*`
                            });
                            execBosCount++;
                        }
                    });
                    
                    // Draw internal levels with validity coloring
                    if (execData.internal_levels && execData.internal_levels.length > 0) {
                        execData.internal_levels.forEach((il, idx) => {
                            if (il.timestamp >= firstTime && il.timestamp <= lastTime) {
                                // Gray for invalid internal levels, pink for valid
                                const isValid = il.is_valid !== false;
                                const color = isValid ? '#ec4899' : '#6b7280';
                                let text = isValid ? `I${idx + 1}` : `I${idx + 1}*`;
                                // Add retracement percentage if available and invalid due to no retracement
                                if (!isValid && il.invalid_reason === 'no_retracement' && il.retracement_pct !== undefined) {
                                    text = `I${idx + 1}(${Math.round(il.retracement_pct * 100)}%)`;
                                }
                                swingMarkers.push({
                                    time: il.timestamp,
                                    position: isBearish ? 'belowBar' : 'aboveBar',
                                    color: color,
                                    shape: 'square',
                                    text: text
                                });
                                execInternalCount++;
                            }
                        });
                    }
                    
                    // Draw current internal level as price line
                    if (execData.internal_level && execData.internal_level > 0) {
                        liquidationZones.push({
                            priceLine: candleSeries.createPriceLine({
                                price: execData.internal_level,
                                color: '#ec4899',
                                lineWidth: 1,
                                lineStyle: LightweightCharts.LineStyle.Dotted,
                                axisLabelVisible: true,
                                title: 'EXEC INT'
                            })
                        });
                    }
                    
                    // Draw protected swing (SL) as price line
                    if (execData.protected_swing && execData.protected_swing > 0) {
                        liquidationZones.push({
                            priceLine: candleSeries.createPriceLine({
                                price: execData.protected_swing,
                                color: '#ef4444',
                                lineWidth: 2,
                                lineStyle: LightweightCharts.LineStyle.Solid,
                                axisLabelVisible: true,
                                title: 'SL'
                            })
                        });
                    }
                    
                    // Draw CHOCH entry point if detected
                    if (execData.has_choch && execData.break_price && execData.break_price > 0) {
                        // Use different title based on algorithm
                        const algoTitle = execData.algorithm === 'liquidity_sweep' ? 'LS-CHOCH' : 'CHOCH';
                        liquidationZones.push({
                            priceLine: candleSeries.createPriceLine({
                                price: execData.break_price,
                                color: '#22c55e',
                                lineWidth: 2,
                                lineStyle: LightweightCharts.LineStyle.Dashed,
                                axisLabelVisible: true,
                                title: algoTitle
                            })
                        });
                        
                        // For liquidity sweep, mark the sweep candle and internal level
                        if (execData.algorithm === 'liquidity_sweep') {
                            // Draw sweep candle marker using timestamp
                            if (execData.sweep_candle_time && execData.sweep_candle_time > 0) {
                                const sweepTime = execData.sweep_candle_time;
                                const isBearish = execData.choch_direction === 'bearish';
                                const sweepPrice = isBearish ? execData.sweep_high : execData.sweep_low;
                                
                                if (sweepPrice && sweepPrice > 0) {
                                    // Add marker at sweep candle
                                    swingMarkers.push({
                                        time: sweepTime,
                                        position: isBearish ? 'aboveBar' : 'belowBar',
                                        color: '#a855f7',
                                        shape: 'circle',
                                        text: 'SWEEP'
                                    });
                                    
                                    // Draw sweep level as price line
                                    liquidationZones.push({
                                        priceLine: candleSeries.createPriceLine({
                                            price: sweepPrice,
                                            color: '#a855f7',
                                            lineWidth: 1,
                                            lineStyle: LightweightCharts.LineStyle.Dotted,
                                            axisLabelVisible: true,
                                            title: 'SWEEP'
                                        })
                                    });
                                }
                            }
                            
                            // Draw internal level (confirmation level) with marker
                            if (execData.internal_level && execData.internal_level > 0) {
                                // Draw internal level as price line with distinct color
                                liquidationZones.push({
                                    priceLine: candleSeries.createPriceLine({
                                        price: execData.internal_level,
                                        color: '#f97316',
                                        lineWidth: 2,
                                        lineStyle: LightweightCharts.LineStyle.Dashed,
                                        axisLabelVisible: true,
                                        title: 'LS-INT'
                                    })
                                });
                                
                                // Add marker at internal level candle if timestamp available
                                if (execData.internal_level_time && execData.internal_level_time > 0) {
                                    const isBearish = execData.choch_direction === 'bearish';
                                    swingMarkers.push({
                                        time: execData.internal_level_time,
                                        position: isBearish ? 'belowBar' : 'aboveBar',
                                        color: '#f97316',
                                        shape: 'square',
                                        text: 'INT'
                                    });
                                }
                            }
                        }
                    }
                }
            } catch (e) {
                console.error('Failed to fetch Execution data:', e);
            }
        }

        // Market Structure visualization (swing points with labels, BOS, CHOCH)
        let msSwingCount = 0, msBosCount = 0, msChochCount = 0;
        if (showMarketStructure) {
            const dirRes = await fetchWithExchange(`/api/chart/swingpoints?symbol=${symbol}`);
            const dirData = dirRes.ok ? await dirRes.json() : null;
            
            if (dirData && dirData.market_structure && candles.length > 0) {
                const ms = dirData.market_structure;
                const dirTimeframe = dirData.timeframe || '4h';
                const chartTimeframe = document.getElementById('timeframe').value;
                
                if (dirTimeframe.toLowerCase() === chartTimeframe.toLowerCase()) {
                    const chartCandleCount = candles.length;
                    
                    // Draw swing points with HH/HL/LH/LL labels
                    if (ms.swing_points) {
                        ms.swing_points.forEach((sp) => {
                            const chartIdx = chartCandleCount - 1 - sp.index;
                            if (sp.price > 0 && chartIdx >= 0 && chartIdx < chartCandleCount) {
                                const isHigh = sp.type === 'high';
                                const color = isHigh ? '#f59e0b' : '#06b6d4';
                                swingMarkers.push({
                                    time: candles[chartIdx].time,
                                    position: isHigh ? 'aboveBar' : 'belowBar',
                                    color: color,
                                    shape: isHigh ? 'arrowDown' : 'arrowUp',
                                    text: sp.label || (isHigh ? 'H' : 'L')
                                });
                                msSwingCount++;
                            }
                        });
                    }
                    
                    // Draw BOS events
                    if (ms.structure_events) {
                        ms.structure_events.forEach((event, idx) => {
                            const chartIdx = chartCandleCount - 1 - event.break_index;
                            if (chartIdx >= 0 && chartIdx < chartCandleCount) {
                                if (event.type === 'BOS') {
                                    const isBearish = event.direction === 'bearish';
                                    swingMarkers.push({
                                        time: candles[chartIdx].time,
                                        position: isBearish ? 'belowBar' : 'aboveBar',
                                        color: '#3b82f6',
                                        shape: 'circle',
                                        text: 'BOS'
                                    });
                                    msBosCount++;
                                } else if (event.type === 'CHOCH') {
                                    const isBearish = event.direction === 'bearish';
                                    swingMarkers.push({
                                        time: candles[chartIdx].time,
                                        position: isBearish ? 'belowBar' : 'aboveBar',
                                        color: '#ef4444',
                                        shape: 'square',
                                        text: 'CHOCH'
                                    });
                                    // Draw CHOCH price line
                                    liquidationZones.push({
                                        priceLine: candleSeries.createPriceLine({
                                            price: event.swing_price,
                                            color: '#ef4444',
                                            lineWidth: 2,
                                            lineStyle: LightweightCharts.LineStyle.Dashed,
                                            axisLabelVisible: true,
                                            title: `CHOCH→${event.direction}`
                                        })
                                    });
                                    msChochCount++;
                                }
                            }
                        });
                    }
                }
            }
        }
        
        if (swingMarkers.length > 0) {
            swingMarkers.sort((a, b) => a.time - b.time);
            candleSeries.setMarkers(swingMarkers);
        }

        // Volume Profile rendering - Overlay boxes on chart (like session boxes)
        let vpCount = 0;
        if (showVolumeProfile) {
            try {
                const vpRes = await fetchWithExchange(`/api/chart/volume-profiles?symbol=${symbol}`);
                if (vpRes.ok) {
                    const vpProfiles = await vpRes.json();
                    
                    // Render each VP profile as overlay boxes
                    if (vpProfiles && vpProfiles.length > 0) {
                        vpProfiles.forEach((vpData, idx) => {
                            renderVolumeProfileOverlay(vpData, candles, idx);
                        });
                        vpCount = vpProfiles.length;
                    }
                }
            } catch (vpErr) {
                console.warn('Failed to load Volume Profiles:', vpErr);
            }
        } else {
            // Remove VP overlays if toggled off
            removeVolumeProfileOverlays();
        }

        let statusParts = [`${symbol}`, `${candles.length} candles`];
        if (showZones) statusParts.push(`${zoneCount} zones`);
        if (showTargets) statusParts.push(`${targetCount} targets`);
        if (showWatchlist) { statusParts.push(`${fvgCount} FVGs`, `${obCount} OBs`); if (poiZoneCount > 0) statusParts.push(`${poiZoneCount} POI`); }
        if (watchData.volume_rejection) statusParts.push('VR');
        if (showBOS && bosCount > 0) {
            const ilCount = watchData?.choch?.internal_levels?.length || 0;
            statusParts.push(`${bosCount} BOS, ${ilCount} IL`);
        }
        if (showOMBOS && (omBosCount > 0 || omInternalCount > 0)) {
            statusParts.push(`OM: ${omBosCount} BOS, ${omInternalCount} IL`);
        }
        if (showLFTBOS && (lftBosCount > 0 || lftInternalCount > 0)) {
            statusParts.push(`LFT: ${lftBosCount} BOS, ${lftInternalCount} IL`);
        }
        if (showExecution && (execBosCount > 0 || execInternalCount > 0)) {
            statusParts.push(`EXEC: ${execBosCount} BOS, ${execInternalCount} IL`);
        }
        if (showMarketStructure && (msSwingCount > 0 || msBosCount > 0 || msChochCount > 0)) {
            statusParts.push(`MS: ${msSwingCount} swings, ${msBosCount} BOS, ${msChochCount} CHOCH`);
        }
        if (showVolumeProfile && vpCount > 0) {
            statusParts.push(`VP: ${vpCount} profiles`);
        }
        statusMsg.textContent = statusParts.join(' · ');

        chart.timeScale().fitContent();
        loading.classList.remove('visible');
    } catch (err) {
        loading.classList.remove('visible');
        statusMsg.textContent = `Error: ${err.message}`;
        console.error(err);
    }
}

function getUrlSymbol() {
    return new URLSearchParams(window.location.search).get('symbol');
}

document.getElementById('symbol').addEventListener('change', () => { loadChart(); restartAutoRefresh(); });
document.getElementById('timeframe').addEventListener('change', () => { loadChart(); restartAutoRefresh(); });

// Start auto-refresh
function startAutoRefresh() {
    stopAutoRefresh();
    autoRefreshInterval = setInterval(updateCandles, 2000); // 2 seconds
}

// Stop auto-refresh
function stopAutoRefresh() {
    if (autoRefreshInterval) {
        clearInterval(autoRefreshInterval);
        autoRefreshInterval = null;
    }
}

// Restart auto-refresh (when symbol/timeframe changes)
function restartAutoRefresh() {
    startAutoRefresh();
}

// Update only candles (lightweight update without full reload)
async function updateCandles() {
    const symbol = document.getElementById('symbol').value.toUpperCase();
    const timeframe = document.getElementById('timeframe').value;
    const candleCount = window.defaultCandleCount || 1000;
    
    try {
        const candleRes = await fetchWithExchange(`/api/chart/candles?symbol=${symbol}&timeframe=${timeframe}&limit=${candleCount}`);
        if (!candleRes.ok) return;
        
        const candles = await candleRes.json();
        if (!candles || candles.length === 0) return;
        
        const latestCandle = candles[candles.length - 1];
        
        // Check if we have new data
        if (latestCandle.time === lastCandleTime) {
            // Same candle, just update it (price might have changed)
            candleSeries.update(latestCandle);
            // Update volume for current candle
            volumeSeries.update({
                time: latestCandle.time,
                value: latestCandle.volume,
                color: latestCandle.close >= latestCandle.open ? 'rgba(34, 197, 94, 0.5)' : 'rgba(239, 68, 68, 0.5)'
            });
            // Update the last candle in allCandles too
            if (allCandles.length > 0) {
                allCandles[allCandles.length - 1] = latestCandle;
            }
        } else {
            // New candle - append to allCandles and update chart
            if (allCandles.length > 0) {
                // Find new candles that aren't in allCandles
                const existingTimes = new Set(allCandles.map(c => c.time));
                const newCandles = candles.filter(c => !existingTimes.has(c.time));
                if (newCandles.length > 0) {
                    allCandles = [...allCandles, ...newCandles];
                }
            }
            candleSeries.setData(allCandles.length > 0 ? allCandles : candles);
            // Update volume data
            const volumeSource = allCandles.length > 0 ? allCandles : candles;
            const volumeData = volumeSource.map(c => ({
                time: c.time,
                value: c.volume,
                color: c.close >= c.open ? 'rgba(34, 197, 94, 0.5)' : 'rgba(239, 68, 68, 0.5)'
            }));
            volumeSeries.setData(volumeData);
            lastCandleTime = latestCandle.time;
        }
    } catch (err) {
        console.error('Auto-refresh error:', err);
    }
}

document.addEventListener('DOMContentLoaded', async () => {
    await ExchangeManager.init();
    ExchangeManager.renderSelector('exchange-selector-container');
    initChart();
    await loadChartConfig();
    await loadSymbols();
    const urlSymbol = getUrlSymbol();
    if (urlSymbol) {
        const select = document.getElementById('symbol');
        const upperSymbol = urlSymbol.toUpperCase();
        const option = Array.from(select.options).find(o => o.value.toUpperCase() === upperSymbol);
        if (option) {
            select.value = option.value;
        } else {
            console.warn('URL symbol not found in options:', urlSymbol);
        }
    }
    loadChart();
    startAutoRefresh();
});

// ============================================================================
// BINANCE FOOTPRINT CHART (Real Orderflow from aggTrade)
// ============================================================================

let footprintChart = null;
let footprintCandleSeries = null;
let footprintVolumeSeries = null;

function hideMainChart() {
    const chartDiv = document.getElementById('chart');
    if (chartDiv) {
        chartDiv.style.visibility = 'hidden';
    }
}

function showMainChart() {
    const chartDiv = document.getElementById('chart');
    if (chartDiv) {
        chartDiv.style.visibility = 'visible';
    }
    // Destroy footprint chart
    if (footprintChart) {
        footprintChart.remove();
        footprintChart = null;
        footprintCandleSeries = null;
        footprintVolumeSeries = null;
    }
    if (footprintOverlay) {
        footprintOverlay.remove();
        footprintOverlay = null;
    }
    // Remove footprint container
    const fpContainer = document.getElementById('footprint-container');
    if (fpContainer) {
        fpContainer.remove();
    }
}

let footprintOldestTimestamp = null;
let isLoadingMoreFootprint = false;

async function loadFootprintData(endTime = null) {
    const symbol = document.getElementById('symbol').value.toUpperCase();
    const timeframe = document.getElementById('timeframe').value;
    
    try {
        let url = `/api/chart/binance-footprint?symbol=${symbol}&timeframe=${timeframe}&limit=100`;
        if (endTime) {
            url += `&endTime=${endTime}`;
        }
        
        const res = await fetch(url);
        if (!res.ok) {
            console.error('Failed to load Binance footprint data');
            return;
        }
        const newData = await res.json();
        console.log('Loaded Binance footprint data:', newData.length, 'candles, timeframe:', timeframe);
        
        if (endTime && binanceFootprintData.length > 0) {
            // Prepend older data (avoid duplicates)
            const existingTimestamps = new Set(binanceFootprintData.map(c => c.timestamp));
            const uniqueNewData = newData.filter(c => !existingTimestamps.has(c.timestamp));
            binanceFootprintData = [...uniqueNewData, ...binanceFootprintData];
        } else {
            binanceFootprintData = newData;
        }
        
        // Track oldest timestamp for pagination
        if (binanceFootprintData.length > 0) {
            footprintOldestTimestamp = binanceFootprintData[0].timestamp * 1000; // Convert to ms
        }
        
        if (!endTime) {
            createFootprintChart();
        } else {
            updateFootprintChartData();
        }
    } catch (err) {
        console.error('Error loading footprint data:', err);
    }
}

async function loadMoreFootprintHistory() {
    if (isLoadingMoreFootprint || !footprintOldestTimestamp) return;
    
    isLoadingMoreFootprint = true;
    console.log('Loading more footprint history before:', new Date(footprintOldestTimestamp));
    
    await loadFootprintData(footprintOldestTimestamp);
    
    isLoadingMoreFootprint = false;
}

function updateFootprintChartData() {
    if (!footprintChart || !footprintCandleSeries || !binanceFootprintData.length) return;
    
    // Update candle data
    const candleData = binanceFootprintData
        .map(c => ({
            time: c.timestamp,
            open: c.open,
            high: c.high,
            low: c.low,
            close: c.close,
        }))
        .sort((a, b) => a.time - b.time);
    
    // Update delta data
    const deltaData = binanceFootprintData
        .map(c => ({
            time: c.timestamp,
            value: Math.abs(c.delta || 0),
            color: (c.delta || 0) >= 0 ? 'rgba(34, 197, 94, 0.8)' : 'rgba(239, 68, 68, 0.8)',
        }))
        .sort((a, b) => a.time - b.time);
    
    footprintCandleSeries.setData(candleData);
    footprintVolumeSeries.setData(deltaData);
    renderFootprintOverlay();
}

function clearFootprintOverlay() {
    if (footprintChart) {
        footprintChart.remove();
        footprintChart = null;
        footprintCandleSeries = null;
        footprintVolumeSeries = null;
    }
    if (footprintOverlay) {
        footprintOverlay.remove();
        footprintOverlay = null;
    }
    binanceFootprintData = [];
}

function createFootprintChart() {
    if (!binanceFootprintData.length) {
        console.log('No footprint data to display');
        return;
    }
    
    const container = document.getElementById('chart').parentElement;
    
    // Remove existing footprint elements
    const existingFp = document.getElementById('footprint-container');
    if (existingFp) existingFp.remove();
    
    if (footprintChart) {
        footprintChart.remove();
        footprintChart = null;
    }
    if (footprintOverlay) {
        footprintOverlay.remove();
        footprintOverlay = null;
    }
    
    // Create footprint chart container (dark theme)
    const fpContainer = document.createElement('div');
    fpContainer.id = 'footprint-container';
    fpContainer.style.cssText = 'position:absolute;top:0;left:0;width:100%;height:100%;z-index:50;background:#0a0a0a;';
    container.appendChild(fpContainer);
    
    console.log('Creating footprint chart with', binanceFootprintData.length, 'candles');
    
    // Create LightweightCharts instance - dark theme matching main chart
    footprintChart = LightweightCharts.createChart(fpContainer, {
        width: fpContainer.clientWidth,
        height: fpContainer.clientHeight,
        layout: {
            background: { type: 'solid', color: '#0a0a0a' },
            textColor: '#a1a1a1',
            fontFamily: 'Inter, sans-serif',
        },
        grid: {
            vertLines: { color: '#1a1a1a' },
            horzLines: { color: '#1a1a1a' },
        },
        crosshair: {
            mode: LightweightCharts.CrosshairMode.Normal,
            vertLine: { color: '#525252', width: 1, style: 0, labelBackgroundColor: '#262626' },
            horzLine: { color: '#525252', width: 1, style: 0, labelBackgroundColor: '#262626' },
        },
        rightPriceScale: {
            borderColor: '#262626',
            scaleMargins: { top: 0.05, bottom: 0.15 },
            autoScale: true,
        },
        timeScale: {
            borderColor: '#262626',
            timeVisible: true,
            secondsVisible: false,
            rightOffset: 5,
            barSpacing: 14,
            minBarSpacing: 10,
        },
        localization: {
            priceFormatter: (price) => {
                if (price >= 10000) return price.toFixed(1);
                if (price >= 100) return price.toFixed(2);
                if (price >= 1) return price.toFixed(3);
                return price.toFixed(5);
            },
            timeFormatter: (timestamp) => {
                const date = new Date(timestamp * 1000);
                return date.toLocaleTimeString('en-IN', { hour: '2-digit', minute: '2-digit', hour12: false });
            },
        },
    });
    
    // Add candlestick series - hollow style for footprint
    footprintCandleSeries = footprintChart.addCandlestickSeries({
        upColor: 'rgba(255, 255, 255, 0)',
        downColor: 'rgba(255, 255, 255, 0)',
        borderUpColor: '#22c55e',
        borderDownColor: '#ef4444',
        wickUpColor: '#22c55e',
        wickDownColor: '#ef4444',
        priceFormat: {
            type: 'price',
            precision: 4,
            minMove: 0.0001,
        },
    });
    
    // Add delta volume series at bottom
    footprintVolumeSeries = footprintChart.addHistogramSeries({
        priceFormat: { type: 'volume' },
        priceScaleId: 'delta',
    });
    
    footprintChart.priceScale('delta').applyOptions({
        scaleMargins: { top: 0.85, bottom: 0 },
        borderVisible: false,
    });
    
    // Prepare candle data - sort by time
    const candleData = binanceFootprintData
        .map(c => ({
            time: c.timestamp,
            open: c.open,
            high: c.high,
            low: c.low,
            close: c.close,
        }))
        .sort((a, b) => a.time - b.time);
    
    // Prepare delta data
    const deltaData = binanceFootprintData
        .map(c => ({
            time: c.timestamp,
            value: Math.abs(c.delta || 0),
            color: (c.delta || 0) >= 0 ? 'rgba(34, 197, 94, 0.8)' : 'rgba(239, 68, 68, 0.8)',
        }))
        .sort((a, b) => a.time - b.time);
    
    footprintCandleSeries.setData(candleData);
    footprintVolumeSeries.setData(deltaData);
    
    // Set price precision based on price magnitude
    if (candleData.length > 0) {
        const avgPrice = candleData.reduce((sum, c) => sum + c.close, 0) / candleData.length;
        let precision = 2, minMove = 0.01;
        if (avgPrice < 1) { precision = 5; minMove = 0.00001; }
        else if (avgPrice < 10) { precision = 4; minMove = 0.0001; }
        else if (avgPrice < 100) { precision = 3; minMove = 0.001; }
        else if (avgPrice < 1000) { precision = 2; minMove = 0.01; }
        else { precision = 1; minMove = 0.1; }
        
        footprintCandleSeries.applyOptions({
            priceFormat: { type: 'price', precision, minMove },
        });
    }
    
    // Create canvas overlay for footprint text
    footprintOverlay = document.createElement('canvas');
    footprintOverlay.id = 'footprint-overlay';
    footprintOverlay.style.cssText = 'position:absolute;top:0;left:0;width:100%;height:100%;pointer-events:none;z-index:51;';
    fpContainer.appendChild(footprintOverlay);
    
    // Render footprint overlay
    renderFootprintOverlay();
    
    // Re-render on scroll/zoom
    footprintChart.timeScale().subscribeVisibleLogicalRangeChange((logicalRange) => {
        renderFootprintOverlay();
        
        // Load more history when scrolling left
        if (logicalRange && logicalRange.from < 20 && !isLoadingMoreFootprint) {
            loadMoreFootprintHistory();
        }
    });
    
    // Handle resize
    const resizeObserver = new ResizeObserver(() => {
        if (footprintChart) {
            footprintChart.applyOptions({
                width: fpContainer.clientWidth,
                height: fpContainer.clientHeight,
            });
            renderFootprintOverlay();
        }
    });
    resizeObserver.observe(fpContainer);
    
    // Fit content
    footprintChart.timeScale().fitContent();
}

function renderFootprintOverlay() {
    if (!footprintOverlay || !footprintChart || !footprintCandleSeries || !binanceFootprintData.length) return;
    
    const container = footprintOverlay.parentElement;
    const rect = container.getBoundingClientRect();
    
    footprintOverlay.width = rect.width * window.devicePixelRatio;
    footprintOverlay.height = rect.height * window.devicePixelRatio;
    footprintOverlay.style.width = rect.width + 'px';
    footprintOverlay.style.height = rect.height + 'px';
    
    const ctx = footprintOverlay.getContext('2d');
    ctx.scale(window.devicePixelRatio, window.devicePixelRatio);
    ctx.clearRect(0, 0, rect.width, rect.height);
    
    const timeScale = footprintChart.timeScale();
    const visibleRange = timeScale.getVisibleLogicalRange();
    if (!visibleRange) return;
    
    // Calculate candle width
    const barsCount = Math.max(1, visibleRange.to - visibleRange.from);
    const candleWidth = Math.max(70, Math.min(160, (rect.width - 80) / barsCount * 0.92));
    const halfWidth = candleWidth / 2;
    
    // Find max volume for delta bar scaling
    let maxVol = 1;
    let maxDelta = 1;
    binanceFootprintData.forEach(c => {
        if (c.levels) {
            c.levels.forEach(l => {
                const total = (l.buyVol || 0) + (l.sellVol || 0);
                if (total > maxVol) maxVol = total;
                const delta = Math.abs((l.buyVol || 0) - (l.sellVol || 0));
                if (delta > maxDelta) maxDelta = delta;
            });
        }
    });
    
    let renderedCandles = 0;
    
    // Draw footprint for each visible candle
    binanceFootprintData.forEach(candle => {
        const x = timeScale.timeToCoordinate(candle.timestamp);
        if (x === null || x < -halfWidth || x > rect.width - 60) return;
        
        if (!candle.levels || candle.levels.length === 0) return;
        
        // Sort levels by price (high to low)
        const sortedLevels = [...candle.levels].sort((a, b) => b.price - a.price);
        if (sortedLevels.length === 0) return;
        
        const highestPrice = sortedLevels[0].price;
        const lowestPrice = sortedLevels[sortedLevels.length - 1].price;
        
        const topY = footprintCandleSeries.priceToCoordinate(highestPrice);
        const bottomY = footprintCandleSeries.priceToCoordinate(lowestPrice);
        
        if (topY === null || bottomY === null) return;
        
        renderedCandles++;
        
        // Row height calculation
        const totalHeight = Math.abs(bottomY - topY);
        const rowHeight = Math.max(16, Math.min(24, (totalHeight / sortedLevels.length) + 4));
        const fontSize = Math.max(9, Math.min(12, rowHeight - 6));
        const deltaBarWidth = 8;
        
        // Determine candle direction
        const isBullish = candle.close >= candle.open;
        
        // Draw each price level
        sortedLevels.forEach((level, idx) => {
            const levelY = footprintCandleSeries.priceToCoordinate(level.price);
            if (levelY === null) return;
            
            const buyVol = level.buyVol || 0;
            const sellVol = level.sellVol || 0;
            const totalVol = buyVol + sellVol;
            const delta = buyVol - sellVol;
            const imbalance = totalVol > 0 ? delta / totalVol : 0;
            
            // Row boundaries
            const rowTop = levelY - rowHeight / 2;
            const rowLeft = x - halfWidth + deltaBarWidth + 2;
            const rowWidth = candleWidth - deltaBarWidth - 4;
            
            // Background color based on imbalance (dark theme)
            let bgColor;
            if (Math.abs(imbalance) > 0.3) {
                if (imbalance > 0) {
                    // More buys - green shades
                    const intensity = Math.min(1, Math.abs(imbalance));
                    bgColor = `rgba(34, 197, 94, ${0.15 + intensity * 0.35})`; // Dark green
                } else {
                    // More sells - red shades
                    const intensity = Math.min(1, Math.abs(imbalance));
                    bgColor = `rgba(239, 68, 68, ${0.15 + intensity * 0.35})`; // Dark red
                }
            } else {
                bgColor = 'rgba(40, 40, 50, 0.9)'; // Neutral dark gray
            }
            
            // Draw row background
            ctx.fillStyle = bgColor;
            ctx.fillRect(rowLeft, rowTop, rowWidth, rowHeight - 1);
            
            // Draw row border
            const isTop = idx === 0;
            const isBottom = idx === sortedLevels.length - 1;
            ctx.strokeStyle = isBullish ? '#22c55e' : '#ef4444';
            ctx.lineWidth = (isTop || isBottom) ? 2 : 1;
            ctx.strokeRect(rowLeft, rowTop, rowWidth, rowHeight - 1);
            
            // Draw delta bar on left side
            if (totalVol > 0) {
                const barHeight = rowHeight - 2;
                const barWidth = Math.max(2, (Math.abs(delta) / maxDelta) * deltaBarWidth);
                ctx.fillStyle = delta >= 0 ? '#22c55e' : '#ef4444';
                ctx.fillRect(x - halfWidth, rowTop + 1, barWidth, barHeight - 1);
            }
            
            // Draw buy x sell text (blue for buy, red for sell - NinjaTrader style)
            ctx.font = `bold ${fontSize}px monospace`;
            ctx.textBaseline = 'middle';
            const textY = levelY;
            
            const buyText = formatFootprintVol(buyVol);
            const sellText = formatFootprintVol(sellVol);
            
            // Buy volume (left) - white text
            ctx.fillStyle = '#ffffff';
            ctx.textAlign = 'right';
            ctx.fillText(buyText, x - 4, textY);
            
            // Separator
            ctx.fillStyle = '#9ca3af';
            ctx.textAlign = 'center';
            ctx.fillText('x', x, textY);
            
            // Sell volume (right) - white text
            ctx.fillStyle = '#ffffff';
            ctx.textAlign = 'left';
            ctx.fillText(sellText, x + 4, textY);
        });
        
        // Draw candle delta at bottom
        const delta = candle.delta || 0;
        const deltaY = bottomY + rowHeight / 2 + 8;
        if (deltaY < rect.height - 50) {
            ctx.font = 'bold 11px monospace';
            ctx.fillStyle = delta >= 0 ? '#166534' : '#991b1b';
            ctx.textAlign = 'center';
            ctx.textBaseline = 'top';
            const deltaText = (delta >= 0 ? '' : '') + formatFootprintVol(delta);
            ctx.fillText(deltaText, x, deltaY);
        }
    });
    
    // Draw header legend (dark theme)
    ctx.fillStyle = 'rgba(15, 15, 20, 0.95)';
    ctx.fillRect(5, 5, 380, 28);
    ctx.strokeStyle = '#333';
    ctx.lineWidth = 1;
    ctx.strokeRect(5, 5, 380, 28);
    
    const symbol = document.getElementById('symbol').value.toUpperCase();
    ctx.font = 'bold 13px Inter';
    ctx.fillStyle = '#ffffff';
    ctx.textAlign = 'left';
    ctx.textBaseline = 'middle';
    const timeframe = document.getElementById('timeframe').value;
    ctx.fillText(`${symbol} Orderflow Footprint (${timeframe})`, 12, 19);
    
    // Legend
    ctx.font = 'bold 11px Inter';
    ctx.fillStyle = '#22d3ee';
    ctx.fillText('BUY', 230, 19);
    ctx.fillStyle = '#9ca3af';
    ctx.fillText('x', 265, 19);
    ctx.fillStyle = '#f87171';
    ctx.fillText('SELL', 278, 19);
    ctx.fillStyle = '#6b7280';
    ctx.font = '10px Inter';
    ctx.fillText(`| ${renderedCandles} candles`, 320, 19);
}

function formatFootprintVol(vol) {
    if (vol === 0) return '0';
    if (Math.abs(vol) >= 1000000) return (vol / 1000000).toFixed(1) + 'M';
    if (Math.abs(vol) >= 1000) return (vol / 1000).toFixed(1) + 'K';
    if (Math.abs(vol) >= 100) return Math.round(vol).toString();
    return vol.toFixed(1);
}

// ============================================================================
// VOLUME PROFILE HISTOGRAM (On-Chart Overlay - Moves with Candles)
// ============================================================================

let vpOverlayCanvas = null;
let vpOverlayCtx = null;
let currentVPProfiles = []; // Array of VP profiles to render
let vpOverlaySubscribed = false;

// Colors for different VP profiles (cycle through for multiple timeframes)
const vpProfileColors = [
    { va: 'rgba(139, 92, 246, 0.4)', outside: 'rgba(100, 116, 139, 0.25)', poc: 'rgba(250, 204, 21, 0.9)', border: 'rgba(139, 92, 246, 0.6)' },
    { va: 'rgba(59, 130, 246, 0.4)', outside: 'rgba(100, 116, 139, 0.25)', poc: 'rgba(250, 204, 21, 0.9)', border: 'rgba(59, 130, 246, 0.6)' },
    { va: 'rgba(16, 185, 129, 0.4)', outside: 'rgba(100, 116, 139, 0.25)', poc: 'rgba(250, 204, 21, 0.9)', border: 'rgba(16, 185, 129, 0.6)' },
    { va: 'rgba(244, 63, 94, 0.4)', outside: 'rgba(100, 116, 139, 0.25)', poc: 'rgba(250, 204, 21, 0.9)', border: 'rgba(244, 63, 94, 0.6)' },
];

function renderVolumeProfileOverlay(vpData, candles, profileIndex) {
    if (!chart || !candleSeries || !candles || candles.length === 0) return;
    
    // Add to profiles array
    currentVPProfiles.push({ data: vpData, index: profileIndex });
    
    // Create canvas if not exists
    if (!vpOverlayCanvas) {
        vpOverlayCanvas = document.createElement('canvas');
        vpOverlayCanvas.id = 'vp-overlay';
        vpOverlayCanvas.style.position = 'absolute';
        vpOverlayCanvas.style.left = '0';
        vpOverlayCanvas.style.top = '0';
        vpOverlayCanvas.style.pointerEvents = 'none';
        vpOverlayCanvas.style.zIndex = '5'; // Below price lines but above candles
        
        const chartContainer = document.getElementById('chart');
        if (chartContainer) {
            chartContainer.style.position = 'relative';
            chartContainer.appendChild(vpOverlayCanvas);
        }
    }
    
    // Size the canvas
    const chartContainer = document.getElementById('chart');
    if (!chartContainer) return;
    
    const rect = chartContainer.getBoundingClientRect();
    vpOverlayCanvas.width = rect.width;
    vpOverlayCanvas.height = rect.height;
    vpOverlayCanvas.style.width = rect.width + 'px';
    vpOverlayCanvas.style.height = rect.height + 'px';
    
    vpOverlayCtx = vpOverlayCanvas.getContext('2d');
    
    // Draw all profiles
    drawAllVPOverlays();
    
    // Subscribe to chart changes to redraw
    if (!vpOverlaySubscribed) {
        chart.subscribeCrosshairMove(() => {
            if (showVolumeProfile && currentVPProfiles.length > 0) {
                drawAllVPOverlays();
            }
        });
        chart.timeScale().subscribeVisibleLogicalRangeChange(() => {
            if (showVolumeProfile && currentVPProfiles.length > 0) {
                drawAllVPOverlays();
            }
        });
        vpOverlaySubscribed = true;
    }
}

function drawAllVPOverlays() {
    if (!vpOverlayCtx || currentVPProfiles.length === 0 || !candleSeries) return;
    
    vpOverlayCtx.clearRect(0, 0, vpOverlayCanvas.width, vpOverlayCanvas.height);
    
    currentVPProfiles.forEach(profile => {
        drawSingleVPOverlay(profile.data, profile.index);
    });
}

function drawSingleVPOverlay(vpData, profileIndex) {
    if (!vpOverlayCtx || !candleSeries) return;
    
    const priceLevels = vpData.price_levels || [];
    if (priceLevels.length === 0) return;
    
    // Get colors for this profile
    const colors = vpProfileColors[profileIndex % vpProfileColors.length];
    
    // Parse session start/end times to get X coordinates on chart
    let startX, endX;
    
    if (vpData.session_start && vpData.session_end) {
        // Parse ISO timestamps to unix seconds
        const startTime = Math.floor(new Date(vpData.session_start).getTime() / 1000);
        const endTime = Math.floor(new Date(vpData.session_end).getTime() / 1000);
        
        // Convert time to X coordinate using chart's timeScale
        startX = chart.timeScale().timeToCoordinate(startTime);
        endX = chart.timeScale().timeToCoordinate(endTime);
    }
    
    // If no valid time range, skip this profile
    if (startX === null || endX === null || startX === undefined || endX === undefined) {
        return;
    }
    
    // Calculate histogram width based on time range (bars extend from right edge leftward)
    const timeRangeWidth = Math.abs(endX - startX);
    const histogramMaxWidth = Math.max(timeRangeWidth * 0.8, 50); // 80% of time range, min 50px
    
    // Get the tick size (price step between levels)
    const tickSize = priceLevels.length > 1 ? Math.abs(priceLevels[1].price - priceLevels[0].price) : 1;
    
    // Draw semi-transparent background for the VP region
    const minPrice = Math.min(...priceLevels.map(l => l.price));
    const maxPrice = Math.max(...priceLevels.map(l => l.price));
    const topY = candleSeries.priceToCoordinate(maxPrice + tickSize);
    const bottomY = candleSeries.priceToCoordinate(minPrice - tickSize);
    
    if (topY !== null && bottomY !== null) {
        vpOverlayCtx.fillStyle = 'rgba(17, 24, 39, 0.3)';
        vpOverlayCtx.fillRect(Math.min(startX, endX), topY, timeRangeWidth, bottomY - topY);
        
        // Draw border around VP region
        vpOverlayCtx.strokeStyle = colors.border;
        vpOverlayCtx.lineWidth = 1;
        vpOverlayCtx.setLineDash([4, 4]);
        vpOverlayCtx.strokeRect(Math.min(startX, endX), topY, timeRangeWidth, bottomY - topY);
        vpOverlayCtx.setLineDash([]);
    }
    
    // Draw histogram bars from the LEFT edge of the time range (extending right)
    const barStartX = Math.min(startX, endX); // Left edge of time range
    
    priceLevels.forEach(level => {
        const y = candleSeries.priceToCoordinate(level.price);
        if (y === null || y < 0 || y > vpOverlayCanvas.height) return;
        
        // Calculate bar width based on volume percentage
        const barWidth = (level.volume_pct / 100) * histogramMaxWidth;
        
        // Determine bar color
        let barColor;
        if (level.is_poc) {
            barColor = colors.poc;
        } else if (level.in_va) {
            barColor = colors.va;
        } else {
            barColor = colors.outside;
        }
        
        // Calculate bar height
        const yNext = candleSeries.priceToCoordinate(level.price - tickSize);
        let barHeight = 3;
        if (yNext !== null && y !== null) {
            barHeight = Math.max(2, Math.abs(yNext - y) * 0.85);
        }
        
        // Draw bar extending RIGHT from the left edge
        vpOverlayCtx.fillStyle = barColor;
        vpOverlayCtx.fillRect(barStartX, y - barHeight/2, barWidth, barHeight);
        
        // Highlight POC bar
        if (level.is_poc) {
            vpOverlayCtx.strokeStyle = '#facc15';
            vpOverlayCtx.lineWidth = 1.5;
            vpOverlayCtx.strokeRect(barStartX, y - barHeight/2, barWidth, barHeight);
        }
    });
    
    // Draw POC, VAH, VAL horizontal lines across the time range
    const drawLevelLine = (price, label, color, lineStyle) => {
        const y = candleSeries.priceToCoordinate(price);
        if (y === null || y < 0 || y > vpOverlayCanvas.height) return;
        
        vpOverlayCtx.strokeStyle = color;
        vpOverlayCtx.lineWidth = label === 'POC' ? 2 : 1;
        vpOverlayCtx.setLineDash(lineStyle);
        
        vpOverlayCtx.beginPath();
        vpOverlayCtx.moveTo(Math.min(startX, endX), y);
        vpOverlayCtx.lineTo(Math.max(startX, endX), y);
        vpOverlayCtx.stroke();
        vpOverlayCtx.setLineDash([]);
        
        // Draw label at the left edge
        vpOverlayCtx.fillStyle = 'rgba(17, 24, 39, 0.9)';
        vpOverlayCtx.font = 'bold 9px Inter';
        const labelWidth = vpOverlayCtx.measureText(label).width + 6;
        vpOverlayCtx.fillRect(Math.min(startX, endX) + 2, y - 7, labelWidth, 14);
        
        vpOverlayCtx.fillStyle = color;
        vpOverlayCtx.textAlign = 'left';
        vpOverlayCtx.fillText(label, Math.min(startX, endX) + 5, y + 3);
    };
    
    drawLevelLine(vpData.poc, 'POC', '#facc15', []);
    drawLevelLine(vpData.vah, 'VAH', '#a78bfa', [4, 4]);
    drawLevelLine(vpData.val, 'VAL', '#a78bfa', [4, 4]);
    
    // Draw timeframe label at top of VP region
    if (topY !== null) {
        const timeframeLabel = vpData.timeframe || vpData.session_type || 'VP';
        vpOverlayCtx.fillStyle = 'rgba(17, 24, 39, 0.9)';
        vpOverlayCtx.font = 'bold 10px Inter';
        const tfLabelWidth = vpOverlayCtx.measureText(timeframeLabel).width + 8;
        vpOverlayCtx.fillRect(Math.min(startX, endX) + 2, topY + 2, tfLabelWidth, 16);
        
        vpOverlayCtx.fillStyle = colors.border;
        vpOverlayCtx.textAlign = 'left';
        vpOverlayCtx.fillText(timeframeLabel, Math.min(startX, endX) + 6, topY + 13);
    }
}

function removeVolumeProfileOverlays() {
    if (vpOverlayCanvas) {
        vpOverlayCanvas.remove();
        vpOverlayCanvas = null;
        vpOverlayCtx = null;
    }
    currentVPProfiles = [];
}

// Update overlay on chart resize
window.addEventListener('resize', () => {
    if (showVolumeProfile && currentVPProfiles.length > 0 && chart && vpOverlayCanvas) {
        const chartContainer = document.getElementById('chart');
        if (chartContainer) {
            const rect = chartContainer.getBoundingClientRect();
            vpOverlayCanvas.width = rect.width;
            vpOverlayCanvas.height = rect.height;
            vpOverlayCanvas.style.width = rect.width + 'px';
            vpOverlayCanvas.style.height = rect.height + 'px';
            drawAllVPOverlays();
        }
    }
});
