/**
 * Liquidation Zones Overlay
 */

class ZonesOverlay extends BaseOverlay {
    constructor(chartManager) {
        super(chartManager, 'zones');
    }

    draw() {
        const zones = this.chartManager.liquidationData || [];
        const activeFilters = this.state.filters.zones;
        const colors = ChartConfig.colors;
        let count = 0;

        zones.forEach(zone => {
            const isBuy = zone.side === 'buy';
            const isZone = zone.low && zone.high && zone.low !== zone.high;
            const isTarget = zone.type === 'liquidity_target';

            if (isTarget) return;
            if (!isZone) return;
            if (zone.origin && !activeFilters.has(zone.origin)) return;

            const lineColor = isBuy ? colors.support : colors.resistance;
            const fillColor = isBuy ? colors.supportFill : colors.resistanceFill;

            this.createZoneSeries(zone.low, zone.high, lineColor, fillColor);

            const label = zone.origin 
                ? `${isBuy ? 'Support' : 'Resistance'} (${zone.origin})`
                : (isBuy ? 'Support' : 'Resistance');

            this.addPriceLine({
                price: (zone.low + zone.high) / 2,
                color: lineColor,
                lineWidth: 0,
                axisLabelVisible: true,
                title: label,
            });

            count++;
        });

        return [{ type: 'zones', count }];
    }
}

/**
 * Liquidity Targets Overlay
 */

class TargetsOverlay extends BaseOverlay {
    constructor(chartManager) {
        super(chartManager, 'targets');
    }

    draw() {
        const zones = this.chartManager.liquidationData || [];
        const colors = ChartConfig.colors;
        let count = 0;

        zones.forEach(zone => {
            if (zone.type !== 'liquidity_target') return;

            const isBuy = zone.side === 'buy';
            const lineColor = isBuy ? colors.support : colors.resistance;

            this.addPriceLine({
                price: zone.price,
                color: lineColor,
                lineWidth: 1,
                lineStyle: LightweightCharts.LineStyle.Dashed,
                axisLabelVisible: true,
                title: isBuy ? 'BSL' : 'SSL',
            });

            count++;
        });

        return [{ type: 'targets', count }];
    }
}

/**
 * Trading Sessions Overlay
 */

class SessionsOverlay extends BaseOverlay {
    constructor(chartManager) {
        super(chartManager, 'sessions');
    }

    draw() {
        const candles = this.candles;
        if (candles.length === 0) return [];

        const sessions = ChartConfig.sessions;
        const colors = ChartConfig.colors.sessions;
        const sessionBoxes = this._calculateSessionBoxes(candles, sessions, colors);

        sessionBoxes.forEach(box => {
            const series = this.chart.addBaselineSeries({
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

            series.setData([
                { time: box.startTime, value: box.high },
                { time: box.endTime, value: box.high },
            ]);

            this._series.push(series);
        });

        return [{ type: 'sessions', count: sessionBoxes.length }];
    }

    _calculateSessionBoxes(candles, sessions, colors) {
        const boxes = [];
        const firstTime = candles[0].time;
        const lastTime = candles[candles.length - 1].time;

        const startDate = new Date(firstTime * 1000);
        const endDate = new Date(lastTime * 1000);
        let currentDate = new Date(Date.UTC(
            startDate.getUTCFullYear(),
            startDate.getUTCMonth(),
            startDate.getUTCDate()
        ));

        const colorMap = {
            'Asia': colors.asia,
            'London': colors.london,
            'NY': colors.newYork,
        };

        while (currentDate <= endDate) {
            sessions.forEach(session => {
                const sessionStart = new Date(currentDate);
                sessionStart.setUTCHours(session.startHour, session.startMin, 0, 0);

                const sessionEnd = new Date(currentDate);
                sessionEnd.setUTCHours(session.endHour, session.endMin, 0, 0);

                const startTs = Math.floor(sessionStart.getTime() / 1000);
                const endTs = Math.floor(sessionEnd.getTime() / 1000);

                if (endTs >= firstTime && startTs <= lastTime) {
                    const sessionCandles = candles.filter(c => c.time >= startTs && c.time < endTs);

                    if (sessionCandles.length > 0) {
                        let high = -Infinity, low = Infinity;
                        sessionCandles.forEach(c => {
                            if (c.high > high) high = c.high;
                            if (c.low < low) low = c.low;
                        });

                        const sessionColor = colorMap[session.name] || colors.asia;
                        boxes.push({
                            name: session.name,
                            startTime: sessionCandles[0].time,
                            endTime: sessionCandles[sessionCandles.length - 1].time,
                            high,
                            low,
                            color: sessionColor.fill,
                            borderColor: sessionColor.border,
                        });
                    }
                }
            });

            currentDate.setUTCDate(currentDate.getUTCDate() + 1);
        }

        return boxes;
    }
}

window.ZonesOverlay = ZonesOverlay;
window.TargetsOverlay = TargetsOverlay;
window.SessionsOverlay = SessionsOverlay;
