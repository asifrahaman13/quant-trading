// Command test_tpsl tests the CreatePositionTPSL API.
// Usage: go run ./cmd/test_tpsl --position-id=<id> --tp=<price> --sl=<price>
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/exchange"
	"github.com/asifr/quant-trading/pkg/logger"
)

func main() {
	// Parse flags
	positionID := flag.String("position-id", "", "Position ID to set TP/SL for (required)")
	pair := flag.String("pair", "", "Trading pair for price precision (e.g., B-PENGU_USDT)")
	takeProfit := flag.Float64("tp", 0, "Take profit trigger price")
	stopLoss := flag.Float64("sl", 0, "Stop loss trigger price")
	envPath := flag.String("env", "", "Path to .env file")
	listPositions := flag.Bool("list", false, "List all open positions")
	flag.Parse()

	// Setup logger
	log := logger.New(logger.Config{
		Name:    "test_tpsl",
		Level:   "debug",
		Console: true,
	})

	// Find config file
	cwd, _ := os.Getwd()
	cfgPath := filepath.Join(cwd, "configs", "service_execution.yaml")
	if _, err := os.Stat(cfgPath); err != nil {
		cfgPath = filepath.Join(cwd, "configs", "shared.yaml")
	}

	// Load configuration
	cfg, err := config.Load(cfgPath)
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to load config")
	}

	// Load credentials
	exchangeNames := cfg.GetEnabledExchangeNames()
	creds, err := config.LoadMultiExchangeCredentials(*envPath, exchangeNames)
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to load API credentials")
	}

	// Get CoinDCX credentials
	var coindcxCreds *config.ExchangeCredentials
	for i := range creds.Credentials {
		if creds.Credentials[i].Name == "coindcx" {
			coindcxCreds = &creds.Credentials[i]
			break
		}
	}
	if coindcxCreds == nil {
		log.Fatal().Msg("CoinDCX credentials not found")
	}

	// Create CoinDCX API client
	api := exchange.NewCoinDCXAPI(
		coindcxCreds.APIKey,
		coindcxCreds.APISecret,
		"https://api.coindcx.com",
		log,
		true, // useFutures
	)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// List positions if requested
	if *listPositions {
		log.Info().Msg("Fetching active positions...")
		positions, err := api.GetOpenPositions(ctx)
		if err != nil {
			log.Fatal().Err(err).Msg("Failed to get positions")
		}

		fmt.Println("\n" + "═══════════════════════════════════════════════════════════════")
		fmt.Println("                    ACTIVE POSITIONS (FILLED)")
		fmt.Println("═══════════════════════════════════════════════════════════════")

		if len(positions) == 0 {
			fmt.Println("\nNo active positions found")
			fmt.Println("\nYou need an active (filled) position to set TP/SL")
			return
		}

		for i, pos := range positions {
			fmt.Printf("\n--- Position %d ---\n", i+1)

			// Extract key fields
			if id, ok := pos["id"].(string); ok {
				fmt.Printf("  ID:        %s  <-- Use this for --position-id\n", id)
			}
			if pair, ok := pos["pair"].(string); ok {
				fmt.Printf("  Pair:      %s\n", pair)
			}
			if side, ok := pos["side"].(string); ok {
				fmt.Printf("  Side:      %s\n", side)
			}
			if qty, ok := pos["quantity"].(float64); ok {
				fmt.Printf("  Quantity:  %.8f\n", qty)
			}
			if avgPrice, ok := pos["avg_price"].(float64); ok {
				fmt.Printf("  Avg Price: %.8f\n", avgPrice)
			}
			if pnl, ok := pos["pnl"].(float64); ok {
				fmt.Printf("  PnL:       %.4f\n", pnl)
			}
			// Show existing TP/SL if any
			if tp, ok := pos["take_profit_price"].(float64); ok && tp > 0 {
				fmt.Printf("  TP:        %.8f\n", tp)
			}
			if sl, ok := pos["stop_loss_price"].(float64); ok && sl > 0 {
				fmt.Printf("  SL:        %.8f\n", sl)
			}
		}

		fmt.Println("\n═══════════════════════════════════════════════════════════════")
		fmt.Printf("Total active positions: %d\n", len(positions))
		fmt.Println("═══════════════════════════════════════════════════════════════")
		return
	}

	// Validate inputs for TPSL creation
	if *positionID == "" {
		log.Fatal().Msg("--position-id is required. Use --list to see open positions.")
	}

	if *takeProfit == 0 && *stopLoss == 0 {
		log.Fatal().Msg("At least one of --tp or --sl must be specified")
	}

	if *pair == "" {
		log.Warn().Msg("--pair not specified, using default precision (0.000001)")
	}

	// Create TP/SL
	log.Info().
		Str("position_id", *positionID).
		Str("pair", *pair).
		Float64("take_profit", *takeProfit).
		Float64("stop_loss", *stopLoss).
		Msg("Creating TP/SL for position...")

	result, err := api.CreatePositionTPSL(ctx, *positionID, *pair, *takeProfit, *stopLoss)
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to create TP/SL")
	}

	// Print result
	fmt.Println("\n=== TP/SL Creation Result ===")

	if result.TakeProfit != nil {
		fmt.Println("\n--- Take Profit ---")
		if result.TakeProfit.Success {
			fmt.Printf("✅ Success!\n")
			fmt.Printf("   ID: %s\n", result.TakeProfit.ID)
			fmt.Printf("   Pair: %s\n", result.TakeProfit.Pair)
			fmt.Printf("   Side: %s\n", result.TakeProfit.Side)
			fmt.Printf("   Status: %s\n", result.TakeProfit.Status)
			fmt.Printf("   Order Type: %s\n", result.TakeProfit.OrderType)
			fmt.Printf("   Stop Price: %.8f\n", result.TakeProfit.StopPrice)
		} else {
			fmt.Printf("❌ Failed: %s\n", result.TakeProfit.Error)
		}
	}

	if result.StopLoss != nil {
		fmt.Println("\n--- Stop Loss ---")
		if result.StopLoss.Success {
			fmt.Printf("✅ Success!\n")
			fmt.Printf("   ID: %s\n", result.StopLoss.ID)
			fmt.Printf("   Pair: %s\n", result.StopLoss.Pair)
			fmt.Printf("   Side: %s\n", result.StopLoss.Side)
			fmt.Printf("   Status: %s\n", result.StopLoss.Status)
			fmt.Printf("   Order Type: %s\n", result.StopLoss.OrderType)
			fmt.Printf("   Stop Price: %.8f\n", result.StopLoss.StopPrice)
		} else {
			fmt.Printf("❌ Failed: %s\n", result.StopLoss.Error)
		}
	}

	// Print raw JSON
	resultJSON, _ := json.MarshalIndent(result, "", "  ")
	fmt.Printf("\nRaw Result:\n%s\n", string(resultJSON))

	log.Info().Msg("Done!")
}
