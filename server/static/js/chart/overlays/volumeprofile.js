/**
 * Volume Profile Overlay - Canvas-based histogram
 */

class VolumeProfileOverlay extends BaseOverlay {
    constructor(chartManager) {
        super(chartManager, 'watchlist');
        this._canvas = null;
        this._ctx = null;
        this._subscribed = false;
        this._startTime = null;
        this._endTime = null;
    }

    get vpData() {
        return this.state.data.watchlistData?.volume_profile;
    }

    get showHVNZones() {
        return this.state.isOverlayActive('hvnZones');
    }

    isActive() {
        return this.state.isOverlayActive('watchlist');
    }

    clear() {
        super.clear();
        this._removeCanvas();
    }

    draw() {
        const watchData = this.state.data.watchlistData;
        if (!watchData?.volume_profile?.has_choch) return [];

        const vp = watchData.volume_profile;
        const isShort = vp.direction === 'bearish' || watchData.direction === 'short';

        if (vp.price_levels?.length > 0) {
            this._renderHistogram(vp);
        } else {
            this._drawFallbackLines(vp);
        }

        if (vp.broken_hvn && vp.break_candle_time && vp.break_candle_time > 0) {
            this._drawBreakMarker(vp, isShort);
        }

        return [{ type: 'volumeProfile', count: 1 }];
    }

    _drawFallbackLines(vp) {
        if (vp.poc && vp.poc > 0) {
            this.addPriceLine({
                price: vp.poc,
                color: '#facc15',
                lineWidth: 2,
                lineStyle: LightweightCharts.LineStyle.Solid,
                axisLabelVisible: true,
                title: 'VP-POC',
            });
        }

        if (vp.vah && vp.vah > 0) {
            this.addPriceLine({
                price: vp.vah,
                color: '#a78bfa',
                lineWidth: 1,
                lineStyle: LightweightCharts.LineStyle.Dashed,
                axisLabelVisible: true,
                title: 'VP-VAH',
            });
        }

        if (vp.val && vp.val > 0) {
            this.addPriceLine({
                price: vp.val,
                color: '#a78bfa',
                lineWidth: 1,
                lineStyle: LightweightCharts.LineStyle.Dashed,
                axisLabelVisible: true,
                title: 'VP-VAL',
            });
        }
    }

    _drawBreakMarker(vp, isShort) {
        const breakTime = vp.break_candle_time;
        if (breakTime >= this.firstTime && breakTime <= this.lastTime) {
            this.addMarker({
                time: breakTime,
                position: isShort ? 'aboveBar' : 'belowBar',
                color: '#8b5cf6',
                shape: 'circle',
                text: 'VP-CHOCH',
            });

            if (vp.break_price && vp.break_price > 0) {
                this.addPriceLine({
                    price: vp.break_price,
                    color: '#8b5cf6',
                    lineWidth: 2,
                    lineStyle: LightweightCharts.LineStyle.Dashed,
                    axisLabelVisible: true,
                    title: 'VP-Break',
                });
            }
        }
    }

    _renderHistogram(vpData) {
        if (!this.chart || !this.candleSeries || this.candles.length === 0) return;
        if (!vpData.price_levels?.length) return;

        this._resolveTimeRange(vpData);
        this._createCanvas();
        this._drawHistogram(vpData);
        this._subscribeToChanges();
    }

    _resolveTimeRange(vpData) {
        if (vpData.start_time && vpData.end_time) {
            this._startTime = vpData.start_time;
            this._endTime = vpData.end_time;
        } else {
            const startIdx = vpData.start_idx || 0;
            const endIdx = vpData.end_idx || this.candles.length - 1;

            if (startIdx >= 0 && endIdx < this.candles.length && startIdx < endIdx) {
                this._startTime = this.candles[startIdx].time;
                this._endTime = this.candles[endIdx].time;
            }
        }
    }

    _createCanvas() {
        if (this._canvas) return;

        this._canvas = document.createElement('canvas');
        this._canvas.id = 'vp-histogram-overlay';
        this._canvas.style.cssText = 'position:absolute;left:0;top:0;pointer-events:none;z-index:5';

        const container = document.getElementById('chart');
        if (container) {
            container.style.position = 'relative';
            container.appendChild(this._canvas);
        }
    }

