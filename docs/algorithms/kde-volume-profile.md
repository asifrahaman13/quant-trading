# KDE-Based Volume Profile and HVN Detection

## Overview

This document describes the Kernel Density Estimation (KDE) approach for calculating Volume Profile and detecting High Volume Nodes (HVNs). KDE provides a smoother, more statistically robust method compared to simple histogram binning.

## Motivation: Why We Switched to KDE

### The Problem with Threshold-Based HVN Detection

The original HVN detection algorithm used a simple threshold approach:
1. Calculate average volume per price level
2. Mark levels with volume > 1.3x average as "high volume"
3. Group consecutive high-volume levels into HVNs

This approach had several critical issues in production:

1. **Arbitrary threshold**: The 1.3x multiplier was chosen empirically and didn't adapt to different market conditions
2. **Noise sensitivity**: Small volume spikes could create false HVNs
3. **Boundary instability**: HVN boundaries shifted significantly with minor data changes
4. **No statistical foundation**: The algorithm had no principled way to determine significance

### Real-World Impact

In live trading, these issues manifested as:
- **Inconsistent SL placement**: Stop losses based on HVN boundaries varied unpredictably
- **Missed significant zones**: Important volume clusters were sometimes split into multiple small HVNs
- **False positives**: Noise created spurious HVNs that didn't represent true support/resistance

### Why KDE Solves These Problems

KDE addresses each issue:

| Problem | KDE Solution |
|---------|--------------|
| Arbitrary threshold | Prominence-based filtering with statistical foundation |
| Noise sensitivity | Gaussian smoothing naturally filters noise |
| Boundary instability | Half-maximum width provides consistent boundaries |
| No statistical foundation | Based on non-parametric density estimation theory |

## Why KDE?

### Problems with Simple Histogram Approach

1. **Bin boundary sensitivity**: Results change based on where bin edges fall
2. **Discontinuities**: Sharp edges between bins create artificial boundaries
3. **No smoothing**: Noise in data directly affects output
4. **Fixed resolution**: Cannot adapt to varying data density

### KDE Advantages

1. **Smooth density estimation**: Continuous probability density function
2. **Adaptive**: Bandwidth can adapt to local data density
3. **Statistically principled**: Based on non-parametric density estimation theory
4. **Better peak detection**: Smooth curves enable robust local maxima finding

## Mathematical Foundation

### Kernel Density Estimation

Given n data points x₁, x₂, ..., xₙ (price levels with associated volumes), the KDE estimate at price p is:

```
f̂(p) = (1/n) × Σᵢ K((p - xᵢ) / h) × wᵢ
```

Where:
- `K` is the kernel function
- `h` is the bandwidth (smoothing parameter)
- `wᵢ` is the weight (volume) at price xᵢ
- `n` is the number of data points

### Gaussian Kernel

We use the Gaussian (normal) kernel:

```
K(u) = (1/√(2π)) × exp(-u²/2)
```

This gives smooth, bell-shaped contributions from each data point.

### Volume-Weighted KDE

For volume profile, each price level contributes proportionally to its volume:

```
f̂(p) = Σᵢ vᵢ × K((p - pᵢ) / h) / Σᵢ vᵢ
```

Where:
- `pᵢ` is the price at level i
- `vᵢ` is the volume at level i

## Bandwidth Selection

The bandwidth `h` controls the smoothness of the estimate:
- **Too small**: Noisy, overfitting to individual data points
- **Too large**: Over-smoothed, loses important features

### Silverman's Rule of Thumb

For Gaussian kernels with normally distributed data:

```
h = 0.9 × min(σ, IQR/1.34) × n^(-1/5)
```

Where:
- `σ` is the standard deviation of prices
- `IQR` is the interquartile range
- `n` is the number of data points

### Scott's Rule

Alternative bandwidth selection:

```
h = 1.06 × σ × n^(-1/5)
```

### Adaptive Bandwidth

For varying density regions, use local bandwidth:

```
hᵢ = h × (f̂(xᵢ) / g)^(-α)
```

Where:
- `g` is the geometric mean of pilot density estimates
- `α` is the sensitivity parameter (typically 0.5)

## HVN Detection Algorithm

### Step 1: Compute KDE

1. Collect all (price, volume) pairs from candles
2. Calculate bandwidth using Silverman's rule
3. Evaluate KDE at evenly spaced price points

