/**
 * ChartManager - Main chart controller class
 */

class ChartManager {
    constructor(containerId) {
        this.containerId = containerId;
        this.container = document.getElementById(containerId);
        
        this.chart = null;
        this.candleSeries = null;
        this.volumeSeries = null;
        this.volumeMa20Series = null;
        
        this.state = new ChartState();
        this.liquidationData = [];
        
        this._overlays = {};
        this._autoRefreshInterval = null;
        this._config = null;
        
        this._initOverlays();
        this._bindEvents();
    }

    _initOverlays() {
        this._overlays = {
            zones: new ZonesOverlay(this),
            targets: new TargetsOverlay(this),
            sessions: new SessionsOverlay(this),
            fvg: new FVGOverlay(this),
            orderBlock: new OrderBlockOverlay(this),
            poi: new POIOverlay(this),
            volumeRejection: new VolumeRejectionOverlay(this),
            volumeProfile: new VolumeProfileOverlay(this),
            executionVP: new ExecutionVPOverlay(this),
            bos: new BOSOverlay(this),
            execution: new ExecutionOverlay(this),
            marketStructure: new MarketStructureOverlay(this),
            omBos: new OrderManagerBOSOverlay(this),
        };
    }

    _bindEvents() {
        window.addEventListener('resize', () => this._handleResize());
        
        this.state.on('overlay:change', (name, value) => {
            this._updateLegend(name, value);
        });
    }

    async init() {
        await ExchangeManager.getInstance().init();
        this._createChart();
        await this._loadConfig();
        await this._loadSymbols();
        this._setupEventListeners();
        
        const urlSymbol = this._getUrlSymbol();
        if (urlSymbol) {
            const select = document.getElementById('symbol');
            const option = Array.from(select.options).find(o => o.value === urlSymbol);
            if (option) select.value = urlSymbol;
        }
        
        await this.loadChart();
        this.startAutoRefresh();
    }

    _createChart() {
        const colors = ChartConfig.colors;
        
        this.chart = LightweightCharts.createChart(this.container, {
            layout: {
                background: { type: 'solid', color: colors.background },
                textColor: colors.text,
                fontFamily: 'Inter, sans-serif',
            },
            grid: {
                vertLines: { color: colors.grid },
                horzLines: { color: colors.grid },
            },
            crosshair: {
                mode: LightweightCharts.CrosshairMode.Normal,
                vertLine: { color: colors.crosshair, labelBackgroundColor: colors.border },
                horzLine: { color: colors.crosshair, labelBackgroundColor: colors.border },
            },
            rightPriceScale: {
                borderColor: colors.border,
                scaleMargins: { top: 0.1, bottom: 0.2 },
            },
            timeScale: {
                borderColor: colors.border,
                timeVisible: true,
                secondsVisible: false,
            },
            localization: {
                timeFormatter: this._formatTime.bind(this),
            },
        });

        this.candleSeries = this.chart.addCandlestickSeries({
            upColor: colors.bullish,
            downColor: colors.bearish,
            borderDownColor: colors.bearish,
            borderUpColor: colors.bullish,
            wickDownColor: colors.bearish,
            wickUpColor: colors.bullish,
        });

        this.volumeSeries = this.chart.addHistogramSeries({
            priceFormat: { type: 'volume' },
            priceScaleId: 'volume',
        });

        this.volumeMa20Series = this.chart.addLineSeries({
            priceScaleId: 'volume',
            color: 'rgba(168, 85, 247, 0.95)',
            lineWidth: 2,
            priceLineVisible: false,
            lastValueVisible: false,
            crosshairMarkerVisible: false,
        });

        this.chart.priceScale('volume').applyOptions({
            scaleMargins: { top: 0.85, bottom: 0 },
            borderVisible: false,
        });

        this._setupCrosshairHandler();
        this._setupHistoryLoader();
    }

