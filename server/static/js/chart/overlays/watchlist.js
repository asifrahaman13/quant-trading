/**
 * Watchlist Overlays - FVG, Order Blocks, POI Zones
 */

class FVGOverlay extends BaseOverlay {
    constructor(chartManager) {
        super(chartManager, 'watchlist');
        this.subName = 'fvg';
    }

    isActive() {
        return this.state.isOverlayActive('watchlist') && 
               this.state.filters.watchlist.fvg;
    }

    draw() {
        const watchData = this.state.data.watchlistData;
        if (!watchData?.fvgs?.length) return [];

        const colors = ChartConfig.colors;
        let count = 0;

        watchData.fvgs.forEach(fvg => {
            const top = (fvg.refined_top && fvg.refined_top > 0) ? fvg.refined_top : fvg.gap_top;
            const bottom = (fvg.refined_bottom && fvg.refined_bottom > 0) ? fvg.refined_bottom : fvg.gap_bottom;

            this.createZoneSeries(bottom, top, colors.fvg, colors.fvgFill);

            if (fvg.entry_price) {
                this.addPriceLine({
                    price: fvg.entry_price,
                    color: 'rgba(59, 130, 246, 0.9)',
                    lineWidth: 1,
                    lineStyle: LightweightCharts.LineStyle.Dotted,
                    axisLabelVisible: true,
                    title: 'FVG',
                });
            }
            count++;
        });

        return [{ type: 'fvg', count }];
    }
}

class OrderBlockOverlay extends BaseOverlay {
    constructor(chartManager) {
        super(chartManager, 'watchlist');
        this.subName = 'ob';
    }

    isActive() {
        return this.state.isOverlayActive('watchlist') && 
               this.state.filters.watchlist.ob;
    }

    draw() {
        const watchData = this.state.data.watchlistData;
        if (!watchData?.order_blocks?.length) return [];

        const colors = ChartConfig.colors;
        let count = 0;

        watchData.order_blocks.forEach(ob => {
            this.createZoneSeries(ob.low, ob.high, colors.orderBlock, colors.orderBlockFill);

            if (ob.entry_price) {
                this.addPriceLine({
                    price: ob.entry_price,
                    color: 'rgba(249, 115, 22, 0.9)',
                    lineWidth: 1,
                    lineStyle: LightweightCharts.LineStyle.Dotted,
                    axisLabelVisible: true,
                    title: 'OB',
                });
            }
            count++;
        });

        return [{ type: 'ob', count }];
    }
}

class POIOverlay extends BaseOverlay {
    constructor(chartManager) {
        super(chartManager, 'watchlist');
        this.subName = 'poi';
    }

    isActive() {
        return this.state.isOverlayActive('watchlist') && 
               this.state.filters.watchlist.poi;
    }

    draw() {
        const watchData = this.state.data.watchlistData;
        // Fib-refined POI: VP / CHOCH / volume rejection (VR uses same last-BOS fib as backend).
        const poi = watchData?.bos_chain_aligned?.poi_zone ??
            watchData?.volume_profile?.poi_zone ??
            watchData?.choch?.poi_zone ??
            watchData?.volume_rejection?.poi_zone;
        if (!poi || poi.low == null || poi.high == null) return [];
        let low = Number(poi.low);
        let high = Number(poi.high);
        if (!Number.isFinite(low) || !Number.isFinite(high)) return [];
        if (low > high) {
            const t = low;
            low = high;
            high = t;
        }

        const colors = ChartConfig.colors;

        this.createZoneSeries(low, high, colors.poi, colors.poiFill, 2);

        let algoLabel = 'POI';
        if (poi.algorithm === 'structure_break') algoLabel = 'SB';
        else if (poi.algorithm === 'liquidity_sweep') algoLabel = 'LS';
        else if (poi.algorithm === 'volume_profile') algoLabel = 'VP';
        else if (poi.algorithm === 'volume_rejection') algoLabel = 'VR';
        else if (poi.algorithm === 'bos_chain_aligned') algoLabel = 'BOS';
        
        this.addPriceLine({
            price: high,
            color: 'rgba(147, 51, 234, 0.9)',
            lineWidth: 1,
            lineStyle: LightweightCharts.LineStyle.Dashed,
            axisLabelVisible: true,
            title: `POI-${algoLabel}`,
        });

        this.addPriceLine({
            price: low,
            color: 'rgba(147, 51, 234, 0.9)',
            lineWidth: 1,
            lineStyle: LightweightCharts.LineStyle.Dashed,
            axisLabelVisible: false,
            title: '',
        });

        return [{ type: 'poi', count: 1 }];
    }
}