    _removeCanvas() {
        if (this._canvas) {
            this._canvas.remove();
            this._canvas = null;
            this._ctx = null;
        }
        this._startTime = null;
        this._endTime = null;
    }

    _subscribeToChanges() {
        if (this._subscribed || !this.chart) return;

        this.chart.timeScale().subscribeVisibleLogicalRangeChange(() => {
            if (this.vpData) {
                requestAnimationFrame(() => this._drawHistogram(this.vpData));
            }
        });
        this._subscribed = true;
    }

    _drawHistogram(vpData) {
        if (!this._canvas || !this.candleSeries || !vpData?.price_levels) return;
        if (this._startTime === null || this._endTime === null) return;

        const container = document.getElementById('chart');
        if (!container) return;

        const rect = container.getBoundingClientRect();
        const dpr = window.devicePixelRatio || 1;

        this._canvas.width = rect.width * dpr;
        this._canvas.height = rect.height * dpr;
        this._canvas.style.width = rect.width + 'px';
        this._canvas.style.height = rect.height + 'px';

        this._ctx = this._canvas.getContext('2d');
        this._ctx.scale(dpr, dpr);

        const canvasWidth = rect.width;
        const canvasHeight = rect.height;
        this._ctx.clearRect(0, 0, canvasWidth, canvasHeight);

        const startX = this.chart.timeScale().timeToCoordinate(this._startTime);
        const endX = this.chart.timeScale().timeToCoordinate(this._endTime);
        if (startX === null || endX === null) return;

        const leftX = Math.min(startX, endX);
        const rightX = Math.max(startX, endX);
        const timeRangeWidth = rightX - leftX;
        if (timeRangeWidth < 10) return;

        const colors = ChartConfig.colors.volumeProfile;
        const priceLevels = vpData.price_levels;
        const sortedPrices = priceLevels.map(l => l.price).sort((a, b) => a - b);
        const tickSize = sortedPrices.length > 1 ? sortedPrices[1] - sortedPrices[0] : 0.001;

        const minPrice = sortedPrices[0];
        const maxPrice = sortedPrices[sortedPrices.length - 1];
        const topY = this.candleSeries.priceToCoordinate(maxPrice + tickSize);
        const bottomY = this.candleSeries.priceToCoordinate(minPrice - tickSize);
        if (topY === null || bottomY === null) return;

        this._drawBackground(leftX, topY, bottomY, timeRangeWidth, colors);
        this._drawBars(priceLevels, leftX, timeRangeWidth, tickSize, colors, vpData.hvns, this.showHVNZones);
        this._drawLevelLines(vpData, leftX, rightX, canvasHeight);

        this._drawDirectionLabel(vpData, leftX, topY, bottomY);
    }

    _drawBackground(leftX, topY, bottomY, width, colors) {
        this._ctx.fillStyle = colors.background;
        this._ctx.fillRect(leftX, Math.min(topY, bottomY), width, Math.abs(bottomY - topY));

        this._ctx.strokeStyle = colors.border;
        this._ctx.lineWidth = 1;
        this._ctx.setLineDash([4, 4]);
        this._ctx.strokeRect(leftX, Math.min(topY, bottomY), width, Math.abs(bottomY - topY));
        this._ctx.setLineDash([]);
    }

