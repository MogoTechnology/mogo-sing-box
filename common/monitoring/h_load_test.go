package monitoring

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/htest"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common"
	"github.com/sagernet/sing/common/json/badoption"
	"github.com/stretchr/testify/require"
)

// hLogBuffer collects the lines of a logger for a test.
type hLogBuffer struct {
	access sync.Mutex
	text   strings.Builder
}

func (b *hLogBuffer) Write(p []byte) (int, error) {
	b.access.Lock()
	defer b.access.Unlock()
	return b.text.Write(p)
}

func (b *hLogBuffer) lines(part string) []string {
	b.access.Lock()
	defer b.access.Unlock()
	var lines []string
	for _, line := range strings.Split(b.text.String(), "\n") {
		if strings.Contains(line, part) {
			lines = append(lines, line)
		}
	}
	return lines
}

func hCaptureLogger(t *testing.T) (log.ContextLogger, *hLogBuffer) {
	buffer := &hLogBuffer{}
	factory := log.NewDefaultFactory(context.Background(), log.Formatter{BaseTime: time.Now(), DisableColors: true, DisableTimestamp: true}, buffer, "", nil, false)
	require.NoError(t, factory.Start())
	t.Cleanup(func() { factory.Close() })
	return factory.NewLogger("monitoring"), buffer
}

// hDiagnosedOutbound is an outbound that tells its state and counts its wire bytes, as an
// AmneziaWG endpoint does.
type hDiagnosedOutbound struct {
	fakeOutbound
	state  string
	access sync.Mutex
	tx, rx uint64
}

func (o *hDiagnosedOutbound) Diagnose() string { return o.state }

func (o *hDiagnosedOutbound) WireBytes() (uint64, uint64, bool) {
	o.access.Lock()
	defer o.access.Unlock()
	return o.tx, o.rx, true
}

func (o *hDiagnosedOutbound) addWire(tx, rx uint64) {
	o.access.Lock()
	defer o.access.Unlock()
	o.tx += tx
	o.rx += rx
}

func hLoadMonitor(t *testing.T, outbounds ...adapter.Outbound) (*OutboundMonitoring, *hLogBuffer) {
	m := newTestMonitor(t, nil, option.MonitoringOptions{
		URLs:           []string{"http://127.0.0.1:1/unused"},
		Workers:        2,
		URLTestTimeout: badoption.Duration(2 * time.Second),
	}, outbounds...)
	logger, buffer := hCaptureLogger(t)
	m.logger = logger
	require.NoError(t, htest.Start(m, adapter.StartStateInitialize))
	return m, buffer
}

// Two tests that run together are one batch: each result line has its time and bytes, and one
// MONITORING load line sums them up, as info since both worked. The sampler stops with the batch.
func TestH_MonitoringLoadBatch(t *testing.T) {
	link, addr := noContentServer(t)
	var started sync.WaitGroup
	started.Add(2)
	first := &hDiagnosedOutbound{fakeOutbound: fakeOutbound{tag: "first"}}
	second := &hDiagnosedOutbound{fakeOutbound: fakeOutbound{tag: "second"}}
	for _, out := range []*hDiagnosedOutbound{first, second} {
		out.dial = dialTo(addr, func(context.Context) error {
			out.addWire(300, 200) // the tunnel's bytes during the test
			started.Done()        // both tests are under way before either goes on
			started.Wait()
			return nil
		})
	}
	m, buffer := hLoadMonitor(t, first, second)
	m.urls = []string{link}
	first.addWire(100, 50) // before the test: not the test's
	var tests sync.WaitGroup
	for _, out := range []*hDiagnosedOutbound{first, second} {
		tests.Add(1)
		go func() {
			defer tests.Done()
			_, err := m.tester(context.Background(), out.tag, nil, false, false)
			require.NoError(t, err)
		}()
	}
	tests.Wait()

	results := buffer.lines("MONITORING result ")
	require.Len(t, results, 2)
	for _, line := range results {
		require.Contains(t, line, "| took ")
		require.NotContains(t, line, "payload tx=0B", "the test's own connection is counted")
		require.Contains(t, line, "wire tx=300B rx=200B", "the bytes before the test are left out")
	}
	loads := buffer.lines("MONITORING load: ")
	require.Len(t, loads, 1)
	require.Contains(t, loads[0], "INFO")
	require.Contains(t, loads[0], "2 tests (2 ok, 0 failed)")
	require.Contains(t, loads[0], "concurrency peak 2")
	require.Contains(t, loads[0], "wire tx=600B rx=400B")
	require.Contains(t, loads[0], "goroutines ")
	m.load.access.Lock()
	require.Nil(t, m.load.batch)
	require.Zero(t, m.load.running)
	m.load.access.Unlock()
}