```
for each evaluation point p:
    density[p] = 0
    for each candle c:
        for price in [c.low, c.high]:
            weight = c.volume × (tick_size / candle_range)
            density[p] += weight × gaussian((p - price) / bandwidth)
    density[p] /= total_volume
```

### Step 2: Find Local Maxima (Peaks)

A point is a local maximum if:

```
density[i] > density[i-1] AND density[i] > density[i+1]
```

With prominence filtering:

```
prominence[i] = density[i] - max(left_min, right_min)
```

Where `left_min` and `right_min` are the minimum values between the peak and adjacent higher peaks.

### Step 3: Filter Significant Peaks

Keep peaks where:

```
prominence[i] >= threshold × max(all_prominences)
```

Typical threshold: 0.1 to 0.3

### Step 4: Determine HVN Boundaries

For each peak at price `p_peak`:

1. Find left boundary: Walk left until density drops below `density[p_peak] × boundary_ratio`
2. Find right boundary: Walk right until density drops below `density[p_peak] × boundary_ratio`

Typical `boundary_ratio`: 0.5 (half-maximum width)

```
left_bound = p_peak
while density[left_bound] > density[p_peak] × 0.5:
    left_bound -= tick_size

right_bound = p_peak
while density[right_bound] > density[p_peak] × 0.5:
    right_bound += tick_size
```

### Step 5: Filter Engulfing HVNs

After detecting HVN boundaries, some HVNs may completely engulf others. This happens when a broader volume cluster contains a more precise, tighter cluster within it.

**Rule**: If HVN A completely engulfs HVN B (A.Low ≤ B.Low AND A.High ≥ B.High), drop HVN A and keep HVN B.

**Rationale**: The smaller, more precise HVN represents a tighter volume concentration and provides more accurate support/resistance levels for SL placement.

```
for each hvn_i in hvns:
    for each hvn_j in hvns where i != j:
        if hvn_i.low <= hvn_j.low AND hvn_i.high >= hvn_j.high:
            mark hvn_i for removal (it engulfs hvn_j)

remove all marked hvns
```

**Example**:
- HVN 0: 1.20 - 1.30 (large zone)
- HVN 1: 1.22 - 1.26 (smaller, inside HVN 0)

HVN 0 engulfs HVN 1, so HVN 0 is dropped. Only HVN 1 remains, providing a tighter, more precise volume zone.

### Step 6: Direction-Aware HVN Selection for SL

When the entry price falls within multiple overlapping HVNs, the algorithm selects the HVN that provides the **tightest stop loss** based on trade direction:

| Direction | Selection Criteria | Rationale |
|-----------|-------------------|-----------|
| Long | HVN with highest Low | Tightest SL below entry |
| Short | HVN with lowest High | Tightest SL above entry |

**Example** (Long entry at 1.231):
- HVN 0: Low 1.2191 - High 1.2329
- HVN 1: Low 1.2239 - High 1.2312

Both HVNs contain 1.231. For a long trade:
- HVN 0 would give SL at ~1.2179 (wider)
- HVN 1 would give SL at ~1.2227 (tighter)

The algorithm selects HVN 1 for the tightest SL.

## Value Area Calculation

### Standard Value Area (70%)

1. Start at POC (global maximum of KDE)
2. Alternately add price levels above/below with higher density
3. Stop when cumulative volume reaches 70%

```
included_volume = volume_at_poc
vah = poc
val = poc

while included_volume < 0.70 × total_volume:
    density_above = density[vah + tick]
    density_below = density[val - tick]
    
    if density_above >= density_below:
        vah += tick
        included_volume += volume_at[vah]
    else:
        val -= tick
        included_volume += volume_at[val]
```

## Algorithm Parameters

| Parameter | Default | Description |
|-----------|---------|-------------|
| `num_levels` | 500 | Number of price levels for VP calculation |
| `bandwidth_factor` | 0.5 | Multiplier for computed bandwidth (lower = less smoothing, more peaks) |
| `min_prominence_ratio` | 0.20 | Minimum peak prominence (relative) - higher = fewer, more significant HVNs |
| `hvn_boundary_ratio` | 0.7 | Density ratio for HVN boundaries - higher = tighter boundaries |

## Configuration Guide

### Tuning for Different Market Conditions

#### High Volatility Markets
```yaml
bandwidth_factor: 0.3      # Tighter smoothing to capture rapid changes
min_prominence_ratio: 0.25 # Higher threshold to filter noise
hvn_boundary_ratio: 0.75   # Tighter boundaries
```