    _drawBars(priceLevels, leftX, timeRangeWidth, tickSize, colors, hvns = [], showHVNColors = false) {
        const maxVolPct = Math.max(...priceLevels.map(l => l.volume_pct));
        if (maxVolPct <= 0) return;

        const histogramMaxWidth = Math.min(timeRangeWidth * 0.9, 200);

        // Color palette for different HVNs
        const hvnColors = [
            'rgba(251, 146, 60, 0.9)',   // Orange
            'rgba(168, 85, 247, 0.9)',   // Purple
            'rgba(34, 211, 238, 0.9)',   // Cyan
            'rgba(251, 191, 36, 0.9)',   // Amber
            'rgba(236, 72, 153, 0.9)',   // Pink
            'rgba(74, 222, 128, 0.9)',   // Green
            'rgba(96, 165, 250, 0.9)',   // Blue
            'rgba(248, 113, 113, 0.9)',  // Red
        ];

        // Helper to get ALL HVNs containing this price
        const getMatchingHVNs = (price) => {
            if (!showHVNColors || !hvns?.length) return [];
            const matches = [];
            for (let i = 0; i < hvns.length; i++) {
                const hvn = hvns[i];
                if (price >= hvn.low && price <= hvn.high) {
                    matches.push(i);
                }
            }
            return matches;
        };

        let levelIndex = 0;
        priceLevels.forEach(level => {
            const y = this.candleSeries.priceToCoordinate(level.price);
            if (y === null) return;

            const normalizedPct = level.volume_pct / maxVolPct;
            const barWidth = Math.max(2, normalizedPct * histogramMaxWidth);

            const yNext = this.candleSeries.priceToCoordinate(level.price - tickSize);
            let barHeight = 4;
            if (yNext !== null) {
                barHeight = Math.max(2, Math.abs(yNext - y) * 0.9);
            }

            // Get all HVNs this price belongs to
            const matchingHVNs = getMatchingHVNs(level.price);

            if (matchingHVNs.length > 0) {
                if (matchingHVNs.length === 1) {
                    // Single HVN - draw full bar with that color
                    const color = hvnColors[matchingHVNs[0] % hvnColors.length];
                    this._ctx.fillStyle = color;
                    this._ctx.fillRect(leftX, y - barHeight / 2, barWidth, barHeight);
                } else {
                    // Multiple overlapping HVNs - alternate colors based on level index
                    const colorIdx = levelIndex % matchingHVNs.length;
                    const color = hvnColors[matchingHVNs[colorIdx] % hvnColors.length];
                    this._ctx.fillStyle = color;
                    this._ctx.fillRect(leftX, y - barHeight / 2, barWidth, barHeight);
                }
            } else {
                // No HVN - use default colors
                let barColor;
                if (level.is_poc) {
                    barColor = colors.poc;
                } else if (level.in_va) {
                    barColor = colors.va;
                } else {
                    barColor = colors.outside;
                }
                this._ctx.fillStyle = barColor;
                this._ctx.fillRect(leftX, y - barHeight / 2, barWidth, barHeight);
            }

            if (level.is_poc) {
                this._ctx.strokeStyle = '#facc15';
                this._ctx.lineWidth = 2;
                this._ctx.setLineDash([]);
                this._ctx.strokeRect(leftX, y - barHeight / 2, barWidth, barHeight);
            }
            
            levelIndex++;
        });
    }

    _drawLevelLines(vpData, leftX, rightX, canvasHeight) {
        const drawLine = (price, label, color, lineStyle) => {
            if (!price || price <= 0) return;
            const y = this.candleSeries.priceToCoordinate(price);
            if (y === null || y < -50 || y > canvasHeight + 50) return;

            this._ctx.strokeStyle = color;
            this._ctx.lineWidth = label === 'POC' ? 2 : 1;
            this._ctx.setLineDash(lineStyle);

            this._ctx.beginPath();
            this._ctx.moveTo(leftX, y);
            this._ctx.lineTo(rightX, y);
            this._ctx.stroke();
            this._ctx.setLineDash([]);

            this._ctx.fillStyle = 'rgba(17, 24, 39, 0.95)';
            this._ctx.font = 'bold 10px Inter, sans-serif';
            const labelWidth = this._ctx.measureText(label).width + 8;
            this._ctx.fillRect(rightX - labelWidth - 2, y - 8, labelWidth, 16);

            this._ctx.fillStyle = color;
            this._ctx.textAlign = 'right';
            this._ctx.textBaseline = 'middle';
            this._ctx.fillText(label, rightX - 6, y);
        };

        drawLine(vpData.poc, 'POC', '#facc15', []);
        drawLine(vpData.vah, 'VAH', '#a78bfa', [4, 4]);
        drawLine(vpData.val, 'VAL', '#a78bfa', [4, 4]);
    }

