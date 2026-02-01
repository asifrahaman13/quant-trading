package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/asifr/go-scalping/internal/config"
	"github.com/asifr/go-scalping/pkg/logger"
	"github.com/redis/go-redis/v9"
)

type diff struct {
	Key   string
	Path  string
	Left  interface{}
	Right interface{}
}

func main() {
	var (
		configPath  = flag.String("config", "", "Path to config YAML (merged with configs/shared.yaml if present)")
		leftPrefix  = flag.String("left", "smc_py", "Left key prefix (e.g. Python writer)")
		rightPrefix = flag.String("right", "smc_go", "Right key prefix (e.g. Go writer)")
		kindsCSV    = flag.String("kinds", "direction,liquidation", "Comma-separated kinds to compare: direction, liquidation, execution")
		// NOTE: last_candle is often a *forming* candle and changes continuously; it will not be stable
		// between two services unless both run at the exact same moment. We ignore it by default to
		// compare only the deterministic analysis outputs.
		ignoreCSV   = flag.String("ignore", "timestamp,service_version,order_result,candles_analyzed,direction.timestamp,direction.candles_analyzed,last_candle,direction.last_candle", "Comma-separated dotted paths to remove before diff")
		limit       = flag.Int("limit", 25, "Max symbols to compare (from config.market.symbols)")
	)
	flag.Parse()

	cfgPath := *configPath
	if cfgPath == "" {
		cwd, _ := os.Getwd()
		candidate := filepath.Join(cwd, "configs", "shared.yaml")
		if _, err := os.Stat(candidate); err == nil {
			cfgPath = candidate
		} else {
			cfgPath = config.FindConfigPath(cwd)
		}
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		panic(err)
	}

	log := logger.New(logger.Config{
		Name:    "parity_check",
		Level:   "INFO",
		Console: true,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	redisAddr := fmt.Sprintf("%s:%d", cfg.Redis.Host, cfg.Redis.Port)
	redisPwd := ""
	if cfg.Redis.Password != nil {
		redisPwd = *cfg.Redis.Password
	}
	rdb := redis.NewClient(&redis.Options{
		Addr:     redisAddr,
		Password: redisPwd,
		DB:       cfg.Redis.DB,
	})
	if err := rdb.Ping(ctx).Err(); err != nil {
		log.Fatal().Err(err).Msg("Redis ping failed")
	}
	defer rdb.Close()

	symbols := cfg.Market.Symbols
	if *limit > 0 && *limit < len(symbols) {
		symbols = symbols[:*limit]
	}

	kinds := splitCSV(*kindsCSV)
	ignorePaths := splitCSV(*ignoreCSV)

	totalDiffs := 0

	for _, sym := range symbols {
		for _, kind := range kinds {
			left, _ := getRawJSON(ctx, rdb, *leftPrefix, kind, sym)
			right, _ := getRawJSON(ctx, rdb, *rightPrefix, kind, sym)
			totalDiffs += compareAndPrint(kind, sym, left, right, ignorePaths)
		}
	}

	if totalDiffs == 0 {
		fmt.Println("✅ Parity check PASS (no diffs found)")
	} else {
		fmt.Printf("❌ Parity check found %d diffs\n", totalDiffs)
	}
}

func getRawJSON(ctx context.Context, rdb *redis.Client, prefix, kind, symbol string) (map[string]interface{}, error) {
	key := fmt.Sprintf("%s:%s:%s", prefix, kind, symbol)
	s, err := rdb.Get(ctx, key).Result()
	if err == redis.Nil {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out map[string]interface{}
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return nil, err
	}
	return out, nil
}

func compareAndPrint(kind, symbol string, left, right map[string]interface{}, ignorePaths []string) int {
	// If both absent, ok; if one absent, diff.
	if left == nil && right == nil {
		return 0
	}
	if left == nil || right == nil {
		fmt.Printf("[%s] %s missing on one side (left=%v right=%v)\n", symbol, kind, left != nil, right != nil)
		return 1
	}

	normalize(left, ignorePaths)
	normalize(right, ignorePaths)

	diffs := []diff{}
	diffMaps(kind, "", left, right, &diffs)

	if len(diffs) == 0 {
		return 0
	}

	fmt.Printf("❌ %s %s: %d diffs\n", symbol, kind, len(diffs))
	for i, d := range diffs {
		if i >= 5 {
			fmt.Printf("  ... and %d more\n", len(diffs)-5)
			break
		}
		fmt.Printf("  - %s: left=%v right=%v\n", d.Path, d.Left, d.Right)
	}
	return len(diffs)
}

func normalize(m map[string]interface{}, ignorePaths []string) {
	for _, p := range ignorePaths {
		deletePath(m, p)
	}
	normalizeTimestamps(m)
}

func diffMaps(kind, path string, left, right map[string]interface{}, diffs *[]diff) {
	keys := make([]string, 0, len(left)+len(right))
	seen := map[string]bool{}
	for k := range left {
		seen[k] = true
		keys = append(keys, k)
	}
	for k := range right {
		if !seen[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)

	for _, k := range keys {
		lp, lok := left[k]
		rp, rok := right[k]
		p := k
		if path != "" {
			p = path + "." + k
		}
		if !lok || !rok {
			*diffs = append(*diffs, diff{Key: k, Path: p, Left: lp, Right: rp})
			continue
		}
		diffValues(kind, p, lp, rp, diffs)
	}
}

func diffValues(kind, path string, left, right interface{}, diffs *[]diff) {
	// Map
	lm, lok := left.(map[string]interface{})
	rm, rok := right.(map[string]interface{})
	if lok && rok {
		diffMaps(kind, path, lm, rm, diffs)
		return
	}

	// Slice
	ls, lok := left.([]interface{})
	rs, rok := right.([]interface{})
	if lok && rok {
		if len(ls) != len(rs) {
			*diffs = append(*diffs, diff{Path: path, Left: fmt.Sprintf("len=%d", len(ls)), Right: fmt.Sprintf("len=%d", len(rs))})
			return
		}
		for i := 0; i < len(ls); i++ {
			diffValues(kind, fmt.Sprintf("%s[%d]", path, i), ls[i], rs[i], diffs)
		}
		return
	}

	// Basic / fallback
	if !reflect.DeepEqual(left, right) {
		// Tolerate numeric type differences (int vs float) by stringifying
		if fmt.Sprintf("%v", left) == fmt.Sprintf("%v", right) {
			return
		}
		// Tolerate float rounding noise
		if strings.Contains(fmt.Sprintf("%T", left), "float") || strings.Contains(fmt.Sprintf("%T", right), "float") {
			if fmt.Sprintf("%.8f", toFloat(left)) == fmt.Sprintf("%.8f", toFloat(right)) {
				return
			}
		}
		*diffs = append(*diffs, diff{Path: path, Left: left, Right: right})
	}
}

func toFloat(v interface{}) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case int:
		return float64(t)
	case int64:
		return float64(t)
	case string:
		f, _ := strconv.ParseFloat(t, 64)
		return f
	default:
		return 0
	}
}

func splitCSV(s string) []string {
	raw := strings.Split(s, ",")
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		out = append(out, v)
	}
	return out
}

