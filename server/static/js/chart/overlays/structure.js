/**
 * Market Structure Overlay
 */

class MarketStructureOverlay extends BaseOverlay {
    constructor(chartManager) {
        super(chartManager, 'marketStructure');
        this._structureData = null;
    }

    async fetchData(symbol) {
        try {
            const res = await fetchWithExchange(`/api/chart/swingpoints?symbol=${symbol}`);
            this._structureData = res.ok ? await res.json() : null;
        } catch (e) {
            console.error('Failed to fetch market structure:', e);
            this._structureData = null;
        }
    }

    draw() {
        if (!this._structureData?.market_structure) return [];
        if (this.candles.length === 0) return [];

        const ms = this._structureData.market_structure;
        const dirTimeframe = this._structureData.timeframe || '4h';
        const chartTimeframe = document.getElementById('timeframe')?.value || '4h';

        if (dirTimeframe.toLowerCase() !== chartTimeframe.toLowerCase()) {
            return [];
        }

        const chartCandleCount = this.candles.length;
        let swingCount = 0, bosCount = 0, chochCount = 0;

        if (ms.swing_points) {
            ms.swing_points.forEach(sp => {
                const chartIdx = chartCandleCount - 1 - sp.index;
                if (sp.price > 0 && chartIdx >= 0 && chartIdx < chartCandleCount) {
                    const isHigh = sp.type === 'high';
                    const color = isHigh ? '#f59e0b' : '#06b6d4';

                    this.addMarker({
                        time: this.candles[chartIdx].time,
                        position: isHigh ? 'aboveBar' : 'belowBar',
                        color,
                        shape: isHigh ? 'arrowDown' : 'arrowUp',
                        text: sp.label || (isHigh ? 'H' : 'L'),
                    });
                    swingCount++;
                }
            });
        }

        if (ms.structure_events) {
            ms.structure_events.forEach(event => {
                const chartIdx = chartCandleCount - 1 - event.break_index;
                if (chartIdx >= 0 && chartIdx < chartCandleCount) {
                    if (event.type === 'BOS') {
                        const isBearish = event.direction === 'bearish';
                        this.addMarker({
                            time: this.candles[chartIdx].time,
                            position: isBearish ? 'belowBar' : 'aboveBar',
                            color: '#3b82f6',
                            shape: 'circle',
                            text: 'BOS',
                        });
                        bosCount++;
                    } else if (event.type === 'CHOCH') {
                        const isBearish = event.direction === 'bearish';
                        this.addMarker({
                            time: this.candles[chartIdx].time,
                            position: isBearish ? 'belowBar' : 'aboveBar',
                            color: '#ef4444',
                            shape: 'square',
                            text: 'CHOCH',
                        });

                        this.addPriceLine({
                            price: event.swing_price,
                            color: '#ef4444',
                            lineWidth: 2,
                            lineStyle: LightweightCharts.LineStyle.Dashed,
                            axisLabelVisible: true,
                            title: `CHOCH→${event.direction}`,
                        });
                        chochCount++;
                    }
                }
            });
        }

        return [{ type: 'marketStructure', swingCount, bosCount, chochCount }];
    }
}

/**
 * Order Manager BOS Overlay
 */

class OrderManagerBOSOverlay extends BaseOverlay {
    constructor(chartManager) {
        super(chartManager, 'omBos');
        this._omData = null;
    }

    async fetchData(symbol, timeframe, limit) {
        try {
            const res = await fetchWithExchange(
                `/api/chart/ordermanager-bos?symbol=${symbol}&timeframe=${timeframe}&limit=${limit}`
            );
            this._omData = res.ok ? await res.json() : null;
        } catch (e) {
            console.error('Failed to fetch order manager BOS:', e);
            this._omData = null;
        }
    }

    draw() {
        if (!this._omData?.has_trade_data) return [];

        const data = this._omData;
        const isShort = data.side === 'short' || data.side === 'sell';
        let bosCount = 0, internalCount = 0;

        if (data.bos_chain?.length) {
            data.bos_chain.forEach((bos, idx) => {
                if (bos.timestamp >= this.firstTime && bos.timestamp <= this.lastTime) {
                    const isEntry = bos.type === 'entry';
                    this.addMarker({
                        time: bos.timestamp,
                        position: isShort ? 'belowBar' : 'aboveBar',
                        color: isEntry ? '#22c55e' : '#3b82f6',
                        shape: isEntry ? 'circle' : (isShort ? 'arrowDown' : 'arrowUp'),
                        text: isEntry ? 'E' : `B${idx}`,
                    });
                    bosCount++;
                }
            });
        }

        if (data.internal_levels?.length) {
            data.internal_levels.forEach((il, idx) => {
                if (il.timestamp >= this.firstTime && il.timestamp <= this.lastTime) {
                    this.addMarker({
                        time: il.timestamp,
                        position: isShort ? 'aboveBar' : 'belowBar',
                        color: '#f59e0b',
                        shape: 'square',
                        text: `I${idx + 1}`,
                    });
                    internalCount++;
                }
            });
        }

        if (data.entry_price > 0) {
            this.addPriceLine({
                price: data.entry_price,
                color: '#22c55e',
                lineWidth: 2,
                lineStyle: LightweightCharts.LineStyle.Dashed,
                axisLabelVisible: true,
                title: `Entry (${data.side})`,
            });
        }

        return [{ type: 'omBos', bosCount, internalCount }];
    }
}

window.MarketStructureOverlay = MarketStructureOverlay;
window.OrderManagerBOSOverlay = OrderManagerBOSOverlay;