class VolumeRejectionOverlay extends BaseOverlay {
    constructor(chartManager) {
        super(chartManager, 'watchlist');
        this.subName = 'volumeRejection';
    }

    isActive() {
        return this.state.isOverlayActive('watchlist');
    }

    draw() {
        const watchData = this.state.data.watchlistData;
        if (!watchData?.volume_rejection) return [];

        const vr = watchData.volume_rejection;
        const isShort = vr.direction === 'bearish' || watchData.direction === 'short';
        const colors = ChartConfig.colors;
        let count = 0;

        // HTF liquidation zone from watchlist (same as summary table context) — visible without Zones overlay
        const hz = watchData.zone;
        if (hz && hz.low > 0 && hz.high > 0 && hz.low !== hz.high) {
            const lo = Math.min(hz.low, hz.high);
            const hi = Math.max(hz.low, hz.high);
            this.createZoneSeries(lo, hi, colors.watchlistHtfZone, colors.watchlistHtfZoneFill, 1);
            count++;
        }

        // Entry refinement is the fib POI (POIOverlay), not the full rejection candle range.

        if (vr.rejection_candle_time && vr.rejection_candle_time > 0) {
            const rejTime = vr.rejection_candle_time;
            const rejPrice = isShort ? vr.rejection_high : vr.rejection_low;

            if (rejTime >= this.firstTime && rejTime <= this.lastTime) {
                this.addMarker({
                    time: rejTime,
                    position: isShort ? 'aboveBar' : 'belowBar',
                    color: colors.rejection,
                    shape: 'circle',
                    text: 'REJ',
                });

                if (rejPrice && rejPrice > 0) {
                    this.addPriceLine({
                        price: rejPrice,
                        color: colors.rejection,
                        lineWidth: 2,
                        lineStyle: LightweightCharts.LineStyle.Dotted,
                        axisLabelVisible: true,
                        title: 'VR-SL',
                    });
                }
            }
        } else if (vr.stop_loss > 0) {
            this.addPriceLine({
                price: vr.stop_loss,
                color: colors.rejection,
                lineWidth: 2,
                lineStyle: LightweightCharts.LineStyle.Dotted,
                axisLabelVisible: true,
                title: 'VR-SL',
            });
        }

        if (vr.confirmation_candle_time && vr.confirmation_candle_time > 0) {
            const confTime = vr.confirmation_candle_time;

            if (confTime >= this.firstTime && confTime <= this.lastTime) {
                this.addMarker({
                    time: confTime,
                    position: isShort ? 'belowBar' : 'aboveBar',
                    color: colors.confirmation,
                    shape: 'square',
                    text: 'CONF',
                });

                if (vr.entry_price && vr.entry_price > 0) {
                    this.addPriceLine({
                        price: vr.entry_price,
                        color: colors.confirmation,
                        lineWidth: 2,
                        lineStyle: LightweightCharts.LineStyle.Dashed,
                        axisLabelVisible: true,
                        title: 'VR-Entry',
                    });
                }
            }
        } else if (vr.entry_price > 0) {
            this.addPriceLine({
                price: vr.entry_price,
                color: colors.confirmation,
                lineWidth: 2,
                lineStyle: LightweightCharts.LineStyle.Dashed,
                axisLabelVisible: true,
                title: 'VR-Entry',
            });
        }

        return [{ type: 'volumeRejection', count: Math.max(1, count) }];
    }
}

window.FVGOverlay = FVGOverlay;
window.OrderBlockOverlay = OrderBlockOverlay;
window.POIOverlay = POIOverlay;
window.VolumeRejectionOverlay = VolumeRejectionOverlay;
