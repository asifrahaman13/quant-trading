/**
 * Core utilities and base classes for the trading application.
 * Provides common functionality used across all modules.
 */

// ============================================================================
// Event Emitter - Pub/Sub pattern for loose coupling
// ============================================================================

class EventEmitter {
    constructor() {
        this._events = new Map();
    }

    on(event, callback) {
        if (!this._events.has(event)) {
            this._events.set(event, new Set());
        }
        this._events.get(event).add(callback);
        return () => this.off(event, callback);
    }

    off(event, callback) {
        if (this._events.has(event)) {
            this._events.get(event).delete(callback);
        }
    }

    emit(event, ...args) {
        if (this._events.has(event)) {
            this._events.get(event).forEach(cb => {
                try {
                    cb(...args);
                } catch (err) {
                    console.error(`Error in event handler for "${event}":`, err);
                }
            });
        }
    }

    once(event, callback) {
        const wrapper = (...args) => {
            this.off(event, wrapper);
            callback(...args);
        };
        return this.on(event, wrapper);
    }
}

// ============================================================================
// State Manager - Centralized state management
// ============================================================================

class StateManager extends EventEmitter {
    constructor(initialState = {}) {
        super();
        this._state = { ...initialState };
        this._history = [];
        this._maxHistory = 50;
    }

    get(key) {
        return key ? this._state[key] : { ...this._state };
    }

    set(key, value) {
        const oldValue = this._state[key];
        if (oldValue === value) return;
        
        this._history.push({ key, oldValue, newValue: value, timestamp: Date.now() });
        if (this._history.length > this._maxHistory) {
            this._history.shift();
        }
        
        this._state[key] = value;
        this.emit('change', key, value, oldValue);
        this.emit(`change:${key}`, value, oldValue);
    }

    update(updates) {
        Object.entries(updates).forEach(([key, value]) => this.set(key, value));
    }

    toggle(key) {
        this.set(key, !this._state[key]);
        return this._state[key];
    }
}

// ============================================================================
// API Client - HTTP client with retry and error handling
// ============================================================================

class APIClient {
    constructor(options = {}) {
        this.baseUrl = options.baseUrl || '';
        this.timeout = options.timeout || 30000;
        this.retries = options.retries || 3;
        this.retryDelay = options.retryDelay || 1000;
        this._exchangeManager = null;
    }

    setExchangeManager(manager) {
        this._exchangeManager = manager;
    }

    _buildUrl(endpoint) {
        let url = `${this.baseUrl}${endpoint}`;
        if (this._exchangeManager?.currentExchange) {
            const separator = url.includes('?') ? '&' : '?';
            url += `${separator}exchange=${this._exchangeManager.currentExchange}`;
        }
        return url;
    }

    async _fetch(url, options = {}) {
        const controller = new AbortController();
        const timeoutId = setTimeout(() => controller.abort(), this.timeout);

        try {
            const response = await fetch(url, {
                ...options,
                signal: controller.signal,
            });
            clearTimeout(timeoutId);
            return response;
        } catch (err) {
            clearTimeout(timeoutId);
            throw err;
        }
    }

    async request(endpoint, options = {}) {
        const url = this._buildUrl(endpoint);
        let lastError;

        for (let attempt = 0; attempt < this.retries; attempt++) {
            try {
                const response = await this._fetch(url, options);
                
                if (!response.ok) {
                    throw new APIError(response.status, response.statusText, await response.text());
                }
                
                const contentType = response.headers.get('content-type');
                if (contentType?.includes('application/json')) {
                    return await response.json();
                }
                return await response.text();
            } catch (err) {
                lastError = err;
                if (err.name === 'AbortError' || attempt === this.retries - 1) {
                    throw err;
                }
                await this._delay(this.retryDelay * Math.pow(2, attempt));
            }
        }

        throw lastError;
    }

    async get(endpoint, params = {}) {
        const queryString = new URLSearchParams(params).toString();
        const url = queryString ? `${endpoint}?${queryString}` : endpoint;
        return this.request(url);
    }

