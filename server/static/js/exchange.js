/**
 * Exchange Manager - Handles multi-exchange support with persistence.
 * Provides exchange selection, URL parameter handling, and API integration.
 */

class ExchangeManager extends Core.EventEmitter {
    static instance = null;

    constructor() {
        super();
        
        if (ExchangeManager.instance) {
            return ExchangeManager.instance;
        }
        
        this.currentExchange = null;
        this.availableExchanges = [];
        this.defaultExchange = null;
        this._initialized = false;
        this._storage = new Core.Storage('exchange');
        
        ExchangeManager.instance = this;
    }

    static getInstance() {
        if (!ExchangeManager.instance) {
            ExchangeManager.instance = new ExchangeManager();
        }
        return ExchangeManager.instance;
    }

    async init() {
        if (this._initialized) {
            return this.currentExchange;
        }

        try {
            const response = await fetch('/api/exchanges');
            const data = await response.json();
            
            this.availableExchanges = data.exchanges || [];
            this.defaultExchange = data.default || '';
            
            this.currentExchange = this._resolveExchange();
            this._persistExchange();
            this._initialized = true;
            
            Core.api.setExchangeManager(this);
            
            this.emit('initialized', this.currentExchange);
            return this.currentExchange;
        } catch (err) {
            console.error('Failed to initialize ExchangeManager:', err);
            this.emit('error', err);
            return null;
        }
    }

    _resolveExchange() {
        const urlParams = new URLSearchParams(window.location.search);
        const urlExchange = urlParams.get('exchange');
        const savedExchange = this._storage.get('selected');
        
        const exchange = urlExchange || savedExchange || this.defaultExchange;
        
        if (this.availableExchanges.includes(exchange)) {
            return exchange;
        }
        return this.defaultExchange;
    }

    _persistExchange() {
        if (this.currentExchange) {
            this._storage.set('selected', this.currentExchange);
        }
    }

    setExchange(exchange) {
        if (!this.availableExchanges.includes(exchange)) {
            return false;
        }
        
        const oldExchange = this.currentExchange;
        this.currentExchange = exchange;
        this._persistExchange();
        
        this.emit('change', exchange, oldExchange);
        return true;
    }

    getQueryParam() {
        return this.currentExchange ? `exchange=${this.currentExchange}` : '';
    }

    appendToUrl(url) {
        if (!this.currentExchange) return url;
        const separator = url.includes('?') ? '&' : '?';
        return `${url}${separator}exchange=${this.currentExchange}`;
    }

    get isSingleExchange() {
        return this.availableExchanges.length <= 1;
    }
}

// ============================================================================
// Exchange Selector Component
// ============================================================================

class ExchangeSelector extends Core.Component {
    constructor(container, options = {}) {
        super(container, {
            showLabel: true,
            labelText: 'Exchange: ',
            onChange: null,
            ...options,
        });
        
        this.manager = ExchangeManager.getInstance();
        this._selectEl = null;
    }

    render() {
        if (!this.container) return;
        
        this.container.innerHTML = '';
        
        if (this.manager.availableExchanges.length === 0) {
            return;
        }

        if (this.manager.isSingleExchange) {
            this._renderLabel();
        } else {
            this._renderDropdown();
        }
    }

    _renderLabel() {
        const label = Core.DOM.create('span', {
            className: 'exchange-label',
        }, [Core.Formatters.capitalize(this.manager.currentExchange)]);
        
        this.container.appendChild(label);
    }

    _renderDropdown() {
        const { showLabel, labelText } = this.options;
        
        if (showLabel) {
            const label = Core.DOM.create('label', {
                htmlFor: 'exchange-selector',
            }, [labelText]);
            this.container.appendChild(label);
        }

        this._selectEl = Core.DOM.create('select', {
            id: 'exchange-selector',
            className: 'exchange-selector',
        });

        this.manager.availableExchanges.forEach(ex => {
            const option = Core.DOM.create('option', {
                value: ex,
            }, [Core.Formatters.capitalize(ex)]);
            
            if (ex === this.manager.currentExchange) {
                option.selected = true;
            }
            this._selectEl.appendChild(option);
        });

        this.container.appendChild(this._selectEl);
    }

    bindEvents() {
        if (this._selectEl) {
            this._selectEl.addEventListener('change', this._handleChange.bind(this));
        }
    }

    unbindEvents() {
        if (this._selectEl) {
            this._selectEl.removeEventListener('change', this._handleChange.bind(this));
        }
    }

    _handleChange(e) {
        const newExchange = e.target.value;
        
        if (this.manager.setExchange(newExchange)) {
            if (this.options.onChange) {
                this.options.onChange(newExchange);
            } else {
                window.location.reload();
            }
        }
    }
}

// ============================================================================
// API Helper Function
// ============================================================================

async function fetchWithExchange(url, options = {}) {
    const manager = ExchangeManager.getInstance();
    const fullUrl = manager.appendToUrl(url);
    return fetch(fullUrl, options);
}

// ============================================================================
// Exports
// ============================================================================

window.ExchangeManager = ExchangeManager;
window.ExchangeSelector = ExchangeSelector;
window.fetchWithExchange = fetchWithExchange;