// A failed test has the outbound's state on its result line, and its batch is a warning: the
// default level shows what the tunnel and the device were like when it timed out.
func TestH_MonitoringLoadFailedTest(t *testing.T) {
	silent := &hDiagnosedOutbound{fakeOutbound: fakeOutbound{tag: "silent"}, state: "handshake never, wire rx=0B"}
	m, buffer := hLoadMonitor(t, silent)
	_, err := m.tester(context.Background(), "silent", nil, false, false)
	require.Error(t, err)

	results := buffer.lines("MONITORING result silent: failed")
	require.Len(t, results, 1)
	require.Contains(t, results[0], "WARN")
	require.Contains(t, results[0], "dial after ")
	require.Contains(t, results[0], "| took ")
	require.Contains(t, results[0], "; state: handshake never, wire rx=0B")
	loads := buffer.lines("MONITORING load: ")
	require.Len(t, loads, 1)
	require.Contains(t, loads[0], "WARN")
	require.Contains(t, loads[0], "1 tests (0 ok, 1 failed)")
}

// The wire bytes of an outbound a group selects are the user's traffic too: the test marks them
// shared, and the batch leaves them out.
func TestH_MonitoringLoadSharedOutbound(t *testing.T) {
	link, addr := noContentServer(t)
	used := &hDiagnosedOutbound{fakeOutbound: fakeOutbound{tag: "used", dial: dialTo(addr, nil)}}
	grp := &fakeGroup{fakeOutbound: fakeOutbound{tag: "grp"}, all: []string{"used"}, selected: used}
	m, buffer := hLoadMonitor(t, used, grp)
	m.urls = []string{link}
	used.addWire(10, 10)
	_, err := m.tester(context.Background(), "used", nil, false, false)
	require.NoError(t, err)
	require.Contains(t, buffer.lines("MONITORING result used")[0], "(shared)")
	load := buffer.lines("MONITORING load: ")[0]
	require.Contains(t, load, "wire tx=0B rx=0B (1 shared tests left out)")
}

// The counting outbound is the outbound to what the URL test asks of it.
func TestH_MonitoringLoadCountingOutboundUnwraps(t *testing.T) {
	out := &hMultiplexOutbound{fakeOutbound: fakeOutbound{tag: "mux"}}
	probe := &loadProbe{out: out}
	counted := probe.outbound()
	multiplex, ok := common.Cast[adapter.OutboundWithMultiplex](counted)
	require.True(t, ok)
	require.True(t, multiplex.MultiplexEnabled())
	require.Equal(t, "mux", counted.Tag())

	group := &fakeGroup{fakeOutbound: fakeOutbound{tag: "grp"}}
	require.Same(t, adapter.Outbound(group), (&loadProbe{out: group}).outbound(), "a group is left as it is")
}

type hMultiplexOutbound struct{ fakeOutbound }

func (o *hMultiplexOutbound) MultiplexEnabled() bool { return true }

// A test asked for says how long it waited in the queue, and the time it has.
func TestH_MonitoringTestKindSaysQueueAndTimeout(t *testing.T) {
	m, _ := hLoadMonitor(t, &fakeOutbound{tag: "a"})
	task := &testTask{outboundTag: "a"}
	task.markQueued()
	queued := task.queuedAt
	task.markQueued()
	require.Equal(t, queued, task.queuedAt, "queued again, it keeps its first time")
	kind := m.testKind(task, 0, false)
	require.Contains(t, kind, "regular, before: untested, queued ")
	require.Contains(t, kind, "timeout 2s")
	task.staged = true
	require.NotContains(t, m.testKind(task, 0, false), "timeout")
}
