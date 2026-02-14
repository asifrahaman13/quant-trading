// Utility for formatting prices with correct precision

interface MarketDetails {
  instrument: {
    pair: string;
    price_increment: number;
    quantity_increment: number;
    underlying_currency_short_name: string;
  };
}

// Cache for quick lookups
const marketsPrecisionCache = new Map<string, number>();
let isInitializing = false;
let isInitialized = false;

// Initialize cache from markets details (loaded once)
async function initializePrecisionCache(): Promise<void> {
  if (isInitialized || isInitializing) {
    return;
  }

  isInitializing = true;

  try {
    // Fetch market details from static file
    const response = await fetch("/markets_details.json");
    const marketsDetails: MarketDetails[] = await response.json();

    marketsDetails.forEach(market => {
      const pair = market.instrument.pair;
      const symbol = pair.replace("B-", "").replace("_", "");
      marketsPrecisionCache.set(symbol, market.instrument.price_increment);
    });

    isInitialized = true;
    console.log(
      `Initialized precision cache with ${marketsPrecisionCache.size} symbols`
    );
  } catch (_error) {
    console.warn("Failed to load market details, using default precision");
  } finally {
    isInitializing = false;
  }
}

// Initialize immediately when module loads
initializePrecisionCache();

// Get decimal places from price increment
function getDecimalPlaces(increment: number): number {
  if (increment >= 1) return 0;

  const str = increment.toString();
  if (str.includes("e-")) {
    // Handle scientific notation (e.g., 1e-07)
    const exponent = parseInt(str.split("e-")[1]);
    return exponent;
  } else {
    // Handle decimal notation (e.g., 0.0001)
    const decimal = str.split(".")[1];
    return decimal ? decimal.length : 0;
  }
}

// Format price with correct precision for the symbol
export function formatPriceWithPrecision(
  price: number,
  symbol: string
): string {
  // Get price increment for this symbol
  const priceIncrement = marketsPrecisionCache.get(symbol.toUpperCase());

  if (!priceIncrement) {
    // Fallback logic based on price magnitude
    if (price < 0.001) return price.toFixed(7);
    if (price < 0.01) return price.toFixed(6);
    if (price < 0.1) return price.toFixed(5);
    if (price < 1) return price.toFixed(4);
    if (price < 10) return price.toFixed(3);
    if (price < 100) return price.toFixed(2);
    return price.toFixed(1);
  }

  // Calculate decimal places needed
  const decimalPlaces = getDecimalPlaces(priceIncrement);

  // Format the price
  return price.toFixed(decimalPlaces);
}

// Format percentage with appropriate precision
export function formatPercentage(
  percentage: number,
  decimals: number = 4
): string {
  return percentage.toFixed(decimals);
}
