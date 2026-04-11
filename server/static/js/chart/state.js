/**
 * Chart State Manager - Centralized state for chart overlays and data
 */

class ChartState extends Core.EventEmitter {
    constructor() {
        super();
        
        this._overlays = {
            zones: false,
            targets: false,
            watchlist: true,
            marketStructure: false,
            bos: false,
            omBos: false,
            execution: false,
            executionVP: false,
            sessions: false,
            hvnZones: false,
        };
        
        this._filters = {
            zones: new Set(['ote', 'order_block', 'fvg', 'swing', 'eqh', 'eql']),
            watchlist: { fvg: true, ob: true, poi: true },
        };
        
        this._data = {
            candles: [],
            allCandles: [],
            liquidationZones: [],
            watchlistData: null,
            volumeProfile: null,
            executionVPData: null,
        };
        
        this._history = {
            isLoading: false,
            oldestTime: 0,
            hasMore: true,
        };
        
        this._autoRefresh = {
            interval: null,
            lastCandleTime: 0,
        };
        
        this._precision = 2;
    }

    get overlays() { return { ...this._overlays }; }
    get filters() { return this._filters; }
    get data() { return this._data; }
    get history() { return this._history; }
    get precision() { return this._precision; }

    toggleOverlay(name) {
        if (name in this._overlays) {
            this._overlays[name] = !this._overlays[name];
            this.emit('overlay:change', name, this._overlays[name]);
            return this._overlays[name];
        }
        return null;
    }

    setOverlay(name, value) {
        if (name in this._overlays) {
            this._overlays[name] = value;
            this.emit('overlay:change', name, value);
        }
    }

    isOverlayActive(name) {
        return this._overlays[name] || false;
    }

    toggleZoneFilter(filter) {
        if (this._filters.zones.has(filter)) {
            this._filters.zones.delete(filter);
        } else {
            this._filters.zones.add(filter);
        }
        this.emit('filter:change', 'zones', this._filters.zones);
    }

    setWatchlistFilter(type, value) {
        this._filters.watchlist[type] = value;
        this.emit('filter:change', 'watchlist', this._filters.watchlist);
    }

    setCandles(candles) {
        this._data.candles = candles;
        this._data.allCandles = [...candles];
        if (candles.length > 0) {
            this._history.oldestTime = candles[0].time;
            this._autoRefresh.lastCandleTime = candles[candles.length - 1].time;
        }
        this.emit('data:candles', candles);
    }

    appendCandles(newCandles) {
        const existingTimes = new Set(this._data.allCandles.map(c => c.time));
        const unique = newCandles.filter(c => !existingTimes.has(c.time));
        
        if (unique.length > 0) {
            this._data.allCandles = [...unique, ...this._data.allCandles];
            this._history.oldestTime = this._data.allCandles[0].time;
            this.emit('data:history', this._data.allCandles);
        }
        return unique.length;
    }

    updateLatestCandle(candle) {
        if (this._data.allCandles.length > 0) {
            const lastIdx = this._data.allCandles.length - 1;
            if (this._data.allCandles[lastIdx].time === candle.time) {
                this._data.allCandles[lastIdx] = candle;
            } else {
                this._data.allCandles.push(candle);
                this._autoRefresh.lastCandleTime = candle.time;
            }
        }
        this.emit('data:update', candle);
    }

    setWatchlistData(data) {
        this._data.watchlistData = data;
        this.emit('data:watchlist', data);
    }

    setVolumeProfile(data) {
        this._data.volumeProfile = data;
        this.emit('data:volumeProfile', data);
    }

    setPrecision(precision) {
        this._precision = precision;
        this.emit('precision:change', precision);
    }

    setHistoryLoading(loading) {
        this._history.isLoading = loading;
    }

    setHasMoreHistory(hasMore) {
        this._history.hasMore = hasMore;
    }

    resetHistory() {
        this._data.allCandles = [];
        this._history.oldestTime = 0;
        this._history.hasMore = true;
        this._history.isLoading = false;
    }

    reset() {
        this._data = {
            candles: [],
            allCandles: [],
            liquidationZones: [],
            watchlistData: null,
            volumeProfile: null,
            executionVPData: null,
        };
        this.resetHistory();
        this.emit('reset');
    }
}

window.ChartState = ChartState;
