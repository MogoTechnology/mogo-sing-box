package log

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

func newURLTestDebugFactory(t *testing.T, level Level) (ObservableFactory, *bytes.Buffer) {
	t.Helper()
	var output bytes.Buffer
	factory := NewDefaultFactory(context.Background(), Formatter{BaseTime: time.Now(), DisableColors: true}, &output, "", nil, false)
	factory.SetLevel(level)
	if err := factory.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { factory.Close() })
	return factory, &output
}

// At the app's default level, warn, the info and debug lines of a URL test are written, marked
// with their level, and the other info lines are not.
func TestH_URLTestDebugPromotesOnlyURLTestLines(t *testing.T) {
	factory, output := newURLTestDebugFactory(t, LevelWarn)
	logger := factory.NewLogger("monitoring")

	URLTestLogger(logger).Info("MONITORING test awg-1")
	logger.DebugContext(ContextWithURLTestDebug(context.Background()), "outbound connection to www.gstatic.com:443")
	logger.Info("user traffic")
	logger.InfoContext(context.Background(), "user traffic with a context")

	lines := output.String()
	if strings.Count(lines, "ERROR") != 2 {
		t.Errorf("want 2 error lines:\n%s", lines)
	}
	for _, want := range []string{
		"monitoring: " + URLTestDebugMark + "[info] MONITORING test awg-1",
		"monitoring: " + URLTestDebugMark + "[debug] outbound connection to www.gstatic.com:443",
	} {
		if !strings.Contains(lines, want) {
			t.Errorf("missing %q in:\n%s", want, lines)
		}
	}
	if strings.Contains(lines, "user traffic") {
		t.Errorf("a line not of a URL test was promoted:\n%s", lines)
	}
}

// An error of a URL test is marked and keeps its level; one context marked twice is marked once.
func TestH_URLTestDebugMarksErrorsOnce(t *testing.T) {
	factory, output := newURLTestDebugFactory(t, LevelWarn)
	logger := URLTestLogger(URLTestLogger(factory.NewLogger("awg")))

	logger.ErrorContext(ContextWithURLTestDebug(context.Background()), "handshake failed")

	lines := output.String()
	if !strings.Contains(lines, "ERROR") || !strings.Contains(lines, "awg: "+URLTestDebugMark+"[error] handshake failed") {
		t.Errorf("unexpected output:\n%s", lines)
	}
	if strings.Count(lines, URLTestDebugMark) != 1 {
		t.Errorf("marked more than once:\n%s", lines)
	}
}

func TestH_URLTestDebugOff(t *testing.T) {
	URLTestDebugEnabled = false
	t.Cleanup(func() { URLTestDebugEnabled = true })
	factory, output := newURLTestDebugFactory(t, LevelWarn)

	URLTestLogger(factory.NewLogger("monitoring")).Info("MONITORING test awg-1")

	if output.Len() != 0 {
		t.Errorf("promoted while off:\n%s", output.String())
	}
}

func TestH_URLTestDebugVerbose(t *testing.T) {
	for format, want := range map[string]bool{
		"%v - Sending handshake initiation":                                   true,
		"%s - Handshake did not complete after %d seconds, retrying (try %d)": true,
		"%v - Receiving keepalive packet":                                     true,
		"Routine: decryption worker %d - started":                             false,
		"UAPI: Updating junk count":                                           false,
		"%v - UAPI: Created":                                                  false,
	} {
		if got := URLTestDebugVerbose(format); got != want {
			t.Errorf("URLTestDebugVerbose(%q) = %v, want %v", format, got, want)
		}
	}
}