#### Low Volatility / Ranging Markets
```yaml
bandwidth_factor: 0.7      # More smoothing for cleaner zones
min_prominence_ratio: 0.15 # Lower threshold to detect subtle clusters
hvn_boundary_ratio: 0.6    # Slightly wider boundaries
```

#### Execution Service (SL Calculation)
The execution service uses balanced parameters for precise SL placement:
```yaml
bandwidth_factor: 0.3      # Moderate smoothing
min_prominence_ratio: 0.15 # Detect significant HVNs
hvn_boundary_ratio: 0.7    # Tight boundaries for accurate SL
```

### Parameter Effects

**bandwidth_factor**:
- Lower values (0.2-0.5): Less smoothing, more sensitive to local volume spikes, detects more distinct peaks
- Higher values (0.7-1.5): More smoothing, broader HVN detection, may merge nearby peaks

**min_prominence_ratio**:
- Lower values (0.05-0.15): Detects more HVNs including minor clusters
- Higher values (0.20-0.35): Only detects the most significant HVNs

**hvn_boundary_ratio**:
- Lower values (0.4-0.5): Wider HVN boundaries, HVNs may cover large price ranges
- Higher values (0.7-0.8): Tighter, more precise boundaries, HVNs represent core volume clusters

## Implementation Pseudocode

```go
func CalculateKDEVolumeProfile(candles []Candle, config KDEConfig) *VolumeProfileResult {
    // Step 1: Collect price-volume data
    priceVolumes := collectPriceVolumes(candles)
    
    // Step 2: Calculate bandwidth
    bandwidth := calculateBandwidth(priceVolumes, config.BandwidthMethod)
    bandwidth *= config.BandwidthFactor
    
    // Step 3: Determine evaluation range
    minPrice, maxPrice := findPriceRange(candles)
    tickSize := (maxPrice - minPrice) / float64(config.NumEvaluationPoints)
    
    // Step 4: Evaluate KDE at each point
    densities := make([]float64, config.NumEvaluationPoints)
    for i := 0; i < config.NumEvaluationPoints; i++ {
        price := minPrice + float64(i) * tickSize
        densities[i] = evaluateKDE(price, priceVolumes, bandwidth)
    }
    
    // Step 5: Find POC (global maximum)
    pocIdx := findMaxIndex(densities)
    poc := minPrice + float64(pocIdx) * tickSize
    
    // Step 6: Find local maxima with prominence
    peaks := findPeaksWithProminence(densities, config.MinProminenceRatio)
    
    // Step 7: Convert peaks to HVNs with boundaries
    hvns := []HighVolumeNode{}
    for _, peak := range peaks {
        hvn := calculateHVNBoundaries(peak, densities, tickSize, minPrice, config.HVNBoundaryRatio)
        hvns = append(hvns, hvn)
    }
    
    // Step 8: Filter engulfing HVNs (keep smaller, more precise ones)
    hvns = filterEngulfingHVNs(hvns)
    
    // Step 9: Calculate Value Area
    vah, val := calculateValueArea(densities, pocIdx, tickSize, minPrice, config.ValueAreaPct)
    
    return &VolumeProfileResult{
        POC:      poc,
        VAH:      vah,
        VAL:      val,
        HVNs:     hvns,
        Densities: densities,
    }
}

// filterEngulfingHVNs removes HVNs that completely engulf other HVNs.
// Keeps the smaller, more precise HVNs for tighter SL placement.
func filterEngulfingHVNs(hvns []HighVolumeNode) []HighVolumeNode {
    drop := make(map[int]bool)
    
    for i := range hvns {
        for j := range hvns {
            if i != j && !drop[i] {
                // Check if hvns[i] engulfs hvns[j]
                if hvns[i].Low <= hvns[j].Low && hvns[i].High >= hvns[j].High {
                    drop[i] = true // Drop the engulfing (larger) HVN
                }
            }
        }
    }
    
    result := []HighVolumeNode{}
    for i, hvn := range hvns {
        if !drop[i] {
            result = append(result, hvn)
        }
    }
    return result
}
```

## Gaussian Kernel Implementation

