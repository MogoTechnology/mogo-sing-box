package log

import (
	"context"
	"strings"
)

// URL test debug logs, for a debug build only (branch yl/urltest-debug-logs): the info and debug
// lines of URL tests are lost at the app's default level (warn), and info or debug for everything
// is too much, AmneziaWG above all. So the lines of URL tests, and only those, are written at
// URLTestDebugLevel, the most severe level that neither panics nor exits, and begin with
// URLTestDebugMark and the level they had, e.g. "🔶URLTEST🔶[info] MONITORING test ...". Grep the
// mark to find them.
//
// A line is one of the URL tests when it is logged with a context of ContextWithURLTestDebug (the
// monitoring marks the context of every test: the dials of the outbounds tested, their DNS
// lookups, ...), or through a logger of URLTestLogger.

// URLTestDebugMark begins every promoted line.
const URLTestDebugMark = "🔶URLTEST🔶"

// URLTestDebugEnabled turns the promotion on.
var URLTestDebugEnabled = true

// URLTestDebugLevel is the level the lines are written at.
var URLTestDebugLevel Level = LevelError

type urlTestDebugKey struct{}

// ContextWithURLTestDebug marks ctx as one of a URL test: what is logged with it is promoted.
func ContextWithURLTestDebug(ctx context.Context) context.Context {
	if ctx == nil || URLTestDebugFromContext(ctx) {
		return ctx
	}
	return context.WithValue(ctx, urlTestDebugKey{}, true)
}

// URLTestDebugFromContext reports a context of ContextWithURLTestDebug.
func URLTestDebugFromContext(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	marked, _ := ctx.Value(urlTestDebugKey{}).(bool)
	return marked
}

// urlTestDebugPromote is what Log writes for a line of level logged with ctx: the line, promoted
// when ctx is of a URL test. Panic and fatal keep their level, as they panic and exit.
func urlTestDebugPromote(ctx context.Context, level Level, args []any) (Level, []any) {
	if !URLTestDebugEnabled || level <= LevelFatal || !URLTestDebugFromContext(ctx) {
		return level, args
	}
	marked := make([]any, 0, len(args)+1)
	marked = append(marked, URLTestDebugMark+"["+FormatLevel(level)+"] ")
	marked = append(marked, args...)
	if level > URLTestDebugLevel {
		level = URLTestDebugLevel
	}
	return level, marked
}

// URLTestLogger is logger with all its lines promoted, as those of a URL test: for a logger that
// logs nothing else, as the monitoring's. Logging with any context marks it.
func URLTestLogger(logger ContextLogger) ContextLogger {
	if logger == nil {
		return nil
	}
	if _, isDebug := logger.(*urlTestDebugLogger); isDebug {
		return logger
	}
	return &urlTestDebugLogger{logger}
}

type urlTestDebugLogger struct {
	logger ContextLogger
}

func (l *urlTestDebugLogger) Trace(args ...any) { l.TraceContext(context.Background(), args...) }
func (l *urlTestDebugLogger) Debug(args ...any) { l.DebugContext(context.Background(), args...) }
func (l *urlTestDebugLogger) Info(args ...any)  { l.InfoContext(context.Background(), args...) }
func (l *urlTestDebugLogger) Warn(args ...any)  { l.WarnContext(context.Background(), args...) }
func (l *urlTestDebugLogger) Error(args ...any) { l.ErrorContext(context.Background(), args...) }
func (l *urlTestDebugLogger) Fatal(args ...any) { l.logger.Fatal(args...) }
func (l *urlTestDebugLogger) Panic(args ...any) { l.logger.Panic(args...) }

func (l *urlTestDebugLogger) TraceContext(ctx context.Context, args ...any) {
	l.logger.TraceContext(ContextWithURLTestDebug(ctx), args...)
}

func (l *urlTestDebugLogger) DebugContext(ctx context.Context, args ...any) {
	l.logger.DebugContext(ContextWithURLTestDebug(ctx), args...)
}

func (l *urlTestDebugLogger) InfoContext(ctx context.Context, args ...any) {
	l.logger.InfoContext(ContextWithURLTestDebug(ctx), args...)
}

func (l *urlTestDebugLogger) WarnContext(ctx context.Context, args ...any) {
	l.logger.WarnContext(ContextWithURLTestDebug(ctx), args...)
}

func (l *urlTestDebugLogger) ErrorContext(ctx context.Context, args ...any) {
	l.logger.ErrorContext(ContextWithURLTestDebug(ctx), args...)
}

func (l *urlTestDebugLogger) FatalContext(ctx context.Context, args ...any) {
	l.logger.FatalContext(ctx, args...)
}

func (l *urlTestDebugLogger) PanicContext(ctx context.Context, args ...any) {
	l.logger.PanicContext(ctx, args...)
}

// URLTestDebugVerbose reports a verbose line of amneziawg-go worth promoting while a URL test may
// wait for the tunnel: the handshakes, keepalives, peers starting and stopping, the bind, the
// packets dropped. Not the routines starting and stopping, nor the UAPI settings, dozens of lines
// for each load of a device (the endpoint logs its config, without keys).
func URLTestDebugVerbose(format string) bool {
	return !strings.Contains(format, "Routine:") && !strings.Contains(format, "UAPI:")
}
