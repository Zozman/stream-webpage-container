package utils

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"testing"
)

// Reset the logger singleton for testing
func resetLogger() {
	logger = nil
	loggerOnce = sync.Once{}
}

func TestGetLogger(t *testing.T) {
	t.Cleanup(func() {
		resetLogger()
	})

	t.Run("Logger Is Returned", func(t *testing.T) {
		resetLogger()

		logger1 := GetLogger()

		if logger1 == nil {
			t.Fatal("Expected logger to be non-nil")
		}
	})

	t.Run("Logger Is A Singleton", func(t *testing.T) {
		resetLogger()

		if GetLogger() != GetLogger() {
			t.Error("Expected GetLogger to return the same instance on subsequent calls")
		}
	})
}

func TestParseLogLevel(t *testing.T) {
	tests := map[string]slog.Level{
		"debug":   slog.LevelDebug,
		"DEBUG":   slog.LevelDebug,
		"info":    slog.LevelInfo,
		"warn":    slog.LevelWarn,
		"warning": slog.LevelWarn,
		"error":   slog.LevelError,
		"dpanic":  slog.LevelError,
		"panic":   slog.LevelError,
		"fatal":   slog.LevelError,
		"invalid": slog.LevelInfo,
		"":        slog.LevelInfo,
	}
	for input, expected := range tests {
		if got := parseLogLevel(input); got != expected {
			t.Errorf("parseLogLevel(%q) = %v, expected %v", input, got, expected)
		}
	}
}

func TestInitializeLogger(t *testing.T) {
	ctx := context.Background()

	t.Run("Default Logger", func(t *testing.T) {
		var buf bytes.Buffer
		logger := initializeLogger(&buf)

		if logger == nil {
			t.Fatal("Expected logger to be non-nil")
		}
		if logger.Enabled(ctx, slog.LevelDebug) {
			t.Error("Expected default logger to be disabled for debug level")
		}
		if !logger.Enabled(ctx, slog.LevelInfo) {
			t.Error("Expected default logger to be enabled for info level")
		}
	})

	t.Run("Debug Log Level", func(t *testing.T) {
		t.Setenv("LOG_LEVEL", "debug")
		t.Setenv("LOG_FORMAT", "json")

		logger := initializeLogger(&bytes.Buffer{})

		if !logger.Enabled(ctx, slog.LevelDebug) {
			t.Error("Expected logger to be enabled for debug level")
		}
	})

	t.Run("Invalid Log Level Defaults To Info", func(t *testing.T) {
		t.Setenv("LOG_LEVEL", "invalid_level")
		t.Setenv("LOG_FORMAT", "json")

		logger := initializeLogger(&bytes.Buffer{})

		if !logger.Enabled(ctx, slog.LevelInfo) {
			t.Error("Expected logger to default to info level for invalid log level")
		}
		if logger.Enabled(ctx, slog.LevelDebug) {
			t.Error("Expected logger to be disabled for debug level when defaulting to info")
		}
	})

	t.Run("Console Log Format", func(t *testing.T) {
		t.Setenv("LOG_LEVEL", "info")
		t.Setenv("LOG_FORMAT", "console")

		var buf bytes.Buffer
		initializeLogger(&buf).Info("hello", slog.String("key", "value"))

		out := buf.String()
		if !strings.Contains(out, "msg=hello") || !strings.Contains(out, "key=value") {
			t.Errorf("Expected text formatted output, got %q", out)
		}
	})

	t.Run("JSON Log Format", func(t *testing.T) {
		t.Setenv("LOG_LEVEL", "info")
		t.Setenv("LOG_FORMAT", "json")

		var buf bytes.Buffer
		initializeLogger(&buf).Info("hello", slog.String("key", "value"))

		var record map[string]any
		if err := json.Unmarshal(buf.Bytes(), &record); err != nil {
			t.Fatalf("Expected JSON output, got %q: %v", buf.String(), err)
		}
		if record["msg"] != "hello" || record["key"] != "value" {
			t.Errorf("Unexpected JSON record: %v", record)
		}
	})

	t.Run("Invalid Log Format Defaults To JSON", func(t *testing.T) {
		t.Setenv("LOG_LEVEL", "info")
		t.Setenv("LOG_FORMAT", "invalid_format")

		var buf bytes.Buffer
		initializeLogger(&buf).Info("hello")

		if !json.Valid(buf.Bytes()) {
			t.Errorf("Expected JSON output for invalid format, got %q", buf.String())
		}
	})
}

func TestGetLoggerFromContext(t *testing.T) {
	t.Cleanup(func() {
		resetLogger()
	})

	t.Run("Logger Found In Context", func(t *testing.T) {
		testLogger := slog.New(slog.DiscardHandler)

		ctx := SaveLoggerToContext(context.Background(), testLogger)
		retrievedLogger := GetLoggerFromContext(ctx)

		if retrievedLogger != testLogger {
			t.Error("Expected to retrieve the same logger from context")
		}
	})

	t.Run("Logger Not Found In Context Falls Back To Global", func(t *testing.T) {
		resetLogger()

		retrievedLogger := GetLoggerFromContext(context.Background())

		if retrievedLogger != GetLogger() {
			t.Error("Expected to fallback to global logger when not found in context")
		}
	})
}

func TestSaveLoggerToContext(t *testing.T) {
	t.Run("Context Is Not Modified In Place", func(t *testing.T) {
		testLogger := slog.New(slog.DiscardHandler)

		originalCtx := context.Background()
		newCtx := SaveLoggerToContext(originalCtx, testLogger)

		if originalCtx.Value(loggerKey) != nil {
			t.Error("Expected original context to remain unmodified")
		}
		if newCtx.Value(loggerKey) != testLogger {
			t.Error("Expected new context to contain the logger")
		}
	})
}

func TestLogWriter(t *testing.T) {
	newWriter := func() (*LogWriter, *bytes.Buffer) {
		var buf bytes.Buffer
		l := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
		return &LogWriter{Logger: l, Level: slog.LevelDebug}, &buf
	}

	t.Run("Logs Each Complete Line", func(t *testing.T) {
		w, buf := newWriter()

		w.Write([]byte("first line\nsecond "))
		w.Write([]byte("line\n"))

		out := buf.String()
		if strings.Count(out, "\n") != 2 {
			t.Fatalf("Expected 2 log records, got %q", out)
		}
		if !strings.Contains(out, `msg="first line"`) || !strings.Contains(out, `msg="second line"`) {
			t.Errorf("Unexpected output: %q", out)
		}
		if !strings.Contains(out, "level=DEBUG") {
			t.Errorf("Expected debug level records, got %q", out)
		}
	})

	t.Run("Sync Flushes Partial Line", func(t *testing.T) {
		w, buf := newWriter()

		w.Write([]byte("partial"))
		if buf.Len() != 0 {
			t.Fatalf("Expected no output before sync, got %q", buf.String())
		}

		w.Sync()
		if !strings.Contains(buf.String(), "msg=partial") {
			t.Errorf("Expected partial line after sync, got %q", buf.String())
		}
	})

	t.Run("Skips Empty Lines", func(t *testing.T) {
		w, buf := newWriter()

		w.Write([]byte("\n\r\n"))
		w.Sync()

		if buf.Len() != 0 {
			t.Errorf("Expected no output for empty lines, got %q", buf.String())
		}
	})
}
