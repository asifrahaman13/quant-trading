/**
 * Execution Volume Profile Overlay
 * Displays the Volume Profile used for SL calculation during trade execution.
 * Draws histogram within the candle time range (like watchlist VP).
 */

class ExecutionVPOverlay extends BaseOverlay {
    constructor(chartManager) {
        super(chartManager, 'executionVP');
        this._canvas = null;
        this._ctx = null;
        this._subscribed = false;
        this._startTime = null;
        this._endTime = null;
    }

    get vpData() {
        return this.state.data.executionVPData;
    }

    isActive() {
        return this.state.isOverlayActive('executionVP');
    }

    clear() {
        super.clear();
        this._removeCanvas();
    }

    draw() {
        const vp = this.vpData;
        if (!vp) return [];

        // Resolve time range from the VP data
        this._resolveTimeRange(vp);

        // Draw histogram on canvas within the time range
        if (vp.price_levels?.length > 0) {
            this._createCanvas();
            this._subscribeToChanges();
            this._drawHistogram(vp);
        }

        // Draw price lines for key levels
        this._drawPriceLines(vp);

        // Draw HVN zones if available
        this._drawHVNZones(vp);

        return [{ type: 'executionVP', count: 1 }];
    }

    _resolveTimeRange(vp) {
        // Use start_time and end_time from the VP data
        if (vp.start_time && vp.end_time) {
            // Parse ISO timestamps to Unix seconds
            this._startTime = new Date(vp.start_time).getTime() / 1000;
            this._endTime = new Date(vp.end_time).getTime() / 1000;
        } else if (vp.start_idx !== undefined && vp.end_idx !== undefined && this.candles.length > 0) {
            // Fallback to indices
            const startIdx = Math.max(0, vp.start_idx);
            const endIdx = Math.min(this.candles.length - 1, vp.end_idx);
            if (startIdx < endIdx) {
                this._startTime = this.candles[startIdx].time;
                this._endTime = this.candles[endIdx].time;
            }
        }
    }

    _drawPriceLines(vp) {
        // POC line (orange)
        if (vp.poc > 0) {
            this.addPriceLine({
                price: vp.poc,
                color: '#f59e0b',
                lineWidth: 2,
                lineStyle: LightweightCharts.LineStyle.Solid,
                axisLabelVisible: true,
                title: 'E-POC',
            });
        }

        // VAH line
        if (vp.vah > 0) {
            this.addPriceLine({
                price: vp.vah,
                color: '#f97316',
                lineWidth: 1,
                lineStyle: LightweightCharts.LineStyle.Dashed,
                axisLabelVisible: false,
                title: 'E-VAH',
            });
        }

        // VAL line
        if (vp.val > 0) {
            this.addPriceLine({
                price: vp.val,
                color: '#f97316',
                lineWidth: 1,
                lineStyle: LightweightCharts.LineStyle.Dashed,
                axisLabelVisible: false,
                title: 'E-VAL',
            });
        }

        // Calculated SL line (red)
        if (vp.calculated_sl > 0) {
            this.addPriceLine({
                price: vp.calculated_sl,
                color: '#ef4444',
                lineWidth: 2,
                lineStyle: LightweightCharts.LineStyle.Solid,
                axisLabelVisible: true,
                title: `SL (${vp.sl_source || 'vp'})`,
            });
        }

        // Entry price line (green)
        if (vp.entry_price > 0) {
            this.addPriceLine({
                price: vp.entry_price,
                color: '#22c55e',
                lineWidth: 2,
                lineStyle: LightweightCharts.LineStyle.Solid,
                axisLabelVisible: true,
                title: 'Entry',
            });
        }
    }

