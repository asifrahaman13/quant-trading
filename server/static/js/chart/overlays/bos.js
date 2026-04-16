/**
 * BOS (Break of Structure) Overlays
 */

class BOSOverlay extends BaseOverlay {
    constructor(chartManager) {
        super(chartManager, 'bos');
    }

    draw() {
        const watchData = this.state.data.watchlistData;
        if (!watchData?.choch?.bos_levels?.length) return [];

        const direction = watchData.direction;
        const isShort = direction === 'short';
        const colors = ChartConfig.colors;
        let bosCount = 0;

        watchData.choch.bos_levels.forEach((bos, idx) => {
            if (bos.timestamp >= this.firstTime && bos.timestamp <= this.lastTime) {
                const isValid = bos.is_valid !== false;
                const color = isValid ? colors.bos : colors.bosInvalid;

                this.addMarker({
                    time: bos.timestamp,
                    position: isShort ? 'aboveBar' : 'belowBar',
                    color,
                    shape: isShort ? 'arrowDown' : 'arrowUp',
                    text: isValid ? `B${idx + 1}` : `B${idx + 1}*`,
                });
                bosCount++;
            }
        });

        // BOS-chain-aligned pattern markers (B1/B2/B3 from aligned continuation)
        const aligned = watchData?.bos_chain_aligned;
        if (aligned?.has_pattern) {
            const points = [
                { t: aligned.bos1_time, label: 'A1' },
                { t: aligned.bos2_time, label: 'A2' },
                { t: aligned.bos3_time, label: 'A3' },
            ];
            points.forEach(p => {
                if (p.t && p.t >= this.firstTime && p.t <= this.lastTime) {
                    this.addMarker({
                        time: p.t,
                        position: isShort ? 'aboveBar' : 'belowBar',
                        color: '#22c55e',
                        shape: 'circle',
                        text: p.label,
                    });
                }
            });
        }

        if (watchData.choch.internal_levels?.length) {
            watchData.choch.internal_levels.forEach((il, idx) => {
                if (il.price && il.price > 0) {
                    const isValid = il.is_valid !== false;
                    const color = isValid ? colors.internal : colors.bosInvalid;
                    
                    let text = isValid ? `I${idx + 1}` : `I${idx + 1}*`;
                    if (!isValid && il.invalid_reason === 'no_retracement' && il.retracement_pct !== undefined) {
                        text = `I${idx + 1}(${Math.round(il.retracement_pct * 100)}%)`;
                    }

                    this.addMarker({
                        time: il.timestamp,
                        position: isShort ? 'belowBar' : 'aboveBar',
                        color,
                        shape: 'square',
                        text,
                    });
                }
            });
        }

        this._drawLiquiditySweep(watchData, isShort);

        return [{ type: 'bos', count: bosCount }];
    }

    _drawLiquiditySweep(watchData, isShort) {
        if (!watchData.choch?.poi_zone?.algorithm === 'liquidity_sweep') return;

        const colors = ChartConfig.colors;

        if (watchData.choch.sweep_candle_time && watchData.choch.sweep_candle_time > 0) {
            const sweepTime = watchData.choch.sweep_candle_time;
            const sweepPrice = isShort ? watchData.choch.sweep_high : watchData.choch.sweep_low;

            if (sweepTime >= this.firstTime && sweepTime <= this.lastTime) {
                this.addMarker({
                    time: sweepTime,
                    position: isShort ? 'aboveBar' : 'belowBar',
                    color: colors.sweep,
                    shape: 'circle',
                    text: 'SWEEP',
                });

                if (sweepPrice && sweepPrice > 0) {
                    this.addPriceLine({
                        price: sweepPrice,
                        color: colors.sweep,
                        lineWidth: 1,
                        lineStyle: LightweightCharts.LineStyle.Dotted,
                        axisLabelVisible: true,
                        title: 'SWEEP',
                    });
                }
            }
        }

        if (watchData.choch.internal_level && watchData.choch.internal_level > 0) {
            this.addPriceLine({
                price: watchData.choch.internal_level,
                color: '#f97316',
                lineWidth: 2,
                lineStyle: LightweightCharts.LineStyle.Dashed,
                axisLabelVisible: true,
                title: 'LS-INT',
            });
        }
    }
}

class ExecutionOverlay extends BaseOverlay {
    constructor(chartManager) {
        super(chartManager, 'execution');
        this._executionData = null;
    }

    async fetchData(symbol) {
        try {
            const res = await fetchWithExchange(`/api/liquidation/execution?symbol=${symbol}`);
            this._executionData = res.ok ? await res.json() : null;
        } catch (e) {
            console.error('Failed to fetch execution data:', e);
            this._executionData = null;
        }
    }

