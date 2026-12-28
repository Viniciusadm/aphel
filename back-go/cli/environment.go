package cli

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"strings"

	"aphel/config"
)

func Prepare(ctx context.Context) {
	path, err := config.LoadFile()
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level(os.Getenv("RUST_LOG"))})))
	switch {
	case err == nil:
		slog.InfoContext(ctx, "loaded environment", "path", path)
	case !errors.Is(err, fs.ErrNotExist):
		slog.WarnContext(ctx, "failed to load .env file", "error", err)
	}
}

func level(filter string) slog.Level {
	for rule := range strings.SplitSeq(filter, ",") {
		switch strings.ToLower(strings.TrimSpace(rule)) {
		case "trace", "debug":
			return slog.LevelDebug
		case "warn":
			return slog.LevelWarn
		case "error":
			return slog.LevelError
		case "off":
			return slog.LevelError + 1
		}
	}
	return slog.LevelInfo
}
