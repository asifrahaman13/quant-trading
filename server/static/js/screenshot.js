/**
 * Screenshot Page - Captures chart screenshots for sharing/export
 */

class ScreenshotCapture {
    constructor() {
        this._chart = null;
        this._candleSeries = null;
        this._zoneSeries = [];
        this._params = this._parseParams();
    }

    _parseParams() {
        const params = new URLSearchParams(window.location.search);
        return {
            symbol: params.get('symbol') || 'BTCUSDT',
            timeframe: params.get('timeframe') || '15m',
            type: params.get('type') || 'execution',
            candles: parseInt(params.get('candles') || '1000'),
            callback: params.get('callback'),
        };
    }

    async init() {
        await ExchangeManager.getInstance().init();
        this._createChart();
        await this._loadAndCapture();
    }

    _createChart() {
        const container = document.getElementById('chart');
        
        this._chart = LightweightCharts.createChart(container, {
            width: 1200,
            height: 600,
            layout: {
                background: { type: 'solid', color: '#0a0a0a' },
                textColor: '#a1a1a1',
            },
            grid: {
                vertLines: { color: '#1a1a1a' },
                horzLines: { color: '#1a1a1a' },
            },
            rightPriceScale: { borderColor: '#262626' },
            timeScale: { borderColor: '#262626', timeVisible: true },
        });

        this._candleSeries = this._chart.addCandlestickSeries({
            upColor: '#22c55e',
            downColor: '#ef4444',
            borderDownColor: '#ef4444',
            borderUpColor: '#22c55e',
            wickDownColor: '#ef4444',
            wickUpColor: '#22c55e',
        });
    }

    async _loadAndCapture() {
        const { symbol, timeframe, type, candles, callback } = this._params;

        try {
            const candleRes = await fetch(`/api/chart/candles?symbol=${symbol}&timeframe=${timeframe}&limit=${candles}`);
            const candleData = await candleRes.json();
            this._candleSeries.setData(candleData);

            const firstTime = candleData[0]?.time || 0;
            const lastTime = candleData[candleData.length - 1]?.time || 0;
            const markers = [];

            if (type === 'liquidation') {
                await this._loadLiquidationZones(symbol, firstTime, lastTime);
            } else if (type === 'watchlist') {
                await this._loadWatchlistData(symbol, firstTime, lastTime, markers);
            } else if (type === 'execution') {
                await this._loadExecutionData(symbol, firstTime, lastTime, markers);
            }

            if (markers.length > 0) {
                markers.sort((a, b) => a.time - b.time);
                this._candleSeries.setMarkers(markers);
            }

            this._chart.timeScale().fitContent();
            await this._delay(500);
            await this._captureScreenshot(callback);
        } catch (err) {
            console.error('Screenshot error:', err);
            window.screenshotError = err.message;
        }
    }

    async _loadLiquidationZones(symbol, firstTime, lastTime) {
        const res = await fetch(`/api/chart/liquidation?symbol=${symbol}`);
        const zones = res.ok ? await res.json() : [];

        zones.forEach(zone => {
            if (!zone.low || !zone.high || zone.low === zone.high) return;

            const isBuy = zone.side === 'buy';
            const lineColor = isBuy ? 'rgba(34, 197, 94, 0.8)' : 'rgba(239, 68, 68, 0.8)';
            const fillColor = isBuy ? 'rgba(34, 197, 94, 0.15)' : 'rgba(239, 68, 68, 0.15)';

            this._addZone(zone.low, zone.high, lineColor, fillColor, firstTime, lastTime);

            const label = zone.origin
                ? `${isBuy ? 'Support' : 'Resistance'} (${zone.origin})`
                : (isBuy ? 'Support' : 'Resistance');

            this._candleSeries.createPriceLine({
                price: (zone.low + zone.high) / 2,
                color: lineColor,
                lineWidth: 0,
                axisLabelVisible: true,
                title: label,
            });
        });
    }