    async post(endpoint, data) {
        return this.request(endpoint, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(data),
        });
    }

    _delay(ms) {
        return new Promise(resolve => setTimeout(resolve, ms));
    }
}

class APIError extends Error {
    constructor(status, statusText, body) {
        super(`HTTP ${status}: ${statusText}`);
        this.name = 'APIError';
        this.status = status;
        this.statusText = statusText;
        this.body = body;
    }
}

// ============================================================================
// DOM Utilities - Safe DOM manipulation
// ============================================================================

class DOM {
    static $(selector, context = document) {
        return context.querySelector(selector);
    }

    static $$(selector, context = document) {
        return Array.from(context.querySelectorAll(selector));
    }

    static create(tag, attrs = {}, children = []) {
        const el = document.createElement(tag);
        
        Object.entries(attrs).forEach(([key, value]) => {
            if (key === 'className') {
                el.className = value;
            } else if (key === 'style' && typeof value === 'object') {
                Object.assign(el.style, value);
            } else if (key.startsWith('on') && typeof value === 'function') {
                el.addEventListener(key.slice(2).toLowerCase(), value);
            } else if (key === 'dataset') {
                Object.entries(value).forEach(([k, v]) => el.dataset[k] = v);
            } else {
                el.setAttribute(key, value);
            }
        });

        children.forEach(child => {
            if (typeof child === 'string') {
                el.appendChild(document.createTextNode(child));
            } else if (child instanceof Node) {
                el.appendChild(child);
            }
        });

        return el;
    }

    static show(el, display = 'block') {
        if (typeof el === 'string') el = this.$(el);
        if (el) el.style.display = display;
    }

    static hide(el) {
        if (typeof el === 'string') el = this.$(el);
        if (el) el.style.display = 'none';
    }

    static toggle(el, condition, display = 'block') {
        condition ? this.show(el, display) : this.hide(el);
    }

    static addClass(el, ...classes) {
        if (typeof el === 'string') el = this.$(el);
        if (el) el.classList.add(...classes);
    }

    static removeClass(el, ...classes) {
        if (typeof el === 'string') el = this.$(el);
        if (el) el.classList.remove(...classes);
    }

    static toggleClass(el, className, force) {
        if (typeof el === 'string') el = this.$(el);
        if (el) el.classList.toggle(className, force);
    }

    static setContent(el, content) {
        if (typeof el === 'string') el = this.$(el);
        if (!el) return;
        
        if (typeof content === 'string') {
            el.innerHTML = content;
        } else if (content instanceof Node) {
            el.innerHTML = '';
            el.appendChild(content);
        }
    }

    static setText(el, text) {
        if (typeof el === 'string') el = this.$(el);
        if (el) el.textContent = text;
    }
}

// ============================================================================
// Formatters - Data formatting utilities
// ============================================================================

class Formatters {
    static price(value, options = {}) {
        if (value == null || isNaN(value)) return '--';
        
        const { minDecimals = 2, maxDecimals = 8 } = options;
        const absValue = Math.abs(value);
        
        let decimals;
        if (absValue === 0) decimals = 2;
        else if (absValue < 0.0001) decimals = 8;
        else if (absValue < 0.01) decimals = 6;
        else if (absValue < 1) decimals = 4;
        else if (absValue < 100) decimals = 3;
        else decimals = 2;
        
        decimals = Math.max(minDecimals, Math.min(maxDecimals, decimals));
        return value.toFixed(decimals);
    }

    static percent(value, decimals = 2) {
        if (value == null || isNaN(value)) return '--';
        return `${value >= 0 ? '+' : ''}${value.toFixed(decimals)}%`;
    }

    static number(value, decimals = 0) {
        if (value == null || isNaN(value)) return '--';
        return value.toLocaleString(undefined, {
            minimumFractionDigits: decimals,
            maximumFractionDigits: decimals,
        });
    }

    static date(timestamp, format = 'short') {
        if (!timestamp) return '--';
        
        const date = typeof timestamp === 'number' 
            ? new Date(timestamp * 1000) 
            : new Date(timestamp);
        
        if (isNaN(date.getTime())) return '--';
        
        switch (format) {
            case 'short':
                return date.toLocaleDateString();
            case 'time':
                return date.toLocaleTimeString();
            case 'datetime':
                return date.toLocaleString();
            case 'iso':
                return date.toISOString();
            default:
                return date.toLocaleString();
        }
    }