    _drawHVNZones(vp) {
        if (!vp.hvns?.length) return;
        if (this._startTime === null || this._endTime === null) return;

        vp.hvns.forEach((hvn, idx) => {
            const isEntryHVN = idx === vp.entry_hvn_idx;
            const isSLHVN = idx === vp.sl_hvn_idx;

            let color, borderColor;
            if (isEntryHVN) {
                color = 'rgba(34, 197, 94, 0.2)';
                borderColor = '#22c55e';
            } else if (isSLHVN) {
                color = 'rgba(239, 68, 68, 0.2)';
                borderColor = '#ef4444';
            } else {
                color = 'rgba(251, 146, 60, 0.15)';
                borderColor = '#fb923c';
            }

            this.addBox({
                lowPrice: hvn.low,
                highPrice: hvn.high,
                earlyTime: this._startTime,
                lateTime: this._endTime,
                borderColor: borderColor,
                borderWidth: isEntryHVN || isSLHVN ? 2 : 1,
                borderStyle: LightweightCharts.LineStyle.Solid,
                fillColor: color,
                borderVisible: true,
                axisLabelVisible: false,
                title: isEntryHVN ? 'Entry HVN' : (isSLHVN ? 'SL HVN' : `HVN ${idx + 1}`),
            });
        });
    }

    _createCanvas() {
        if (this._canvas) return;

        this._canvas = document.createElement('canvas');
        this._canvas.id = 'exec-vp-overlay';
        this._canvas.style.cssText = 'position:absolute;left:0;top:0;pointer-events:none;z-index:6';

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
        this._subscribed = false;
        this._startTime = null;
        this._endTime = null;
    }

    _subscribeToChanges() {
        if (this._subscribed || !this.chart) return;

        this.chart.timeScale().subscribeVisibleLogicalRangeChange(() => {
            const vp = this.vpData;
            if (vp?.price_levels) {
                requestAnimationFrame(() => this._drawHistogram(vp));
            }
        });
        this._subscribed = true;
    }

    _drawHistogram(vp) {
        if (!this._canvas || !this.candleSeries || !vp?.price_levels?.length) return;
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

        // Get X coordinates for the time range
        const startX = this.chart.timeScale().timeToCoordinate(this._startTime);
        const endX = this.chart.timeScale().timeToCoordinate(this._endTime);
        if (startX === null || endX === null) return;

        const leftX = Math.min(startX, endX);
        const rightX = Math.max(startX, endX);
        const timeRangeWidth = rightX - leftX;
        if (timeRangeWidth < 10) return;

        const priceLevels = vp.price_levels;
        const sortedPrices = priceLevels.map(l => l.price).sort((a, b) => a - b);
        const tickSize = sortedPrices.length > 1 ? sortedPrices[1] - sortedPrices[0] : 0.001;

        const minPrice = sortedPrices[0];
        const maxPrice = sortedPrices[sortedPrices.length - 1];
        const topY = this.candleSeries.priceToCoordinate(maxPrice + tickSize);
        const bottomY = this.candleSeries.priceToCoordinate(minPrice - tickSize);
        if (topY === null || bottomY === null) return;

        // Draw background
        this._drawBackground(leftX, topY, bottomY, timeRangeWidth);

        // Draw bars with HVN coloring when toggle is active
        const showHVNColors = this.state.isOverlayActive('hvnZones');
        this._drawBars(priceLevels, leftX, timeRangeWidth, tickSize, vp.hvns, vp.entry_hvn_idx, vp.sl_hvn_idx, showHVNColors);

        // Draw level lines (POC, VAH, VAL) on canvas
        this._drawLevelLines(vp, leftX, rightX, canvasHeight);

        // Draw direction label
        this._drawDirectionLabel(vp, leftX, topY, bottomY);
    }

    _drawBackground(leftX, topY, bottomY, width) {
        this._ctx.fillStyle = 'rgba(249, 115, 22, 0.05)';
        this._ctx.fillRect(leftX, Math.min(topY, bottomY), width, Math.abs(bottomY - topY));

        this._ctx.strokeStyle = 'rgba(249, 115, 22, 0.3)';
        this._ctx.lineWidth = 1;
        this._ctx.setLineDash([4, 4]);
        this._ctx.strokeRect(leftX, Math.min(topY, bottomY), width, Math.abs(bottomY - topY));
        this._ctx.setLineDash([]);
    }