    _formatTime(timestamp) {
        const date = new Date(timestamp * 1000);
        const istOffset = 5.5 * 60 * 60 * 1000;
        const istDate = new Date(date.getTime() + istOffset);
        const hours = istDate.getUTCHours().toString().padStart(2, '0');
        const minutes = istDate.getUTCMinutes().toString().padStart(2, '0');
        const day = istDate.getUTCDate();
        const months = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
        const month = months[istDate.getUTCMonth()];
        return `${day} ${month} ${hours}:${minutes}`;
    }

    _setupCrosshairHandler() {
        this.chart.subscribeCrosshairMove(param => {
            const priceInfo = document.getElementById('price-info');
            if (!param.time) {
                priceInfo.innerHTML = '';
                return;
            }

            const data = param.seriesData.get(this.candleSeries);
            const volData = param.seriesData.get(this.volumeSeries);
            const volMaData = this.volumeMa20Series ? param.seriesData.get(this.volumeMa20Series) : null;

            if (data) {
                const prec = this.state.precision;
                const fp = p => p.toFixed(prec);
                const fv = v => {
                    if (v >= 1e9) return (v / 1e9).toFixed(2) + 'B';
                    if (v >= 1e6) return (v / 1e6).toFixed(2) + 'M';
                    if (v >= 1e3) return (v / 1e3).toFixed(2) + 'K';
                    return v.toFixed(2);
                };

                let html = `<span><span class="label">O</span> ${fp(data.open)}</span>`;
                html += `<span><span class="label">H</span> ${fp(data.high)}</span>`;
                html += `<span><span class="label">L</span> ${fp(data.low)}</span>`;
                html += `<span><span class="label">C</span> ${fp(data.close)}</span>`;

                if (volData?.value) {
                    html += `<span><span class="label">V</span> ${fv(volData.value)}</span>`;
                }
                if (volMaData?.value) {
                    html += `<span><span class="label">VMA20</span> ${fv(volMaData.value)}</span>`;
                }

                priceInfo.innerHTML = html;
            }
        });
    }

    _setupHistoryLoader() {
        this.chart.timeScale().subscribeVisibleLogicalRangeChange(async logicalRange => {
            if (!logicalRange) return;
            if (this.state.history.isLoading || !this.state.history.hasMore) return;

            if (logicalRange.from < ChartConfig.defaults.historyLoadThreshold) {
                await this._loadMoreHistory();
            }
        });
    }

    async _loadConfig() {
        try {
            const res = await fetchWithExchange('/api/config/chart');
            this._config = await res.json();

            const timeframeSelect = document.getElementById('timeframe');
            const options = this._config.chart?.timeframe_options || ['1m', '5m', '15m', '1h', '4h', '1d'];
            const defaultTf = this._config.chart?.default_timeframe || '15m';

            timeframeSelect.innerHTML = options
                .map(tf => `<option value="${tf}" ${tf === defaultTf ? 'selected' : ''}>${tf.toUpperCase()}</option>`)
                .join('');
        } catch (err) {
            console.error('Failed to load chart config:', err);
        }
    }

    async _loadSymbols() {
        try {
            const res = await fetchWithExchange('/api/config/symbols');
            const symbols = await res.json();
            document.getElementById('symbol').innerHTML = symbols
                .map(s => `<option value="${s}">${s}</option>`)
                .join('');
        } catch (err) {
            console.error('Failed to load symbols:', err);
        }
    }

    _setupEventListeners() {
        document.getElementById('symbol').addEventListener('change', () => {
            this.loadChart();
            this.restartAutoRefresh();
        });

        document.getElementById('timeframe').addEventListener('change', () => {
            this.loadChart();
            this.restartAutoRefresh();
        });
    }

    _getUrlSymbol() {
        return new URLSearchParams(window.location.search).get('symbol');
    }

