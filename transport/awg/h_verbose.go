package awg

import (
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/sagernet/sing/common/logger"
)

// hVerboseWarnEvery is how often a device warns of its failed handshakes: at most once in this
// time; the others stay debug lines.
const hVerboseWarnEvery = 30 * time.Second

// hVerboseWarnings are the verbose lines of amneziawg-go that tell a handshake failed. They are
// debug lines there, and a URL test that timed out on a peer that never answered left nothing in
// a log at the default level.
var hVerboseWarnings = []string{
	"Handshake did not complete after",
	"Retrying handshake because we stopped hearing back",
}

// hVerbose is a device's verbose log: debug lines, but for the failed handshakes, which are
// warnings, a few at most.
type hVerbose struct {
	logger     logger.ContextLogger
	warnedAt   atomic.Int64 // UnixNano of the last warning; 0 for none
	suppressed atomic.Uint64
}

func newHVerbose(logger logger.ContextLogger) *hVerbose {
	return &hVerbose{logger: logger}
}

func (v *hVerbose) log(format string, args ...any) {
	message := fmt.Sprintf(strings.ToLower(format), args...)
	if !hVerboseWarns(format) {
		v.logger.Debug(message)
		return
	}
	now := time.Now().UnixNano()
	last := v.warnedAt.Load()
	if (last != 0 && now-last < int64(hVerboseWarnEvery)) || !v.warnedAt.CompareAndSwap(last, now) {
		v.suppressed.Add(1)
		v.logger.Debug(message)
		return
	}
	if suppressed := v.suppressed.Swap(0); suppressed > 0 {
		message = fmt.Sprint(message, " (", suppressed, " more since the last warning)")
	}
	v.logger.Warn(message)
}

func hVerboseWarns(format string) bool {
	for _, prefix := range hVerboseWarnings {
		if strings.Contains(format, prefix) {
			return true
		}
	}
	return false
}