    async _loadWatchlistData(symbol, firstTime, lastTime, markers) {
        const res = await fetch(`/api/chart/watchlist?symbol=${symbol}`);
        const data = res.ok ? await res.json() : {};

        if (data.fvgs) {
            data.fvgs.forEach(fvg => {
                const top = fvg.refined_top || fvg.gap_top;
                const bottom = fvg.refined_bottom || fvg.gap_bottom;
                this._addZone(bottom, top, 'rgba(59, 130, 246, 0.8)', 'rgba(59, 130, 246, 0.2)', firstTime, lastTime);
            });
        }

        if (data.order_blocks) {
            data.order_blocks.forEach(ob => {
                this._addZone(ob.low, ob.high, 'rgba(249, 115, 22, 0.8)', 'rgba(249, 115, 22, 0.2)', firstTime, lastTime);
            });
        }

        const poi = data.volume_profile?.poi_zone ??
            data.choch?.poi_zone ??
            data.volume_rejection?.poi_zone;
        if (poi) {
            this._addZone(poi.low, poi.high, 'rgba(147, 51, 234, 0.8)', 'rgba(147, 51, 234, 0.15)', firstTime, lastTime);
        }

        if (data.zone?.low > 0 && data.zone?.high > 0 && data.zone.low !== data.zone.high) {
            const zl = Math.min(data.zone.low, data.zone.high);
            const zh = Math.max(data.zone.low, data.zone.high);
            this._addZone(zl, zh, 'rgba(168, 85, 247, 0.8)', 'rgba(168, 85, 247, 0.12)', firstTime, lastTime);
        }

        if (data.choch?.bos_levels) {
            const isShort = data.direction === 'short';
            data.choch.bos_levels.forEach((bos, idx) => {
                if (bos.timestamp >= firstTime && bos.timestamp <= lastTime) {
                    markers.push({
                        time: bos.timestamp,
                        position: isShort ? 'aboveBar' : 'belowBar',
                        color: '#f472b6',
                        shape: isShort ? 'arrowDown' : 'arrowUp',
                        text: `B${idx + 1}`,
                    });
                }
            });
        }

        if (data.choch?.internal_levels) {
            const isShort = data.direction === 'short';
            data.choch.internal_levels.forEach((il, idx) => {
                if (il.price && il.timestamp >= firstTime && il.timestamp <= lastTime) {
                    markers.push({
                        time: il.timestamp,
                        position: isShort ? 'belowBar' : 'aboveBar',
                        color: '#22d3ee',
                        shape: 'square',
                        text: `L${idx + 1}`,
                    });
                }
            });
        }
    }

    async _loadExecutionData(symbol, firstTime, lastTime, markers) {
        await this._loadWatchlistData(symbol, firstTime, lastTime, markers);

        const res = await fetch(`/api/liquidation/execution?symbol=${symbol}`);
        const data = res.ok ? await res.json() : {};

        if (data.bos_levels) {
            const isBearish = data.htf_direction === 'bearish';
            data.bos_levels.forEach((bos, idx) => {
                if (bos.timestamp >= firstTime && bos.timestamp <= lastTime) {
                    markers.push({
                        time: bos.timestamp,
                        position: isBearish ? 'aboveBar' : 'belowBar',
                        color: '#f59e0b',
                        shape: isBearish ? 'arrowDown' : 'arrowUp',
                        text: `B${idx + 1}`,
                    });
                }
            });
        }

        if (data.break_price > 0) {
            this._candleSeries.createPriceLine({
                price: data.break_price,
                color: '#22c55e',
                lineWidth: 2,
                lineStyle: LightweightCharts.LineStyle.Dashed,
                axisLabelVisible: true,
                title: 'Entry',
            });
        }

        if (data.protected_swing > 0) {
            this._candleSeries.createPriceLine({
                price: data.protected_swing,
                color: '#ef4444',
                lineWidth: 2,
                lineStyle: LightweightCharts.LineStyle.Solid,
                axisLabelVisible: true,
                title: 'SL',
            });
        }
    }

    _addZone(low, high, lineColor, fillColor, firstTime, lastTime) {
        const series = this._chart.addBaselineSeries({
            baseValue: { type: 'price', price: low },
            topLineColor: lineColor,
            topFillColor1: fillColor,
            topFillColor2: fillColor,
            bottomLineColor: lineColor,
            bottomFillColor1: fillColor,
            bottomFillColor2: fillColor,
            lineWidth: 1,
            priceLineVisible: false,
            lastValueVisible: false,
        });

        const data = [];
        const step = Math.max(1, Math.floor((lastTime - firstTime) / 100));
        
        for (let t = firstTime; t <= lastTime; t += step) {
            data.push({ time: Math.floor(t), value: high });
        }

        if (data.length > 1) {
            series.setData(data);
            this._zoneSeries.push(series);
        }
    }

    async _captureScreenshot(callback) {
        const canvas = this._chart.takeScreenshot();

        return new Promise((resolve) => {
            canvas.toBlob(async (blob) => {
                if (callback) {
                    await fetch(callback, { method: 'POST', body: blob });
                } else {
                    window.screenshotReady = true;
                    window.screenshotBlob = blob;

                    const reader = new FileReader();
                    reader.onloadend = () => {
                        window.screenshotDataURL = reader.result;
                        document.body.setAttribute('data-screenshot-ready', 'true');
                        resolve();
                    };
                    reader.readAsDataURL(blob);
                }
            }, 'image/png');
        });
    }

    _delay(ms) {
        return new Promise(resolve => setTimeout(resolve, ms));
    }
}

document.addEventListener('DOMContentLoaded', async () => {
    const capture = new ScreenshotCapture();
    await capture.init();
});
