package utils

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	// Default log level (info level logs)
	defaultLogLevel = "info"
	// Default log format (structuted JSON logs)
	defaultLogFormat = "json"
)

// Unexported type for the context key to avoid collisions with other packages
type loggerContextKey struct{}

// Key for logger in context
var loggerKey = loggerContextKey{}

var (
	// Global logger instance
	logger *slog.Logger
	// Once to ensure logger is initialized only once
	loggerOnce sync.Once
)

// Function to get the global logger instance and instantiate it if not already done
func GetLogger() *slog.Logger {
	loggerOnce.Do(func() {
		logger = initializeLogger(os.Stderr)
		slog.SetDefault(logger)
	})
	return logger
}

// Function to parse a log level string into a slog.Level.
// Unknown values default to info. The legacy zap levels dpanic, panic, and fatal
// are still accepted and map to error since slog has no higher level.
func parseLogLevel(logLevel string) slog.Level {
	switch strings.ToLower(logLevel) {
	case "debug":
		return slog.LevelDebug
	case "info":
		return slog.LevelInfo
	case "warn", "warning":
		return slog.LevelWarn
	case "error", "dpanic", "panic", "fatal":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// Function to initialize the logger with configuration from environment variables
func initializeLogger(w io.Writer) *slog.Logger {
	// Get basic log configuration from environment
	logLevel := GetEnvOrDefault("LOG_LEVEL", defaultLogLevel)
	logFormat := GetEnvOrDefault("LOG_FORMAT", defaultLogFormat)

	opts := &slog.HandlerOptions{
		AddSource: true,
		Level:     parseLogLevel(logLevel),
	}

	// Configure handler based on format
	var handler slog.Handler
	switch strings.ToLower(logFormat) {
	case "console", "text":
		handler = slog.NewTextHandler(w, opts)
	default:
		handler = slog.NewJSONHandler(w, opts)
	}

	return slog.New(handler)
}

// Helper function to get logger from context
func GetLoggerFromContext(ctx context.Context) *slog.Logger {
	if logger, ok := ctx.Value(loggerKey).(*slog.Logger); ok {
		return logger
	}
	// Fallback to the default logger if not found in context
	return GetLogger()
}

// Helper function to save logger to context
func SaveLoggerToContext(ctx context.Context, logger *slog.Logger) context.Context {
	return context.WithValue(ctx, loggerKey, logger)
}

// LogWriter is an io.Writer that emits each newline-terminated line written to it
// as a log record at the configured level. It is safe for concurrent use.
type LogWriter struct {
	Logger *slog.Logger
	Level  slog.Level

	mu  sync.Mutex
	buf bytes.Buffer
}

// Write buffers p and logs every complete line it contains
func (w *LogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.buf.Write(p)
	for {
		line, err := w.buf.ReadBytes('\n')
		if err != nil {
			// Incomplete line; put it back and wait for more data
			w.buf.Write(line)
			break
		}
		w.log(line)
	}
	return len(p), nil
}

// Sync logs any buffered partial line
func (w *LogWriter) Sync() error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.buf.Len() > 0 {
		w.log(w.buf.Bytes())
		w.buf.Reset()
	}
	return nil
}

// Close flushes any buffered partial line
func (w *LogWriter) Close() error {
	return w.Sync()
}

func (w *LogWriter) log(line []byte) {
	msg := strings.TrimRight(string(line), "\r\n")
	if msg == "" {
		return
	}
	ctx := context.Background()
	if !w.Logger.Enabled(ctx, w.Level) {
		return
	}
	// A zero PC omits the source attribute, which would otherwise always point at this function
	_ = w.Logger.Handler().Handle(ctx, slog.NewRecord(time.Now(), w.Level, msg, 0))
}
