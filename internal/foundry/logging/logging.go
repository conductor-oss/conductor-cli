// Package logging writes leveled diagnostic logs to stderr in a human-readable
// format. Loggers travel on the context; without one, logging is discarded.
package logging

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"strings"
)

const (
	// LevelTrace is below slog.LevelDebug and covers HTTP headers and bodies.
	LevelTrace = slog.Level(-8)
	// LevelOff is above every level, so nothing is logged.
	LevelOff = slog.Level(math.MaxInt32)
)

// Levels lists the accepted level names from least to most verbose.
var Levels = []string{"off", "error", "warn", "info", "debug", "trace"}

var levels = map[string]slog.Level{
	"off": LevelOff, "error": slog.LevelError, "warn": slog.LevelWarn,
	"info": slog.LevelInfo, "debug": slog.LevelDebug, "trace": LevelTrace,
}

// ParseLevel reads a level name. Case and surrounding space are ignored, and
// an empty value is off.
func ParseLevel(value string) (slog.Level, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return LevelOff, nil
	}
	if level, ok := levels[value]; ok {
		return level, nil
	}
	return LevelOff, fmt.Errorf("unknown log level %q", value)
}

type contextKey struct{}

// NewContext returns a context carrying the logger.
func NewContext(ctx context.Context, logger *slog.Logger) context.Context {
	return context.WithValue(ctx, contextKey{}, logger)
}

var discard = slog.New(slog.DiscardHandler)

// FromContext returns the context's logger, or one that discards everything.
// It never falls back to slog.Default, which writes to stderr.
func FromContext(ctx context.Context) *slog.Logger {
	if logger, ok := ctx.Value(contextKey{}).(*slog.Logger); ok {
		return logger
	}
	return discard
}

// Component returns the context's logger labeled with a subsystem name, which
// the handler shows as a prefix on the message.
func Component(ctx context.Context, name string) *slog.Logger {
	return FromContext(ctx).With(ComponentKey, name)
}