    async loadChart() {
        const symbol = document.getElementById('symbol').value.toUpperCase();
        const timeframe = document.getElementById('timeframe').value;
        const candleCount = ChartConfig.defaults.candleCount;
        const loading = document.getElementById('loading');
        const statusMsg = document.getElementById('status-message');

        loading.classList.add('visible');
        statusMsg.textContent = `Loading ${symbol} ${timeframe}...`;

        this.state.reset();
        this._clearAllOverlays();

        try {
            const [candleRes, precisionRes] = await Promise.all([
                fetchWithExchange(`/api/chart/candles?symbol=${symbol}&timeframe=${timeframe}&limit=${candleCount}`),
                fetchWithExchange(`/api/market/precision?symbol=${symbol}`),
            ]);

            if (!candleRes.ok) throw new Error('Failed to fetch candles');
            const candles = await candleRes.json();

            let precision = 2;
            if (precisionRes.ok) {
                const pd = await precisionRes.json();
                precision = pd.precision || 2;
            }

            this.state.setPrecision(precision);
            this.state.setCandles(candles);

            this.candleSeries.applyOptions({
                priceFormat: {
                    type: 'price',
                    precision,
                    minMove: Math.pow(10, -precision),
                },
            });

            this.candleSeries.setData(candles);
            this._setVolumeData(candles);

            await this._loadLiquidationData(symbol);
            await this._loadWatchlistData(symbol);
            await this._loadOverlayData(symbol, timeframe, candleCount);

            this._renderAllOverlays();
            this._updateStatus(symbol, candles.length);

            this.chart.timeScale().fitContent();
        } catch (err) {
            statusMsg.textContent = `Error: ${err.message}`;
            console.error(err);
        } finally {
            loading.classList.remove('visible');
        }
    }

    _setVolumeData(candles) {
        const volumeData = candles.map(c => ({
            time: c.time,
            value: c.volume,
            color: c.close >= c.open ? 'rgba(34, 197, 94, 0.5)' : 'rgba(239, 68, 68, 0.5)',
        }));
        this.volumeSeries.setData(volumeData);

        if (this.volumeMa20Series) {
            const maData = candles.map(c => ({ time: c.time, value: c.volume_ma20 ?? null }));
            this.volumeMa20Series.setData(maData);
        }
    }

    async _loadLiquidationData(symbol) {
        try {
            const res = await fetchWithExchange(`/api/chart/liquidation?symbol=${symbol}`);
            this.liquidationData = res.ok ? await res.json() : [];
        } catch (err) {
            console.error('Failed to load liquidation data:', err);
            this.liquidationData = [];
        }
    }

    async _loadWatchlistData(symbol) {
        try {
            const res = await fetchWithExchange(`/api/chart/watchlist?symbol=${symbol}`);
            const data = res.ok ? await res.json() : {};
            this.state.setWatchlistData(data);
            this._updateInfoPanel(data, symbol);
        } catch (err) {
            console.error('Failed to load watchlist data:', err);
        }
    }

    async _loadOverlayData(symbol, timeframe, limit) {
        const promises = [];

        if (this.state.isOverlayActive('execution')) {
            promises.push(this._overlays.execution.fetchData(symbol));
        }

        if (this.state.isOverlayActive('executionVP')) {
            console.log('[ExecutionVP] Overlay is active, fetching data...');
            promises.push(this._fetchExecutionVPData(symbol));
        }

        if (this.state.isOverlayActive('marketStructure')) {
            promises.push(this._overlays.marketStructure.fetchData(symbol));
        }

        if (this.state.isOverlayActive('omBos')) {
            promises.push(this._overlays.omBos.fetchData(symbol, timeframe, limit));
        }

        await Promise.all(promises);
    }

    async _fetchExecutionVPData(symbol) {
        try {
            console.log('[ExecutionVP] Fetching data for symbol:', symbol);
            const res = await fetchWithExchange(`/api/chart/execution-vp/${symbol}`);
            if (res.ok) {
                const data = await res.json();
                console.log('[ExecutionVP] Data received:', data);
                this.state.data.executionVPData = data;
            } else {
                console.log('[ExecutionVP] Response not OK:', res.status);
                this.state.data.executionVPData = null;
            }
        } catch (err) {
            console.debug('[ExecutionVP] Error fetching data:', err.message);
            this.state.data.executionVPData = null;
        }
    }

    _clearAllOverlays() {
        Object.values(this._overlays).forEach(overlay => overlay.clear());
    }

