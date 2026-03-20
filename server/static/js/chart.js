let chart = null;
let candleSeries = null;
let liquidationZones = [];
let zoneSeriesList = [];

let showZones = false;
let showTargets = false;
let showWatchlist = true;
let showMarketStructure = false;
let showBOS = false;
let showOMBOS = false;
let showLFTBOS = false;
let showExecution = false;
let activeZoneFilters = new Set(['OTE', 'OB', 'FVG', 'SWING', 'EQH', 'EQL']);
let showFVG = true;
let showOB = true;
let showPOI = true;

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
    } else if (type === 'lftbos') {
        showLFTBOS = !showLFTBOS;
        document.getElementById('toggle-lftbos').classList.toggle('active', showLFTBOS);
        document.getElementById('legend-lftbos-bos').style.display = showLFTBOS ? 'flex' : 'none';
        document.getElementById('legend-lftbos-internal').style.display = showLFTBOS ? 'flex' : 'none';
    } else if (type === 'execution') {
        showExecution = !showExecution;
        document.getElementById('toggle-execution').classList.toggle('active', showExecution);
        document.getElementById('legend-execution-bos').style.display = showExecution ? 'flex' : 'none';
        document.getElementById('legend-execution-internal').style.display = showExecution ? 'flex' : 'none';
        document.getElementById('legend-execution-choch').style.display = showExecution ? 'flex' : 'none';
        document.getElementById('legend-execution-sl').style.display = showExecution ? 'flex' : 'none';
    }
    loadChart();
}

function formatPrice(price) {
    if (!price) return '--';
    if (price < 0.01) return price.toFixed(6);
    if (price < 1) return price.toFixed(4);
    if (price < 100) return price.toFixed(3);
    return price.toFixed(2);
}

