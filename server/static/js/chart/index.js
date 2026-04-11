/**
 * Chart Application Entry Point
 * Initializes the chart manager and exposes global functions for HTML event handlers
 */

let chartManager = null;

function toggleOverlay(type) {
    if (chartManager) {
        chartManager.toggleOverlay(type);
    }
}

function toggleFilterPill(btn) {
    if (chartManager) {
        chartManager.toggleFilterPill(btn);
    }
}

document.addEventListener('DOMContentLoaded', async () => {
    chartManager = new ChartManager('chart');
    await chartManager.init();
    
    new ExchangeSelector('#exchange-selector-container').mount();
});

window.toggleOverlay = toggleOverlay;
window.toggleFilterPill = toggleFilterPill;