    _renderAllOverlays() {
        const allMarkers = [];
        const stats = [];

        Object.values(this._overlays).forEach(overlay => {
            const result = overlay.render();
            if (result) stats.push(...result);
            allMarkers.push(...overlay.getMarkers());
        });

        if (allMarkers.length > 0) {
            allMarkers.sort((a, b) => a.time - b.time);
            this.candleSeries.setMarkers(allMarkers);
        }

        this._updateLegendVisibility();
    }

    _updateStatus(symbol, candleCount) {
        const statusMsg = document.getElementById('status-message');
        const parts = [symbol, `${candleCount} candles`];

        const watchData = this.state.data.watchlistData;
        if (watchData?.volume_rejection) parts.push('VR');
        if (watchData?.volume_profile?.has_choch) parts.push('VP-CHOCH');

        statusMsg.textContent = parts.join(' · ');
    }

    _updateInfoPanel(watchData, symbol) {
        const panel = document.getElementById('chart-info-panel');
        if (!watchData?.symbol) {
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

        document.getElementById('info-zone-type').textContent = watchData.zone?.type || '--';
        document.getElementById('info-zone-range').textContent = watchData.zone
            ? `${Core.Formatters.price(watchData.zone.low)} - ${Core.Formatters.price(watchData.zone.high)}`
            : '--';

        this._updateAlgorithmBadge(watchData);
        this._updateChochRow(watchData);
        this._updateBosRow(watchData);
    }

    _updateAlgorithmBadge(watchData) {
        const algoBadge = document.getElementById('info-algorithm');
        
        if (watchData.volume_profile?.has_choch) {
            algoBadge.style.display = 'inline-block';
            algoBadge.textContent = 'Volume Profile';
            algoBadge.className = 'info-badge volume-profile';
        } else if (watchData.volume_rejection) {
            algoBadge.style.display = 'inline-block';
            algoBadge.textContent = 'Volume Rejection';
            algoBadge.className = 'info-badge volume-rejection';
        } else if (watchData.volume_profile?.poi_zone?.algorithm) {
            algoBadge.style.display = 'inline-block';
            algoBadge.textContent = 'Volume Profile (POI)';
            algoBadge.className = 'info-badge volume-profile';
        } else if (watchData.choch?.poi_zone?.algorithm) {
            const algo = watchData.choch.poi_zone.algorithm;
            algoBadge.style.display = 'inline-block';
            algoBadge.textContent = algo === 'structure_break' ? 'Structure Break' : 
                                   algo === 'liquidity_sweep' ? 'Liquidity Sweep' : algo;
            algoBadge.className = 'info-badge ' + (algo === 'structure_break' ? 'structure-break' : 
                                                   algo === 'liquidity_sweep' ? 'liquidity-sweep' : '');
        } else {
            algoBadge.style.display = 'none';
        }
    }

    _updateChochRow(watchData) {
        const chochRow = document.getElementById('info-choch-row');
        if (watchData.choch?.has_choch) {
            chochRow.style.display = 'flex';
            document.getElementById('info-choch-tf').textContent = (watchData.choch.timeframe || '--').toUpperCase();
        } else {
            chochRow.style.display = 'none';
        }
    }

    _updateBosRow(watchData) {
        const bosRow = document.getElementById('info-bos-row');
        const bosLevels = watchData.choch?.bos_levels;
        const internalLevel = watchData.choch?.internal_level;
        const tradeDirection = watchData.direction;

        if (bosLevels?.length > 0) {
            bosRow.style.display = 'flex';
            let text = String(bosLevels.length);
            if (internalLevel && internalLevel > 0) {
                const isShort = tradeDirection === 'short' || tradeDirection === 'bearish';
                text = `${bosLevels.length} (${isShort ? 'INT-H' : 'INT-L'}: ${Core.Formatters.price(internalLevel)})`;
            }
            document.getElementById('info-bos-count').textContent = text;
        } else {
            bosRow.style.display = 'none';
        }
    }

    _updateLegendVisibility() {
        const watchData = this.state.data.watchlistData;
        
        const hasVR = watchData?.volume_rejection != null;
        Core.DOM.toggle('#legend-vr-rejection', hasVR, 'flex');
        Core.DOM.toggle('#legend-vr-confirmation', hasVR, 'flex');

        const hasVP = watchData?.volume_profile?.has_choch;
        Core.DOM.toggle('#legend-vp-poc', hasVP, 'flex');
        Core.DOM.toggle('#legend-vp-va', hasVP, 'flex');
        Core.DOM.toggle('#legend-vp-hvn', hasVP, 'flex');
    }

    _updateLegend(name, value) {
        // Map state keys back to HTML button IDs
        const idMap = {
            'hvnZones': 'volumeprofile',
            'marketStructure': 'marketstructure',
            'omBos': 'ombos',
            'executionVP': 'executionvp',
        };
        
        const btnId = idMap[name] || name;
        const btn = document.getElementById(`toggle-${btnId}`);
        if (btn) btn.classList.toggle('active', value);
    }

    async _loadMoreHistory() {
        const history = this.state.history;
        if (history.isLoading || !history.hasMore || history.oldestTime === 0) return;

        this.state.setHistoryLoading(true);
        const statusMsg = document.getElementById('status-message');
        const originalStatus = statusMsg.textContent;
        statusMsg.textContent = 'Loading more history...';

        try {
            const symbol = document.getElementById('symbol').value.toUpperCase();
            const timeframe = document.getElementById('timeframe').value;
            const batchSize = ChartConfig.defaults.historyBatchSize;
            const endTime = history.oldestTime - 1;

            const res = await fetchWithExchange(
                `/api/chart/candles?symbol=${symbol}&timeframe=${timeframe}&limit=${batchSize}&end_time=${endTime}`
            );

            if (!res.ok) {
                this.state.setHasMoreHistory(false);
                return;
            }

            const newCandles = await res.json();
            if (!newCandles?.length) {
                this.state.setHasMoreHistory(false);
                statusMsg.textContent = originalStatus + ' (no more history)';
                return;
            }

            const addedCount = this.state.appendCandles(newCandles);
            if (addedCount === 0) {
                this.state.setHasMoreHistory(false);
                return;
            }

            const allCandles = this.state.data.allCandles;
            this.candleSeries.setData(allCandles);
            this._setVolumeData(allCandles);

            if (this.state.isOverlayActive('sessions')) {
                this._overlays.sessions.clear();
                this._overlays.sessions.render();
            }

            statusMsg.textContent = `${allCandles.length} candles loaded`;

            if (newCandles.length < batchSize) {
                this.state.setHasMoreHistory(false);
            }
        } catch (err) {
            console.error('Failed to load history:', err);
            statusMsg.textContent = originalStatus;
        } finally {
            this.state.setHistoryLoading(false);
        }
    }

    startAutoRefresh() {
        this.stopAutoRefresh();
        this._autoRefreshInterval = setInterval(
            () => this._updateCandles(),
            ChartConfig.defaults.autoRefreshInterval
        );
    }

    stopAutoRefresh() {
        if (this._autoRefreshInterval) {
            clearInterval(this._autoRefreshInterval);
            this._autoRefreshInterval = null;
        }
    }

    restartAutoRefresh() {
        this.startAutoRefresh();
    }

    async _updateCandles() {
        const symbol = document.getElementById('symbol').value.toUpperCase();
        const timeframe = document.getElementById('timeframe').value;
        const candleCount = ChartConfig.defaults.candleCount;

        try {
            const res = await fetchWithExchange(
                `/api/chart/candles?symbol=${symbol}&timeframe=${timeframe}&limit=${candleCount}`
            );
            if (!res.ok) return;

            const candles = await res.json();
            if (!candles?.length) return;

            const latestCandle = candles[candles.length - 1];
            const allCandles = this.state.data.allCandles;
            const lastTime = allCandles.length > 0 ? allCandles[allCandles.length - 1].time : 0;

            if (latestCandle.time === lastTime) {
                this.candleSeries.update(latestCandle);
                this.volumeSeries.update({
                    time: latestCandle.time,
                    value: latestCandle.volume,
                    color: latestCandle.close >= latestCandle.open
                        ? 'rgba(34, 197, 94, 0.5)'
                        : 'rgba(239, 68, 68, 0.5)',
                });
                this.state.updateLatestCandle(latestCandle);

                if (this.volumeMa20Series && latestCandle.volume_ma20 != null) {
                    this.volumeMa20Series.update({ time: latestCandle.time, value: latestCandle.volume_ma20 });
                }
            } else {
                const existingTimes = new Set(allCandles.map(c => c.time));
                const newCandles = candles.filter(c => !existingTimes.has(c.time));
                
                if (newCandles.length > 0) {
                    newCandles.forEach(c => this.state.updateLatestCandle(c));
                }

                this.candleSeries.setData(this.state.data.allCandles);
                this._setVolumeData(this.state.data.allCandles);
            }
        } catch (err) {
            console.error('Auto-refresh error:', err);
        }
    }

    toggleOverlay(type) {
        // Map HTML button types to state keys
        const typeMap = {
            'volumeprofile': 'hvnZones',
            'marketstructure': 'marketStructure',
            'ombos': 'omBos',
        };
        
        const stateKey = typeMap[type] || type;
        const value = this.state.toggleOverlay(stateKey);

        // HVN Zones toggle - redraw both volume profiles without reloading chart
        if (type === 'volumeprofile') {
            if (this._overlays.volumeProfile) {
                this._overlays.volumeProfile._drawHistogram(
                    this.state.data.watchlistData?.volume_profile
                );
            }
            // Also redraw execution VP if it's active
            if (this._overlays.executionVP && this.state.isOverlayActive('executionVP')) {
                this._overlays.executionVP._drawHistogram(this.state.data.executionVPData);
            }
            return;
        }

        // Execution VP toggle - fetch data and redraw without full chart reload
        if (type === 'executionVP') {
            if (value) {
                const symbol = document.getElementById('symbol').value.toUpperCase();
                this._fetchExecutionVPData(symbol).then(() => {
                    this._overlays.executionVP.clear();
                    this._overlays.executionVP.render();
                });
            } else {
                this._overlays.executionVP.clear();
            }
            return;
        }

        if (type === 'execution' && value) {
            this._switchToExecutionTimeframe();
        }

        this.loadChart();
    }

    async _switchToExecutionTimeframe() {
        const symbol = document.getElementById('symbol').value;
        if (!symbol) return;

        try {
            const res = await fetchWithExchange(`/api/liquidation/execution?symbol=${symbol}`);
            const execData = res.ok ? await res.json() : null;

            if (execData?.timeframe) {
                const timeframeSelect = document.getElementById('timeframe');
                const options = Array.from(timeframeSelect.options).map(o => o.value);
                
                if (options.includes(execData.timeframe) && timeframeSelect.value !== execData.timeframe) {
                    timeframeSelect.value = execData.timeframe;
                }
            }
        } catch (e) {
            console.error('Failed to fetch execution timeframe:', e);
        }
    }

    toggleFilterPill(btn) {
        btn.classList.toggle('active');
        const group = btn.dataset.filter;

        if (group === 'zone') {
            const activeFilters = new Set();
            document.querySelectorAll('#zone-filters .filter-pill.active')
                .forEach(b => activeFilters.add(b.dataset.value));
            this.state._filters.zones = activeFilters;
        } else if (group === 'watchlist') {
            document.querySelectorAll('#watchlist-filters .filter-pill').forEach(b => {
                const on = b.classList.contains('active');
                const value = b.dataset.value;
                if (value === 'fvg') this.state.setWatchlistFilter('fvg', on);
                else if (value === 'ob') this.state.setWatchlistFilter('ob', on);
                else if (value === 'poi') this.state.setWatchlistFilter('poi', on);
            });
        }

        this.loadChart();
    }

    _handleResize() {
        if (this.chart) {
            this.chart.applyOptions({
                width: this.container.clientWidth,
                height: this.container.clientHeight,
            });
        }

        if (this._overlays.volumeProfile) {
            this._overlays.volumeProfile.onResize();
        }
        if (this._overlays.executionVP) {
            this._overlays.executionVP.onResize();
        }
    }
}

window.ChartManager = ChartManager;