function updateInfoPanel(watchData, symbol, lftbosData) {
    const panel = document.getElementById('chart-info-panel');
    
    // Show panel if we have watchlist data OR lftbos data
    const hasWatchData = watchData && watchData.symbol;
    const hasLftbosData = lftbosData && lftbosData.symbol;
    
    if (!hasWatchData && !hasLftbosData) { 
        panel.style.display = 'none'; 
        return; 
    }
    panel.style.display = 'block';
    
    document.getElementById('info-symbol').textContent = symbol;
    
    const htfDir = document.getElementById('info-htf-direction');
    const marketStructure = (hasWatchData ? watchData.market_structure : lftbosData?.direction) || '--';
    htfDir.textContent = marketStructure.toUpperCase();
    htfDir.className = 'info-panel-value ' + marketStructure;
    
    const tradeDir = document.getElementById('info-trade-direction');
    const direction = (hasWatchData ? watchData.direction : (lftbosData?.pattern_bias || lftbosData?.direction)) || '--';
    tradeDir.textContent = direction.toUpperCase();
    tradeDir.className = 'info-panel-value ' + direction;
    
    document.getElementById('info-zone-type').textContent = (hasWatchData && watchData.zone) ? (watchData.zone.type || '--') : '--';
    document.getElementById('info-zone-range').textContent = (hasWatchData && watchData.zone) ? `${formatPrice(watchData.zone.low)} - ${formatPrice(watchData.zone.high)}` : '--';
    
    const algoBadge = document.getElementById('info-algorithm');
    if (hasWatchData && watchData.choch && watchData.choch.poi_zone && watchData.choch.poi_zone.algorithm) {
        const algo = watchData.choch.poi_zone.algorithm;
        algoBadge.style.display = 'inline-block';
        algoBadge.textContent = algo === 'structure_break' ? 'Structure Break' : algo === 'liquidity_sweep' ? 'Liquidity Sweep' : algo;
        algoBadge.className = 'info-badge ' + (algo === 'structure_break' ? 'structure-break' : algo === 'liquidity_sweep' ? 'liquidity-sweep' : '');
    } else { algoBadge.style.display = 'none'; }
    
    const chochRow = document.getElementById('info-choch-row');
    if (hasWatchData && watchData.choch && watchData.choch.has_choch) {
        chochRow.style.display = 'flex';
        document.getElementById('info-choch-tf').textContent = (watchData.choch.timeframe || '--').toUpperCase();
    } else { chochRow.style.display = 'none'; }
    
    const bosRow = document.getElementById('info-bos-row');
    // Check watchlist BOS first, then fallback to lftbos
    const bosLevels = (hasWatchData && watchData.choch?.bos_levels) || lftbosData?.bos_levels;
    const internalLevel = (hasWatchData && watchData.choch?.internal_level) || lftbosData?.internal_level;
    const tradeDirection = hasWatchData ? watchData.direction : (lftbosData?.pattern_bias || lftbosData?.direction);
    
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
        rightPriceScale: { borderColor: '#262626', scaleMargins: { top: 0.1, bottom: 0.1 } },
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

    window.addEventListener('resize', () => { chart.applyOptions({ width: container.clientWidth, height: container.clientHeight }); });

    chart.subscribeCrosshairMove((param) => {
        const priceInfo = document.getElementById('price-info');
        if (param.time) {
            const data = param.seriesData.get(candleSeries);
            if (data) {
                const prec = window.currentPrecision || 2;
                const fp = (p) => p.toFixed(prec);
                priceInfo.innerHTML = `<span><span class="label">O</span> ${fp(data.open)}</span><span><span class="label">H</span> ${fp(data.high)}</span><span><span class="label">L</span> ${fp(data.low)}</span><span><span class="label">C</span> ${fp(data.close)}</span>`;
            }
        } else { priceInfo.innerHTML = ''; }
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
        
        const candleSelect = document.getElementById('candles');
        const candleOptions = config.chart.candle_options || [100, 186, 200, 300, 400, 500, 1000, 1500, 2000];
        const defaultCandles = config.chart.default_candles || 300;
        candleSelect.innerHTML = candleOptions.map(c => `<option value="${c}" ${c === defaultCandles ? 'selected' : ''}>${c}</option>`).join('');
        
        const timeframeSelect = document.getElementById('timeframe');
        const timeframeOptions = config.chart.timeframe_options || ['1m', '5m', '15m', '1h', '4h', '1d'];
        const defaultTimeframe = config.chart.default_timeframe || '15m';
        timeframeSelect.innerHTML = timeframeOptions.map(tf => `<option value="${tf}" ${tf === defaultTimeframe ? 'selected' : ''}>${tf.toUpperCase()}</option>`).join('');
        
        window.chartConfig = config;
        return config;
    } catch (err) { console.error('Failed to load chart config:', err); return null; }
}

async function loadChart() {
    const symbol = document.getElementById('symbol').value.toUpperCase();
    const timeframe = document.getElementById('timeframe').value;
    const candleCount = document.getElementById('candles').value;
    const loading = document.getElementById('loading');
    const statusMsg = document.getElementById('status-message');

    loading.classList.add('visible');
    statusMsg.textContent = `Loading ${symbol} ${timeframe}...`;

    try {
        const [candleRes, precisionRes] = await Promise.all([
            fetchWithExchange(`/api/chart/candles?symbol=${symbol}&timeframe=${timeframe}&limit=${candleCount}`),
            fetchWithExchange(`/api/market/precision?symbol=${symbol}`)
        ]);
        
        if (!candleRes.ok) throw new Error('Failed to fetch candles');
        const candles = await candleRes.json();

        let precision = 2;
        if (precisionRes.ok) { const pd = await precisionRes.json(); precision = pd.precision || 2; }

        candleSeries.applyOptions({ priceFormat: { type: 'price', precision: precision, minMove: Math.pow(10, -precision) } });
        window.currentPrecision = precision;

        liquidationZones.forEach(zone => { if (zone.priceLine) candleSeries.removePriceLine(zone.priceLine); });
        liquidationZones = [];
        zoneSeriesList.forEach(s => chart.removeSeries(s));
        zoneSeriesList = [];

        candleSeries.setData(candles);
        
        const firstTime = candles.length > 0 ? candles[0].time : 0;
        const lastTime = candles.length > 0 ? candles[candles.length - 1].time : 0;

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
        
        // Fetch watchlist and lftbos data in parallel
        const [watchRes, lftbosRes] = await Promise.all([
            fetchWithExchange(`/api/chart/watchlist?symbol=${symbol}`),
            fetchWithExchange(`/api/liquidation/lftbos?symbol=${symbol}`)
        ]);
        const watchData = watchRes.ok ? await watchRes.json() : {};
        const lftbosData = lftbosRes.ok ? await lftbosRes.json() : {};
        updateInfoPanel(watchData, symbol, lftbosData);
        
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
                liquidationZones.push({ priceLine: candleSeries.createPriceLine({ price: poi.high, color: 'rgba(147, 51, 234, 0.9)', lineWidth: 1, lineStyle: LightweightCharts.LineStyle.Dashed, axisLabelVisible: true, title: `POI-${poi.algorithm === 'structure_break' ? 'SB' : 'EX'}` }) });
                liquidationZones.push({ priceLine: candleSeries.createPriceLine({ price: poi.low, color: 'rgba(147, 51, 234, 0.9)', lineWidth: 1, lineStyle: LightweightCharts.LineStyle.Dashed, axisLabelVisible: false, title: '' }) });
                poiZoneCount = 1;
            }
        }
        
        let swingMarkers = [];
        
        if (showBOS && watchData.choch && watchData.choch.bos_levels && watchData.choch.bos_levels.length > 0) {
            const direction = watchData.direction;
            const isShort = direction === 'short';
            
            // Draw BOS markers
            watchData.choch.bos_levels.forEach((bos, idx) => {
                if (bos.timestamp >= firstTime && bos.timestamp <= lastTime) {
                    swingMarkers.push({ time: bos.timestamp, position: isShort ? 'aboveBar' : 'belowBar', color: '#f472b6', shape: isShort ? 'arrowDown' : 'arrowUp', text: `B${idx + 1}` });
                    bosCount++;
                }
            });
            
            // Draw internal levels between BOS pairs as markers
            if (watchData.choch.internal_levels && watchData.choch.internal_levels.length > 0) {
                watchData.choch.internal_levels.forEach((il, idx) => {
                    if (il.price && il.price > 0) {
                        // For bearish (short), internal level is the LOW between BOS - mark below bar
                        // For bullish (long), internal level is the HIGH between BOS - mark above bar
                        swingMarkers.push({
                            time: il.timestamp,
                            position: isShort ? 'belowBar' : 'aboveBar',
                            color: '#22d3ee',
                            shape: 'square',
                            text: `L${idx + 1}`
                        });
                    }
                });
            }
        }

        // Order Manager BOS visualization
        let omBosCount = 0;
        let omInternalCount = 0;
        if (showOMBOS) {
            try {
                const omRes = await fetchWithExchange(`/api/chart/ordermanager-bos?symbol=${symbol}&timeframe=${document.getElementById('timeframe').value}&limit=${document.getElementById('candles').value}`);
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

        // LFT BOS visualization (from Redis lftbos data)
        let lftBosCount = 0;
        let lftInternalCount = 0;
        if (showLFTBOS) {
            try {
                const lftRes = await fetchWithExchange(`/api/liquidation/lftbos?symbol=${symbol}`);
                const lftData = lftRes.ok ? await lftRes.json() : null;
                
                if (lftData && lftData.bos_levels && lftData.bos_levels.length > 0) {
                    const isBearish = lftData.direction === 'bearish' || lftData.pattern_bias === 'bearish';
                    
                    // Draw BOS markers
                    lftData.bos_levels.forEach((bos, idx) => {
                        if (bos.timestamp >= firstTime && bos.timestamp <= lastTime) {
                            swingMarkers.push({
                                time: bos.timestamp,
                                position: isBearish ? 'aboveBar' : 'belowBar',
                                color: '#10b981',
                                shape: isBearish ? 'arrowDown' : 'arrowUp',
                                text: `B${idx + 1}`
                            });
                            lftBosCount++;
                        }
                    });
                    
                    // Draw internal levels
                    if (lftData.internal_levels && lftData.internal_levels.length > 0) {
                        lftData.internal_levels.forEach((il, idx) => {
                            if (il.timestamp >= firstTime && il.timestamp <= lastTime) {
                                swingMarkers.push({
                                    time: il.timestamp,
                                    position: isBearish ? 'belowBar' : 'aboveBar',
                                    color: '#06b6d4',
                                    shape: 'square',
                                    text: `I${idx + 1}`
                                });
                                lftInternalCount++;
                            }
                        });
                    }
                    
                    // Draw current internal level as price line
                    if (lftData.internal_level && lftData.internal_level > 0) {
                        liquidationZones.push({
                            priceLine: candleSeries.createPriceLine({
                                price: lftData.internal_level,
                                color: '#06b6d4',
                                lineWidth: 1,
                                lineStyle: LightweightCharts.LineStyle.Dotted,
                                axisLabelVisible: true,
                                title: 'INT'
                            })
                        });
                    }
                }
            } catch (e) {
                console.error('Failed to fetch LFT BOS:', e);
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
                    
                    // Draw BOS markers
                    execData.bos_levels.forEach((bos, idx) => {
                        if (bos.timestamp >= firstTime && bos.timestamp <= lastTime) {
                            swingMarkers.push({
                                time: bos.timestamp,
                                position: isBearish ? 'aboveBar' : 'belowBar',
                                color: '#f59e0b',
                                shape: isBearish ? 'arrowDown' : 'arrowUp',
                                text: `B${idx + 1}`
                            });
                            execBosCount++;
                        }
                    });
                    
                    // Draw internal levels
                    if (execData.internal_levels && execData.internal_levels.length > 0) {
                        execData.internal_levels.forEach((il, idx) => {
                            if (il.timestamp >= firstTime && il.timestamp <= lastTime) {
                                swingMarkers.push({
                                    time: il.timestamp,
                                    position: isBearish ? 'belowBar' : 'aboveBar',
                                    color: '#ec4899',
                                    shape: 'square',
                                    text: `I${idx + 1}`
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
                        liquidationZones.push({
                            priceLine: candleSeries.createPriceLine({
                                price: execData.break_price,
                                color: '#22c55e',
                                lineWidth: 2,
                                lineStyle: LightweightCharts.LineStyle.Dashed,
                                axisLabelVisible: true,
                                title: 'CHOCH'
                            })
                        });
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

        let statusParts = [`${symbol}`, `${candles.length} candles`];
        if (showZones) statusParts.push(`${zoneCount} zones`);
        if (showTargets) statusParts.push(`${targetCount} targets`);
        if (showWatchlist) { statusParts.push(`${fvgCount} FVGs`, `${obCount} OBs`); if (poiZoneCount > 0) statusParts.push(`${poiZoneCount} POI`); }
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

document.getElementById('symbol').addEventListener('change', loadChart);
document.getElementById('timeframe').addEventListener('change', loadChart);
document.getElementById('candles').addEventListener('change', loadChart);

document.addEventListener('DOMContentLoaded', async () => {
    await ExchangeManager.init();
    ExchangeManager.renderSelector('exchange-selector-container');
    initChart();
    await loadChartConfig();
    await loadSymbols();
    const urlSymbol = getUrlSymbol();
    if (urlSymbol) {
        const select = document.getElementById('symbol');
        const option = Array.from(select.options).find(o => o.value === urlSymbol);
        if (option) select.value = urlSymbol;
    }
    loadChart();
});
