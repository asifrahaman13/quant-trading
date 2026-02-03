#!/bin/bash

# Change of Structure Detection Script
# Analyzes all symbols for change of structure patterns

echo "🚀 Building Change of Structure Detection Tool..."
cd "$(dirname "$0")"

# Build the tool
if ! go build ./cmd/test_change_of_structure; then
    echo "❌ Build failed"
    exit 1
fi

echo "✅ Build successful"
echo ""

# Default arguments
CONFIG_PATH="./configs/service_c.yaml"
ENV_PATH=""
DEBUG_MODE=false
WORKERS=20
TIMEFRAME="5m"
CANDLES=120
ANALYSIS_CANDLES=25

# Parse command line arguments
while [[ $# -gt 0 ]]; do
    case $1 in
        --config)
            CONFIG_PATH="$2"
            shift 2
            ;;
        --env)
            ENV_PATH="$2"
            shift 2
            ;;
        --workers)
            WORKERS="$2"
            shift 2
            ;;
        --timeframe)
            TIMEFRAME="$2"
            shift 2
            ;;
        --candles)
            CANDLES="$2"
            shift 2
            ;;
        --analysis-candles)
            ANALYSIS_CANDLES="$2"
            shift 2
            ;;
        --debug)
            DEBUG_MODE=true
            shift
            ;;
        -h|--help)
            echo "Usage: $0 [OPTIONS]"
            echo ""
            echo "Options:"
            echo "  --config PATH         Path to config file (default: ./configs/service_c.yaml)"
            echo "  --env PATH            Path to .env file (optional)"
            echo "  --workers NUM         Number of concurrent workers (default: 20)"
            echo "  --timeframe TF        Timeframe for analysis (default: 5m)"
            echo "  --candles NUM         Number of candles to fetch (default: 50)"
            echo "  --analysis-candles NUM Number of candles to use for analysis (default: 30)"
            echo "  --debug               Enable debug mode with detailed output"
            echo "  -h, --help            Show this help message"
            echo ""
            echo "Examples:"
            echo "  $0                                          # Run with default settings"
            echo "  $0 --debug                                 # Run with debug output"
            echo "  $0 --workers 50                            # Use 50 concurrent workers"
            echo "  $0 --timeframe 15m --candles 100           # Use 15m timeframe with 100 candles"
            echo "  $0 --analysis-candles 40                   # Use 40 candles for analysis"
            exit 0
            ;;
        *)
            echo "Unknown option: $1"
            echo "Use --help for usage information"
            exit 1
            ;;
    esac
done

# Build command arguments
CMD_ARGS="--config $CONFIG_PATH --workers $WORKERS --timeframe $TIMEFRAME --candles $CANDLES --analysis-candles $ANALYSIS_CANDLES"
if [[ -n "$ENV_PATH" ]]; then
    CMD_ARGS="$CMD_ARGS --env $ENV_PATH"
fi
if [[ "$DEBUG_MODE" == true ]]; then
    CMD_ARGS="$CMD_ARGS --debug"
fi

echo "🔍 Running Change of Structure Detection..."
echo "Config: $CONFIG_PATH"
echo "Workers: $WORKERS"
echo "Timeframe: $TIMEFRAME"
echo "Candles: $CANDLES"
echo "Analysis Candles: $ANALYSIS_CANDLES"
if [[ "$DEBUG_MODE" == true ]]; then
    echo "Mode: DEBUG (detailed output)"
else
    echo "Mode: STANDARD (summary only)"
fi
echo ""

# Run the detection with timeout
timeout 300s ./test_change_of_structure $CMD_ARGS

EXIT_CODE=$?

if [[ $EXIT_CODE -eq 124 ]]; then
    echo ""
    echo "⏰ Analysis timed out after 5 minutes"
    echo "💡 Try running with fewer symbols or use --debug for progress tracking"
elif [[ $EXIT_CODE -eq 0 ]]; then
    echo ""
    echo "✅ Analysis completed successfully"
else
    echo ""
    echo "❌ Analysis failed with exit code: $EXIT_CODE"
fi

# Clean up
rm -f ./test_change_of_structure

exit $EXIT_CODE