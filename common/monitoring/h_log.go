package monitoring

import (
	"fmt"
	"time"
)

// Worked reports a URL test result that worked: measured, in this run, and not a timeout. The
// groups and monitoring agree on it through here.
func Worked(delay uint16, fromCache bool) bool {
	return !fromCache && delay != 0 && delay < TimeoutDelay
}

// DelayString is a result for the MONITORING and LOWEST logs: "17 ms", "cached 17 ms", "failed",
// "untested".
func DelayString(delay uint16, fromCache bool) string {
	switch {
	case delay == 0:
		return "untested"
	case delay >= TimeoutDelay:
		return "failed"
	case fromCache:
		return fmt.Sprint("cached ", delay, " ms")
	default:
		return fmt.Sprint(delay, " ms")
	}
}

// testKind says, for the MONITORING log, how a test runs and what was known of the outbound
// before it: how long it waited in the queue, and the time it has (a staged test logs its
// stages).
func (m *OutboundMonitoring) testKind(task *testTask, delay uint16, fromCache bool) string {
	kind := "regular"
	if task.staged {
		kind = "staged"
	}
	plan := ""
	if !task.queuedAt.IsZero() {
		plan = fmt.Sprint(", queued ", time.Since(task.queuedAt).Round(time.Millisecond))
	}
	if !task.staged {
		factor := time.Duration(1)
		if state, ok := m.reg().outbounds[task.outboundTag]; ok {
			factor = m.timeoutFactor(state.outbound)
		}
		plan += fmt.Sprint(", timeout ", factor*m.urlTestTimeout)
	}
	return fmt.Sprint(" (", kind, ", before: ", DelayString(delay, fromCache), plan, ")")
}

// markQueued notes when the task was first queued: a test waiting behind others is slow before
// it starts. A task queued again (not ready, a reset) keeps its first time.
func (task *testTask) markQueued() {
	if task.queuedAt.IsZero() {
		task.queuedAt = time.Now()
	}
}