func deletePath(root map[string]interface{}, dotted string) {
	parts := splitCSV(strings.ReplaceAll(dotted, ".", ","))
	if len(parts) == 0 {
		return
	}
	var cur interface{} = root
	for i := 0; i < len(parts); i++ {
		m, ok := cur.(map[string]interface{})
		if !ok {
			return
		}
		k := parts[i]
		if i == len(parts)-1 {
			delete(m, k)
			return
		}
		cur = m[k]
	}
}

func normalizeTimestamps(v interface{}) {
	switch t := v.(type) {
	case map[string]interface{}:
		for k, child := range t {
			// Canonicalize any field named "timestamp"
			if k == "timestamp" {
				if s, ok := child.(string); ok {
					if ts, ok := parseAnyTime(s); ok {
						// Store as unix seconds for stable comparison
						t[k] = ts.Unix()
						continue
					}
				}
			}
			normalizeTimestamps(child)
		}
	case []interface{}:
		for i := range t {
			normalizeTimestamps(t[i])
		}
	}
}

func parseAnyTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}

	// Try RFC3339 / RFC3339Nano first (Go side)
	if ts, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return ts, true
	}
	if ts, err := time.Parse(time.RFC3339, s); err == nil {
		return ts, true
	}

	// Python / pandas style (no timezone)
	layouts := []string{
		"2006-01-02 15:04:05",
		"2006-01-02 15:04:05.999999",
		"2006-01-02T15:04:05",
		"2006-01-02T15:04:05.999999",
		"2006-01-02T15:04:05.999999999",
	}
	for _, layout := range layouts {
		if ts, err := time.Parse(layout, s); err == nil {
			return ts, true
		}
	}

	return time.Time{}, false
}