    draw() {
        if (!this._executionData?.bos_levels?.length) return [];

        const data = this._executionData;
        const isBearish = data.htf_direction === 'bearish' || data.choch_direction === 'bearish';
        const colors = ChartConfig.colors;
        let bosCount = 0, internalCount = 0;

        data.bos_levels.forEach((bos, idx) => {
            if (bos.timestamp >= this.firstTime && bos.timestamp <= this.lastTime) {
                const isValid = bos.is_valid !== false;
                const color = isValid ? '#f59e0b' : colors.bosInvalid;

                this.addMarker({
                    time: bos.timestamp,
                    position: isBearish ? 'aboveBar' : 'belowBar',
                    color,
                    shape: isBearish ? 'arrowDown' : 'arrowUp',
                    text: isValid ? `B${idx + 1}` : `B${idx + 1}*`,
                });
                bosCount++;
            }
        });

        if (data.internal_levels?.length) {
            data.internal_levels.forEach((il, idx) => {
                if (il.timestamp >= this.firstTime && il.timestamp <= this.lastTime) {
                    const isValid = il.is_valid !== false;
                    const color = isValid ? '#ec4899' : colors.bosInvalid;
                    
                    let text = isValid ? `I${idx + 1}` : `I${idx + 1}*`;
                    if (!isValid && il.invalid_reason === 'no_retracement' && il.retracement_pct !== undefined) {
                        text = `I${idx + 1}(${Math.round(il.retracement_pct * 100)}%)`;
                    }

                    this.addMarker({
                        time: il.timestamp,
                        position: isBearish ? 'belowBar' : 'aboveBar',
                        color,
                        shape: 'square',
                        text,
                    });
                    internalCount++;
                }
            });
        }

        this._drawExecutionLevels(data, isBearish);

        return [{ type: 'execution', bosCount, internalCount }];
    }

    _drawExecutionLevels(data, isBearish) {
        if (data.internal_level && data.internal_level > 0) {
            this.addPriceLine({
                price: data.internal_level,
                color: '#ec4899',
                lineWidth: 1,
                lineStyle: LightweightCharts.LineStyle.Dotted,
                axisLabelVisible: true,
                title: 'EXEC INT',
            });
        }

        if (data.protected_swing && data.protected_swing > 0) {
            this.addPriceLine({
                price: data.protected_swing,
                color: '#ef4444',
                lineWidth: 2,
                lineStyle: LightweightCharts.LineStyle.Solid,
                axisLabelVisible: true,
                title: 'SL',
            });
        }

        if (data.has_choch && data.break_price && data.break_price > 0) {
            const algoTitle = data.algorithm === 'liquidity_sweep' ? 'LS-CHOCH' : 'CHOCH';
            this.addPriceLine({
                price: data.break_price,
                color: '#22c55e',
                lineWidth: 2,
                lineStyle: LightweightCharts.LineStyle.Dashed,
                axisLabelVisible: true,
                title: algoTitle,
            });

            if (data.algorithm === 'liquidity_sweep') {
                this._drawLiquiditySweepExecution(data, isBearish);
            }
        }
    }

    _drawLiquiditySweepExecution(data, isBearish) {
        if (data.sweep_candle_time && data.sweep_candle_time > 0) {
            const sweepPrice = isBearish ? data.sweep_high : data.sweep_low;

            if (sweepPrice && sweepPrice > 0) {
                this.addMarker({
                    time: data.sweep_candle_time,
                    position: isBearish ? 'aboveBar' : 'belowBar',
                    color: '#a855f7',
                    shape: 'circle',
                    text: 'SWEEP',
                });

                this.addPriceLine({
                    price: sweepPrice,
                    color: '#a855f7',
                    lineWidth: 1,
                    lineStyle: LightweightCharts.LineStyle.Dotted,
                    axisLabelVisible: true,
                    title: 'SWEEP',
                });
            }
        }

        if (data.internal_level && data.internal_level > 0) {
            this.addPriceLine({
                price: data.internal_level,
                color: '#f97316',
                lineWidth: 2,
                lineStyle: LightweightCharts.LineStyle.Dashed,
                axisLabelVisible: true,
                title: 'LS-INT',
            });

            if (data.internal_level_time && data.internal_level_time > 0) {
                this.addMarker({
                    time: data.internal_level_time,
                    position: isBearish ? 'belowBar' : 'aboveBar',
                    color: '#f97316',
                    shape: 'square',
                    text: 'INT',
                });
            }
        }
    }
}

window.BOSOverlay = BOSOverlay;
window.ExecutionOverlay = ExecutionOverlay;
