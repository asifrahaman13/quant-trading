// Package logger provides logging configuration for the trading bot.
package logger

import (
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/rs/zerolog"
	"gopkg.in/natefinch/lumberjack.v2"
)

// Logger wraps zerolog.Logger with additional context.
type Logger struct {
	zerolog.Logger
	lokiWriter *LokiWriter
}

// Config holds logger configuration.
type Config struct {
	Name        string
	Level       string
	LogFile     string
	Console     bool
	MaxBytes    int
	BackupCount int
	// Loki configuration
	LokiEnabled     bool
	LokiURL         string
	LokiUserID      string
	LokiAccessToken string
	LokiBatchSize   int
	LokiFlushPeriod time.Duration
}

// New creates a new logger with the given configuration.
func New(cfg Config) *Logger {
	// Parse log level
	level := parseLevel(cfg.Level)

	var writers []io.Writer
	var lokiWriter *LokiWriter

	// Console output
	if cfg.Console {
		consoleWriter := zerolog.ConsoleWriter{
			Out:        os.Stdout,
			TimeFormat: "2006-01-02 15:04:05",
		}
		writers = append(writers, consoleWriter)
	}

	// File output with rotation
	if cfg.LogFile != "" {
		// Ensure log directory exists
		logDir := filepath.Dir(cfg.LogFile)
		if err := os.MkdirAll(logDir, 0755); err == nil {
			maxBytes := cfg.MaxBytes
			if maxBytes == 0 {
				maxBytes = 100 * 1024 * 1024 // 100 MB default
			}
			backupCount := cfg.BackupCount
			if backupCount == 0 {
				backupCount = 5
			}

			fileWriter := &lumberjack.Logger{
				Filename:   cfg.LogFile,
				MaxSize:    maxBytes / (1024 * 1024), // Convert to MB
				MaxBackups: backupCount,
				Compress:   true,
			}
			writers = append(writers, fileWriter)
		}
	}

	// Loki output
	if cfg.LokiEnabled && cfg.LokiURL != "" && cfg.LokiAccessToken != "" {
		lokiCfg := LokiConfig{
			Enabled:     true,
			URL:         cfg.LokiURL,
			UserID:      cfg.LokiUserID,
			AccessToken: cfg.LokiAccessToken,
			BatchSize:   cfg.LokiBatchSize,
			FlushPeriod: cfg.LokiFlushPeriod,
		}
		labels := map[string]string{
			"service": cfg.Name,
			"app":     "go-scalping",
		}
		lokiWriter = NewLokiWriter(lokiCfg, labels)
		writers = append(writers, lokiWriter)
	}

	// Create multi-writer
	var writer io.Writer
	if len(writers) == 0 {
		writer = os.Stdout
	} else if len(writers) == 1 {
		writer = writers[0]
	} else {
		writer = io.MultiWriter(writers...)
	}

	// Create logger
	logger := zerolog.New(writer).
		With().
		Timestamp().
		Str("service", cfg.Name).
		Logger().
		Level(level)

	return &Logger{Logger: logger, lokiWriter: lokiWriter}
}

// Close closes the logger and flushes any pending logs.
func (l *Logger) Close() {
	if l.lokiWriter != nil {
		l.lokiWriter.Close()
	}
}

// parseLevel converts a string log level to zerolog.Level.
func parseLevel(level string) zerolog.Level {
	switch level {
	case "DEBUG", "debug":
		return zerolog.DebugLevel
	case "INFO", "info":
		return zerolog.InfoLevel
	case "WARNING", "WARN", "warning", "warn":
		return zerolog.WarnLevel
	case "ERROR", "error":
		return zerolog.ErrorLevel
	default:
		return zerolog.InfoLevel
	}
}

// WithSymbol returns a logger with symbol context.
func (l *Logger) WithSymbol(symbol string) *Logger {
	return &Logger{Logger: l.With().Str("symbol", symbol).Logger(), lokiWriter: l.lokiWriter}
}

// WithField returns a logger with an additional string field.
func (l *Logger) WithField(key, value string) *Logger {
	return &Logger{Logger: l.With().Str(key, value).Logger(), lokiWriter: l.lokiWriter}
}

// WithCascade returns a logger with cascade level context.
func (l *Logger) WithCascade(level int, candles int, lookback int) *Logger {
	return &Logger{
		Logger: l.With().
			Int("cascade", level).
			Int("candles", candles).
			Int("lookback", lookback).
			Logger(),
		lokiWriter: l.lokiWriter,
	}
}