```go
func gaussianKernel(u float64) float64 {
    return math.Exp(-0.5 * u * u) / math.Sqrt(2 * math.Pi)
}

func evaluateKDE(price float64, priceVolumes []PriceVolume, bandwidth float64) float64 {
    var density float64
    var totalWeight float64
    
    for _, pv := range priceVolumes {
        u := (price - pv.Price) / bandwidth
        weight := pv.Volume * gaussianKernel(u)
        density += weight
        totalWeight += pv.Volume
    }
    
    if totalWeight > 0 {
        density /= totalWeight * bandwidth
    }
    return density
}
```

## Peak Detection with Prominence

```go
func findPeaksWithProminence(densities []float64, minProminenceRatio float64) []Peak {
    // Find all local maxima
    localMaxima := []int{}
    for i := 1; i < len(densities)-1; i++ {
        if densities[i] > densities[i-1] && densities[i] > densities[i+1] {
            localMaxima = append(localMaxima, i)
        }
    }
    
    // Calculate prominence for each peak
    peaks := []Peak{}
    maxProminence := 0.0
    
    for _, idx := range localMaxima {
        prominence := calculateProminence(densities, idx)
        if prominence > maxProminence {
            maxProminence = prominence
        }
        peaks = append(peaks, Peak{Index: idx, Prominence: prominence})
    }
    
    // Filter by relative prominence
    threshold := minProminenceRatio * maxProminence
    filtered := []Peak{}
    for _, p := range peaks {
        if p.Prominence >= threshold {
            filtered = append(filtered, p)
        }
    }
    
    return filtered
}

func calculateProminence(densities []float64, peakIdx int) float64 {
    peakHeight := densities[peakIdx]
    
    // Find left base
    leftMin := peakHeight
    for i := peakIdx - 1; i >= 0; i-- {
        if densities[i] < leftMin {
            leftMin = densities[i]
        }
        if densities[i] > peakHeight {
            break
        }
    }
    
    // Find right base
    rightMin := peakHeight
    for i := peakIdx + 1; i < len(densities); i++ {
        if densities[i] < rightMin {
            rightMin = densities[i]
        }
        if densities[i] > peakHeight {
            break
        }
    }
    
    return peakHeight - math.Max(leftMin, rightMin)
}
```

## Direction-Aware HVN Selection for Stop Loss

When calculating stop loss based on HVN boundaries, the entry price may fall within multiple overlapping HVNs. The algorithm selects the HVN that provides the tightest (closest to entry) stop loss.

```go
// FindHVNContainingPriceForDirection finds the optimal HVN for SL placement.
// For overlapping HVNs, selects the one giving the tightest SL.
func FindHVNContainingPriceForDirection(hvns []HighVolumeNode, price float64, isLong bool) *HighVolumeNode {
    // Find all HVNs containing the price
    var matching []*HighVolumeNode
    for i := range hvns {
        if price >= hvns[i].Low && price <= hvns[i].High {
            matching = append(matching, &hvns[i])
        }
    }
    
    if len(matching) == 0 {
        return nil
    }
    if len(matching) == 1 {
        return matching[0]
    }
    
    // Multiple overlapping HVNs - select for tightest SL
    best := matching[0]
    for _, hvn := range matching[1:] {
        if isLong {
            // Long: want highest Low (tightest SL below entry)
            if hvn.Low > best.Low {
                best = hvn
            }
        } else {
            // Short: want lowest High (tightest SL above entry)
            if hvn.High < best.High {
                best = hvn
            }
        }
    }
    return best
}
```

**Why Tightest SL?**

Tighter stop losses provide:
1. **Better risk-reward**: Smaller SL distance allows larger position sizes for the same risk
2. **More precise invalidation**: The trade is invalidated only when price truly breaks the volume support/resistance
3. **Reduced slippage impact**: Closer SL means less exposure to adverse price movement

## Comparison: Simple vs KDE

| Aspect | Simple Histogram | KDE |
|--------|------------------|-----|
| Smoothness | Discontinuous | Continuous |
| Bin sensitivity | High | None |
| Peak detection | Threshold-based | Prominence-based |
| Computational cost | O(n) | O(n × m) |
| Parameter tuning | Bin count, threshold | Bandwidth, prominence |
| Statistical basis | Frequency counting | Density estimation |

## References

1. Silverman, B.W. (1986). "Density Estimation for Statistics and Data Analysis"
2. Scott, D.W. (1992). "Multivariate Density Estimation: Theory, Practice, and Visualization"
3. Wand, M.P. & Jones, M.C. (1995). "Kernel Smoothing"