    _drawBars(priceLevels, leftX, timeRangeWidth, tickSize, hvns = [], entryHVNIdx = -1, slHVNIdx = -1, showHVNColors = false) {
        const maxVolume = Math.max(...priceLevels.map(l => l.volume || l.volume_pct || 0));
        if (maxVolume <= 0) return;

        const histogramMaxWidth = Math.min(timeRangeWidth * 0.9, 200);

        // Color palette for different HVNs (excluding entry/SL which have special colors)
        const hvnColors = [
            'rgba(251, 146, 60, 0.9)',   // Orange
            'rgba(168, 85, 247, 0.9)',   // Purple
            'rgba(34, 211, 238, 0.9)',   // Cyan
            'rgba(251, 191, 36, 0.9)',   // Amber
            'rgba(236, 72, 153, 0.9)',   // Pink
            'rgba(74, 222, 128, 0.9)',   // Green (light)
            'rgba(96, 165, 250, 0.9)',   // Blue
            'rgba(248, 113, 113, 0.9)',  // Red (light)
        ];

        // Helper to get color for a specific HVN index
        const getColorForHVN = (hvnIdx) => {
            if (hvnIdx === entryHVNIdx) {
                return 'rgba(34, 197, 94, 0.9)'; // Green for Entry HVN
            } else if (hvnIdx === slHVNIdx) {
                return 'rgba(239, 68, 68, 0.9)'; // Red for SL HVN
            } else {
                return hvnColors[hvnIdx % hvnColors.length];
            }
        };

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

            const volume = level.volume || level.volume_pct || 0;
            const normalizedPct = volume / maxVolume;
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
                    const color = getColorForHVN(matchingHVNs[0]);
                    this._ctx.fillStyle = color;
                    this._ctx.fillRect(leftX, y - barHeight / 2, barWidth, barHeight);
                } else {
                    // Multiple overlapping HVNs - alternate colors based on level index
                    // This creates a striped effect across the overlapping region
                    const colorIdx = levelIndex % matchingHVNs.length;
                    const hvnIdx = matchingHVNs[colorIdx];
                    const color = getColorForHVN(hvnIdx);
                    
                    this._ctx.fillStyle = color;
                    this._ctx.fillRect(leftX, y - barHeight / 2, barWidth, barHeight);
                }
            } else {
                // No HVN - use default colors
                let barColor;
                if (level.is_poc) {
                    barColor = 'rgba(245, 158, 11, 0.8)';
                } else if (level.in_va) {
                    barColor = 'rgba(249, 115, 22, 0.6)';
                } else {
                    barColor = 'rgba(148, 163, 184, 0.4)';
                }
                this._ctx.fillStyle = barColor;
                this._ctx.fillRect(leftX, y - barHeight / 2, barWidth, barHeight);
            }

            if (level.is_poc) {
                this._ctx.strokeStyle = '#f59e0b';
                this._ctx.lineWidth = 2;
                this._ctx.setLineDash([]);
                this._ctx.strokeRect(leftX, y - barHeight / 2, barWidth, barHeight);
            }
            
            levelIndex++;
        });
    }

    _drawLevelLines(vp, leftX, rightX, canvasHeight) {
        const drawLine = (price, label, color, lineStyle) => {
            if (!price || price <= 0) return;
            const y = this.candleSeries.priceToCoordinate(price);
            if (y === null || y < -50 || y > canvasHeight + 50) return;

            this._ctx.strokeStyle = color;
            this._ctx.lineWidth = label === 'E-POC' ? 2 : 1;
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

        drawLine(vp.poc, 'E-POC', '#f59e0b', []);
        drawLine(vp.vah, 'E-VAH', '#f97316', [4, 4]);
        drawLine(vp.val, 'E-VAL', '#f97316', [4, 4]);
        drawLine(vp.calculated_sl, 'SL', '#ef4444', []);
        drawLine(vp.entry_price, 'Entry', '#22c55e', []);
    }

    _drawHVNZonesOnCanvas(vp, leftX, timeRangeWidth) {
        if (!vp.hvns?.length) return;

        vp.hvns.forEach((hvn, idx) => {
            const hvnHighY = this.candleSeries.priceToCoordinate(hvn.high);
            const hvnLowY = this.candleSeries.priceToCoordinate(hvn.low);
            if (hvnHighY === null || hvnLowY === null) return;

            const hvnTop = Math.min(hvnHighY, hvnLowY);
            const hvnBottom = Math.max(hvnHighY, hvnLowY);
            const hvnHeight = Math.abs(hvnBottom - hvnTop);

            const isEntryHVN = idx === vp.entry_hvn_idx;
            const isSLHVN = idx === vp.sl_hvn_idx;

            // Choose color based on HVN type
            let fillColor, borderColor;
            if (isEntryHVN) {
                fillColor = 'rgba(34, 197, 94, 0.2)';
                borderColor = '#22c55e';
            } else if (isSLHVN) {
                fillColor = 'rgba(239, 68, 68, 0.2)';
                borderColor = '#ef4444';
            } else {
                fillColor = 'rgba(251, 146, 60, 0.15)';
                borderColor = '#fb923c';
            }

            // Draw HVN zone fill
            this._ctx.fillStyle = fillColor;
            this._ctx.fillRect(leftX, hvnTop, timeRangeWidth, hvnHeight);

            // Draw HVN zone border
            this._ctx.strokeStyle = borderColor;
            this._ctx.lineWidth = isEntryHVN || isSLHVN ? 2 : 1;
            this._ctx.setLineDash([3, 3]);
            this._ctx.strokeRect(leftX, hvnTop, timeRangeWidth, hvnHeight);
            this._ctx.setLineDash([]);

            // Draw HVN label
            const hvnCenterY = (hvnTop + hvnBottom) / 2;
            let hvnLabel;
            if (isEntryHVN) {
                hvnLabel = 'Entry HVN';
            } else if (isSLHVN) {
                hvnLabel = 'SL HVN';
            } else {
                hvnLabel = `HVN${idx + 1}`;
            }

            this._ctx.font = 'bold 9px Inter, sans-serif';
            const hvnLabelWidth = this._ctx.measureText(hvnLabel).width + 6;

            this._ctx.fillStyle = 'rgba(17, 24, 39, 0.9)';
            this._ctx.fillRect(leftX + timeRangeWidth - hvnLabelWidth - 4, hvnCenterY - 7, hvnLabelWidth, 14);

            this._ctx.fillStyle = borderColor;
            this._ctx.textAlign = 'right';
            this._ctx.textBaseline = 'middle';
            this._ctx.fillText(hvnLabel, leftX + timeRangeWidth - 7, hvnCenterY);
        });
    }

    _drawDirectionLabel(vp, leftX, topY, bottomY) {
        const labelY = Math.min(topY, bottomY);
        if (labelY === null || labelY <= 0) return;

        const direction = vp.direction || 'short';
        const arrow = direction === 'long' ? '▲' : '▼';
        const hvnCount = vp.hvns?.length || 0;
        const fullLabel = `${arrow} Exec VP (${hvnCount} HVN)`;

        this._ctx.fillStyle = 'rgba(17, 24, 39, 0.95)';
        this._ctx.font = 'bold 11px Inter, sans-serif';
        const labelWidth = this._ctx.measureText(fullLabel).width + 10;
        this._ctx.fillRect(leftX + 2, labelY + 4, labelWidth, 18);

        this._ctx.fillStyle = direction === 'long' ? '#22c55e' : '#ef4444';
        this._ctx.textAlign = 'left';
        this._ctx.textBaseline = 'top';
        this._ctx.fillText(fullLabel, leftX + 7, labelY + 7);
    }

    onResize() {
        const vp = this.vpData;
        if (vp?.price_levels && this._canvas) {
            this._drawHistogram(vp);
        }
    }
}

// Export for use in chart manager
if (typeof window !== 'undefined') {
    window.ExecutionVPOverlay = ExecutionVPOverlay;
}
