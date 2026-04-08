package watchlist

import (
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
)

// filterFVGsOutsideOBImpulsiveMoves filters out FVGs that fall within any Order Block's impulsive move range.
// If an FVG's candle index falls between an OB's ImpulsiveStartIdx and ImpulsiveEndIdx, it's discarded.
// This is because trading from the OB origin is more profitable than trading from an FVG within the move.
func filterFVGsOutsideOBImpulsiveMoves(fvgPatterns, obPatterns []*models.PatternResult, log *logger.Logger) []*models.PatternResult {
	if len(fvgPatterns) == 0 || len(obPatterns) == 0 {
		return fvgPatterns
	}

	var filtered []*models.PatternResult
	for _, fvg := range fvgPatterns {
		isWithinOBMove := false
		for _, ob := range obPatterns {
			// Check if FVG candle index falls within OB impulsive move range
			if fvg.PatternCandleIdx >= ob.ImpulsiveStartIdx && fvg.PatternCandleIdx <= ob.ImpulsiveEndIdx {
				log.Debug().
					Int("fvg_idx", fvg.PatternCandleIdx).
					Int("ob_start", ob.ImpulsiveStartIdx).
					Int("ob_end", ob.ImpulsiveEndIdx).
					Float64("fvg_high", fvg.StructureHigh).
					Float64("fvg_low", fvg.StructureLow).
					Float64("ob_high", ob.StructureHigh).
					Float64("ob_low", ob.StructureLow).
					Msg("FVG discarded: within OB impulsive move range")
				isWithinOBMove = true
				break
			}
		}
		if !isWithinOBMove {
			filtered = append(filtered, fvg)
		}
	}
	return filtered
}