    static duration(ms) {
        if (!ms || ms < 0) return '--';
        
        const seconds = Math.floor(ms / 1000);
        const minutes = Math.floor(seconds / 60);
        const hours = Math.floor(minutes / 60);
        const days = Math.floor(hours / 24);
        
        if (days > 0) return `${days}d ${hours % 24}h`;
        if (hours > 0) return `${hours}h ${minutes % 60}m`;
        if (minutes > 0) return `${minutes}m ${seconds % 60}s`;
        return `${seconds}s`;
    }

    static capitalize(str) {
        if (!str) return '';
        return str.charAt(0).toUpperCase() + str.slice(1).toLowerCase();
    }

    static truncate(str, maxLength, suffix = '...') {
        if (!str || str.length <= maxLength) return str;
        return str.slice(0, maxLength - suffix.length) + suffix;
    }
}

// ============================================================================
// Storage - LocalStorage wrapper with JSON support
// ============================================================================

class Storage {
    constructor(prefix = 'app') {
        this.prefix = prefix;
    }

    _key(key) {
        return `${this.prefix}:${key}`;
    }

    get(key, defaultValue = null) {
        try {
            const item = localStorage.getItem(this._key(key));
            return item ? JSON.parse(item) : defaultValue;
        } catch {
            return defaultValue;
        }
    }

    set(key, value) {
        try {
            localStorage.setItem(this._key(key), JSON.stringify(value));
            return true;
        } catch {
            return false;
        }
    }

    remove(key) {
        localStorage.removeItem(this._key(key));
    }

    clear() {
        const keysToRemove = [];
        for (let i = 0; i < localStorage.length; i++) {
            const key = localStorage.key(i);
            if (key?.startsWith(this.prefix + ':')) {
                keysToRemove.push(key);
            }
        }
        keysToRemove.forEach(key => localStorage.removeItem(key));
    }
}

// ============================================================================
// Debounce & Throttle utilities
// ============================================================================

function debounce(fn, delay) {
    let timeoutId;
    return function (...args) {
        clearTimeout(timeoutId);
        timeoutId = setTimeout(() => fn.apply(this, args), delay);
    };
}

function throttle(fn, limit) {
    let inThrottle;
    return function (...args) {
        if (!inThrottle) {
            fn.apply(this, args);
            inThrottle = true;
            setTimeout(() => inThrottle = false, limit);
        }
    };
}

// ============================================================================
// Base Component - Abstract base class for UI components
// ============================================================================

class Component extends EventEmitter {
    constructor(container, options = {}) {
        super();
        this.container = typeof container === 'string' 
            ? DOM.$(container) 
            : container;
        this.options = options;
        this._mounted = false;
        this._destroyed = false;
    }

    mount() {
        if (this._mounted || this._destroyed) return this;
        this._mounted = true;
        this.render();
        this.bindEvents();
        this.emit('mounted');
        return this;
    }

    unmount() {
        if (!this._mounted) return this;
        this.unbindEvents();
        this._mounted = false;
        this.emit('unmounted');
        return this;
    }

    destroy() {
        this.unmount();
        this._destroyed = true;
        if (this.container) {
            this.container.innerHTML = '';
        }
        this.emit('destroyed');
    }

    render() {
        // Override in subclass
    }

    bindEvents() {
        // Override in subclass
    }

    unbindEvents() {
        // Override in subclass
    }

    update(data) {
        // Override in subclass
    }
}

// ============================================================================
// Global instances
// ============================================================================

const api = new APIClient();
const storage = new Storage('quant');
const globalState = new StateManager();

// ============================================================================
// Exports
// ============================================================================

window.Core = {
    EventEmitter,
    StateManager,
    APIClient,
    APIError,
    DOM,
    Formatters,
    Storage,
    Component,
    debounce,
    throttle,
    api,
    storage,
    state: globalState,
};