    _drawHVNZones(vpData, leftX, rightX, timeRangeWidth, canvasHeight) {
        if (!vpData.hvns?.length) return;

        vpData.hvns.forEach((hvn, idx) => {
            const hvnHighY = this.candleSeries.priceToCoordinate(hvn.high);
            const hvnLowY = this.candleSeries.priceToCoordinate(hvn.low);
            if (hvnHighY === null || hvnLowY === null) return;

            const hvnTop = Math.min(hvnHighY, hvnLowY);
            const hvnBottom = Math.max(hvnHighY, hvnLowY);
            const hvnHeight = Math.abs(hvnBottom - hvnTop);

            this._ctx.fillStyle = 'rgba(251, 146, 60, 0.15)';
            this._ctx.fillRect(leftX, hvnTop, timeRangeWidth, hvnHeight);

            this._ctx.strokeStyle = 'rgba(251, 146, 60, 0.8)';
            this._ctx.lineWidth = 1;
            this._ctx.setLineDash([3, 3]);
            this._ctx.strokeRect(leftX, hvnTop, timeRangeWidth, hvnHeight);
            this._ctx.setLineDash([]);

            const hvnCenterY = (hvnTop + hvnBottom) / 2;
            const hvnLabel = `HVN${idx + 1}`;

            this._ctx.font = 'bold 9px Inter, sans-serif';
            const hvnLabelWidth = this._ctx.measureText(hvnLabel).width + 6;

            this._ctx.fillStyle = 'rgba(17, 24, 39, 0.9)';
            this._ctx.fillRect(rightX - hvnLabelWidth - 4, hvnCenterY - 7, hvnLabelWidth, 14);

            this._ctx.fillStyle = '#fb923c';
            this._ctx.textAlign = 'right';
            this._ctx.textBaseline = 'middle';
            this._ctx.fillText(hvnLabel, rightX - 7, hvnCenterY);
        });

        if (vpData.has_choch && vpData.broken_hvn) {
            this._drawBrokenHVN(vpData, leftX, timeRangeWidth);
        }
    }

    _drawBrokenHVN(vpData, leftX, timeRangeWidth) {
        const brokenHvn = vpData.broken_hvn;
        const brokenHighY = this.candleSeries.priceToCoordinate(brokenHvn.high);
        const brokenLowY = this.candleSeries.priceToCoordinate(brokenHvn.low);
        if (brokenHighY === null || brokenLowY === null) return;

        const brokenTop = Math.min(brokenHighY, brokenLowY);
        const brokenBottom = Math.max(brokenHighY, brokenLowY);
        const brokenHeight = Math.abs(brokenBottom - brokenTop);

        const brokenColor = vpData.direction === 'bullish' ? '#22c55e' : '#ef4444';
        this._ctx.strokeStyle = brokenColor;
        this._ctx.lineWidth = 2;
        this._ctx.setLineDash([]);
        this._ctx.strokeRect(leftX + 2, brokenTop, timeRangeWidth - 4, brokenHeight);

        const brokenCenterY = (brokenTop + brokenBottom) / 2;
        this._ctx.fillStyle = 'rgba(17, 24, 39, 0.95)';
        this._ctx.font = 'bold 10px Inter, sans-serif';
        const brokenLabelWidth = this._ctx.measureText('BROKEN').width + 8;
        this._ctx.fillRect(leftX + 5, brokenCenterY - 8, brokenLabelWidth, 16);

        this._ctx.fillStyle = brokenColor;
        this._ctx.textAlign = 'left';
        this._ctx.textBaseline = 'middle';
        this._ctx.fillText('BROKEN', leftX + 9, brokenCenterY);
    }

    _drawDirectionLabel(vpData, leftX, topY, bottomY) {
        const labelY = Math.min(topY, bottomY);
        if (labelY === null || labelY <= 0) return;

        const arrow = vpData.direction === 'bullish' ? '▲' : '▼';
        const hvnCount = vpData.hvns?.length || 0;
        const fullLabel = `${arrow} VP (${hvnCount} HVN)`;

        this._ctx.fillStyle = 'rgba(17, 24, 39, 0.95)';
        this._ctx.font = 'bold 11px Inter, sans-serif';
        const labelWidth = this._ctx.measureText(fullLabel).width + 10;
        this._ctx.fillRect(leftX + 2, labelY + 4, labelWidth, 18);

        this._ctx.fillStyle = vpData.direction === 'bullish' ? '#22c55e' : '#ef4444';
        this._ctx.textAlign = 'left';
        this._ctx.textBaseline = 'top';
        this._ctx.fillText(fullLabel, leftX + 7, labelY + 7);
    }

    onResize() {
        if (this.vpData && this._canvas) {
            this._drawHistogram(this.vpData);
        }
    }
}

window.VolumeProfileOverlay = VolumeProfileOverlay;
