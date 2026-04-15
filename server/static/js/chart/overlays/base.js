/**
 * Base Overlay class for chart overlays
 */

class BaseOverlay {
    constructor(chartManager, name) {
        this.chartManager = chartManager;
        this.name = name;
        this._series = [];
        this._priceLines = [];
        this._markers = [];
    }

    get chart() { return this.chartManager.chart; }
    get candleSeries() { return this.chartManager.candleSeries; }
    get state() { return this.chartManager.state; }
    get candles() { return this.state.data.allCandles; }

    get firstTime() {
        return this.candles.length > 0 ? this.candles[0].time : 0;
    }

    get lastTime() {
        return this.candles.length > 0 ? this.candles[this.candles.length - 1].time : 0;
    }

    isActive() {
        return this.state.isOverlayActive(this.name);
    }

    clear() {
        this._series.forEach(s => {
            try { this.chart.removeSeries(s); } catch (e) {}
        });
        this._priceLines.forEach(pl => {
            try { this.candleSeries.removePriceLine(pl); } catch (e) {}
        });
        this._series = [];
        this._priceLines = [];
        this._markers = [];
    }

    render() {
        this.clear();
        if (!this.isActive()) return [];
        return this.draw();
    }

    draw() {
        return [];
    }

    addBaselineSeries(options) {
        const series = this.chart.addBaselineSeries(options);
        this._series.push(series);
        return series;
    }

    addPriceLine(options) {
        const priceLine = this.candleSeries.createPriceLine(options);
        this._priceLines.push(priceLine);
        return priceLine;
    }

    addMarker(marker) {
        this._markers.push(marker);
        return marker;
    }

    getMarkers() {
        return this._markers;
    }

    createZoneSeries(low, high, lineColor, fillColor, lineWidth = 1) {
        const series = this.addBaselineSeries({
            baseValue: { type: 'price', price: low },
            topLineColor: lineColor,
            topFillColor1: fillColor,
            topFillColor2: fillColor,
            bottomLineColor: lineColor,
            bottomFillColor1: fillColor,
            bottomFillColor2: fillColor,
            lineWidth,
            priceLineVisible: false,
            lastValueVisible: false,
        });

        const data = this.createZoneData(high);
        if (data.length > 0) {
            let seriesData = data;
            // Baseline band may not render with a single point when the time range is non-empty.
            if (seriesData.length === 1 && this.lastTime > this.firstTime) {
                seriesData = [...seriesData, { time: this.lastTime, value: seriesData[0].value }];
            }
            series.setData(seriesData);
        }
        return series;
    }

    createZoneData(value) {
        const data = [];
        const step = Math.max(1, Math.floor((this.lastTime - this.firstTime) / 100));
        
        for (let t = this.firstTime; t <= this.lastTime; t += step) {
            data.push({ time: Math.floor(t), value });
        }
        
        if (data.length > 0 && data[data.length - 1].time < this.lastTime) {
            data.push({ time: this.lastTime, value });
        }

        return data;
    }
}

window.BaseOverlay = BaseOverlay;
