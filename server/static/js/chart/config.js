/**
 * Chart configuration and constants
 */

const ChartConfig = {
    colors: {
        background: '#0a0a0a',
        text: '#a1a1a1',
        grid: '#1a1a1a',
        crosshair: '#525252',
        border: '#262626',
        
        bullish: '#22c55e',
        bearish: '#ef4444',
        
        support: 'rgba(34, 197, 94, 0.8)',
        resistance: 'rgba(239, 68, 68, 0.8)',
        supportFill: 'rgba(34, 197, 94, 0.15)',
        resistanceFill: 'rgba(239, 68, 68, 0.15)',
        
        fvg: 'rgba(59, 130, 246, 0.8)',
        fvgFill: 'rgba(59, 130, 246, 0.2)',
        
        orderBlock: 'rgba(249, 115, 22, 0.8)',
        orderBlockFill: 'rgba(249, 115, 22, 0.2)',
        
        poi: 'rgba(147, 51, 234, 0.8)',
        poiFill: 'rgba(147, 51, 234, 0.15)',
        
        bos: '#f472b6',
        bosInvalid: '#6b7280',
        internal: '#22d3ee',
        
        sweep: '#a855f7',
        rejection: '#ef4444',
        confirmation: '#22c55e',
        // HTF watchlist.zone when showing a VR signal (Zones overlay may be off)
        watchlistHtfZone: 'rgba(168, 85, 247, 0.8)',
        watchlistHtfZoneFill: 'rgba(168, 85, 247, 0.12)',
        
        volumeProfile: {
            poc: 'rgba(250, 204, 21, 0.9)',
            va: 'rgba(139, 92, 246, 0.5)',
            outside: 'rgba(100, 116, 139, 0.3)',
            border: 'rgba(139, 92, 246, 0.7)',
            background: 'rgba(17, 24, 39, 0.2)',
            hvn: 'rgba(251, 146, 60, 0.8)',
            hvnFill: 'rgba(251, 146, 60, 0.15)',
        },
        
        sessions: {
            asia: { fill: 'rgba(147, 197, 253, 0.15)', border: 'rgba(147, 197, 253, 0.5)' },
            london: { fill: 'rgba(253, 224, 71, 0.15)', border: 'rgba(253, 224, 71, 0.5)' },
            newYork: { fill: 'rgba(134, 239, 172, 0.15)', border: 'rgba(134, 239, 172, 0.5)' },
        },
    },
    
    sessions: [
        { name: 'Asia', startHour: 0, startMin: 0, endHour: 6, endMin: 0 },
        { name: 'London', startHour: 7, startMin: 30, endHour: 15, endMin: 30 },
        { name: 'NY', startHour: 13, startMin: 30, endHour: 20, endMin: 0 },
    ],
    
    defaults: {
        candleCount: 1000,
        historyBatchSize: 500,
        autoRefreshInterval: 2000,
        historyLoadThreshold: 50,
    },
};

window.ChartConfig = ChartConfig;
