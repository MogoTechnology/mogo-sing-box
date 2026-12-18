package monitoring

import (
	"context"
	"fmt"
	"net"
	"runtime"
	"runtime/metrics"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sagernet/sing-box/adapter"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing/common/bufio"
	"github.com/sagernet/sing/common/memory"
	M "github.com/sagernet/sing/common/metadata"
)

// What URL tests cost: each test's time and bytes go on its MONITORING result line, and a batch
// of tests (from the first test that starts while none runs to the last one's end) is summed up
// in one MONITORING load line: the memory, goroutines, CPU and bytes of the batch. A test that
// timed out on a phone is then told apart from a network extension short of memory or a CPU
// that was busy, and the data a test costs the user is known. Nothing runs between batches.

// loadSampleEvery is how often a batch samples the memory, for its peak, while it lasts.
const loadSampleEvery = time.Second

// loadLowMemory is the memory left below which a batch is a warning: an iOS network extension
// near its limit, where the system ends it.
const loadLowMemory = 32 << 20

// loadMeter tracks the batches of URL tests. Its zero value is ready.
type loadMeter struct {
	access  sync.Mutex
	running int
	batch   *loadBatch
}

type loadBatch struct {
	begun       time.Time
	tests       int
	failed      int
	runningPeak int
	memStart    uint64
	memPeak     uint64
	memKnown    bool
	availMin    uint64
	availKnown  bool
	goStart     int
	goPeak      int
	cpuStart    time.Duration
	cpuKnown    bool
	awgPeak     int
	wireTx      uint64
	wireRx      uint64
	payloadTx   uint64
	payloadRx   uint64
	shared      int // tests whose wire bytes were left out: the outbound carried other traffic
	stopSampler chan struct{}
}

// loadProbe is one URL test, from loadBegin to its end.
type loadProbe struct {
	m         *OutboundMonitoring
	begun     time.Time
	out       adapter.Outbound
	shared    bool
	wireTx    uint64
	wireRx    uint64
	wireStart bool // the wire counts at the start are known: the outbound was loaded then
	payloadTx atomic.Int64
	payloadRx atomic.Int64
	ended     bool
}

// loadBegin starts the accounting of a test of out, and a batch when no test runs.
func (m *OutboundMonitoring) loadBegin(out adapter.Outbound) *loadProbe {
	probe := &loadProbe{m: m, begun: time.Now(), out: out, shared: m.carriesTraffic(out.Tag())}
	if diagnostics, isDiagnostics := out.(adapter.OutboundDiagnostics); isDiagnostics {
		probe.wireTx, probe.wireRx, probe.wireStart = diagnostics.WireBytes()
	}
	meter := &m.load
	meter.access.Lock()
	defer meter.access.Unlock()
	meter.running++
	if meter.batch == nil {
		meter.batch = m.newLoadBatch()
	}
	meter.batch.runningPeak = max(meter.batch.runningPeak, meter.running)
	return probe
}

// outbound is the outbound to test through: out, with the bytes of its connections counted. A
// group is left as it is, since monitoring asks it what it is.
func (p *loadProbe) outbound() adapter.Outbound {
	if _, isGroup := p.out.(adapter.OutboundGroup); isGroup {
		return p.out
	}
	return &loadCountingOutbound{Outbound: p.out, probe: p}
}

// end closes the test's accounting, and the batch when it was the last test running. It is what
// goes on the test's result line: " | took 1.42s, payload tx=1.2KB rx=5.6KB, wire tx=…".
func (p *loadProbe) end(failed bool) string {
	if p.ended {
		return ""
	}
	p.ended = true
	took := time.Since(p.begun)
	payloadTx, payloadRx := uint64(p.payloadTx.Load()), uint64(p.payloadRx.Load())
	var (
		wireTx, wireRx uint64
		wireKnown      bool
	)
	if diagnostics, isDiagnostics := p.out.(adapter.OutboundDiagnostics); isDiagnostics {
		if tx, rx, ok := diagnostics.WireBytes(); ok {
			if !p.wireStart { // loaded by the test: all of its bytes are the test's
				p.wireTx, p.wireRx = 0, 0
			}
			if tx >= p.wireTx && rx >= p.wireRx { // else another instance since the start
				wireTx, wireRx, wireKnown = tx-p.wireTx, rx-p.wireRx, true
			}
		}
	}

	var b strings.Builder
	fmt.Fprint(&b, " | took ", took.Round(10*time.Millisecond), ", payload tx=", formatBytes(payloadTx), " rx=", formatBytes(payloadRx))
	if wireKnown {
		fmt.Fprint(&b, ", wire tx=", formatBytes(wireTx), " rx=", formatBytes(wireRx))
		if p.shared {
			b.WriteString(" (shared)")
		}
	}

	meter := &p.m.load
	meter.access.Lock()
	batch := meter.batch
	if batch != nil {
		batch.tests++
		if failed {
			batch.failed++
		}
		batch.payloadTx += payloadTx
		batch.payloadRx += payloadRx
		if wireKnown && !p.shared {
			batch.wireTx += wireTx
			batch.wireRx += wireRx
		} else if wireKnown {
			batch.shared++
		}
	}
	meter.running--
	var done *loadBatch
	if meter.running <= 0 {
		meter.running = 0
		done, meter.batch = batch, nil
	}
	meter.access.Unlock()
	if batch != nil {
		p.m.sampleLoad(batch) // a test's end is a sample point
	}
	if done != nil {
		close(done.stopSampler)
		p.m.logLoad(done)
	}
	return b.String()
}

// newLoadBatch starts a batch, with its sampler; m.load.access is held.
func (m *OutboundMonitoring) newLoadBatch() *loadBatch {
	batch := &loadBatch{begun: time.Now(), stopSampler: make(chan struct{})}
	batch.memStart, batch.memKnown = readMemory()
	batch.memPeak = batch.memStart
	batch.availMin, batch.availKnown = readAvailable()
	batch.goStart = runtime.NumGoroutine()
	batch.goPeak = batch.goStart
	batch.cpuStart, batch.cpuKnown = processCPU()
	batch.awgPeak = m.loadedAwg()
	go m.runLoadSampler(batch)
	return batch
}

func (m *OutboundMonitoring) runLoadSampler(batch *loadBatch) {
	ticker := time.NewTicker(loadSampleEvery)
	defer ticker.Stop()
	done := m.ctx
	if done == nil {
		done = context.Background()
	}
	for {
		select {
		case <-batch.stopSampler:
			return
		case <-done.Done():
			return
		case <-ticker.C:
			m.sampleLoad(batch)
		}
	}
}

// sampleLoad takes the batch's peaks: memory, memory left, goroutines and AmneziaWG tunnels.
func (m *OutboundMonitoring) sampleLoad(batch *loadBatch) {
	mem, memKnown := readMemory()
	avail, availKnown := readAvailable()
	goroutines := runtime.NumGoroutine()
	awg := m.loadedAwg()
	m.load.access.Lock()
	defer m.load.access.Unlock()
	if memKnown {
		batch.memPeak = max(batch.memPeak, mem)
	}
	if availKnown {
		if !batch.availKnown || avail < batch.availMin {
			batch.availMin = avail
		}
		batch.availKnown = true
	}
	batch.goPeak = max(batch.goPeak, goroutines)
	batch.awgPeak = max(batch.awgPeak, awg)
}

// logLoad writes the batch's MONITORING load line: a warning when a test of it failed or the
// memory left ran low, since a timeout may have come from that; info otherwise.
func (m *OutboundMonitoring) logLoad(ended *loadBatch) {
	m.load.access.Lock()
	batch := *ended // its sampler may take one more sample meanwhile
	m.load.access.Unlock()
	took := time.Since(batch.begun)
	mem, memKnown := readMemory()
	var b strings.Builder
	fmt.Fprint(&b, "MONITORING load: ", batch.tests, " tests (", batch.tests-batch.failed, " ok, ", batch.failed, " failed) in ", took.Round(10*time.Millisecond), ", concurrency peak ", batch.runningPeak)
	if batch.memKnown && memKnown {
		fmt.Fprint(&b, "; mem ", formatBytes(batch.memStart), " -> ", formatBytes(mem), ", peak ", formatBytes(max(batch.memPeak, mem)))
	}
	if batch.availKnown {
		fmt.Fprint(&b, ", available ", formatBytes(batch.availMin))
	}
	if heap, ok := readHeap(); ok {
		fmt.Fprint(&b, "; go heap ", formatBytes(heap))
	}
	goroutines := runtime.NumGoroutine()
	fmt.Fprint(&b, "; goroutines ", batch.goStart, " -> ", goroutines, ", peak ", max(batch.goPeak, goroutines))
	fmt.Fprint(&b, "; awg loaded peak ", batch.awgPeak)
	if cpu, ok := processCPU(); ok && batch.cpuKnown && took > 0 {
		used := cpu - batch.cpuStart
		fmt.Fprint(&b, "; cpu ", used.Round(10*time.Millisecond), " in ", took.Round(10*time.Millisecond), " (", int(100*used.Seconds()/took.Seconds()), "% of one core, ", runtime.NumCPU(), " cores)")
	}
	fmt.Fprint(&b, "; wire tx=", formatBytes(batch.wireTx), " rx=", formatBytes(batch.wireRx))
	if batch.shared > 0 {
		fmt.Fprint(&b, " (", batch.shared, " shared tests left out)")
	}
	fmt.Fprint(&b, ", payload tx=", formatBytes(batch.payloadTx), " rx=", formatBytes(batch.payloadRx))
	if batch.failed > 0 || (batch.availKnown && batch.availMin < loadLowMemory) {
		m.logger.Warn(b.String())
	} else {
		m.logger.Info(b.String())
	}
}

// carriesTraffic reports whether a group's selection leads to tag: its wire bytes during a test
// are the user's traffic as well as the test's.
func (m *OutboundMonitoring) carriesTraffic(tag string) bool {
	reg := m.reg()
	if reg == nil {
		return false
	}
	for groupTag := range reg.groups {
		if m.selectedOf(groupTag) == tag {
			return true
		}
	}
	return false
}

// loadedAwg counts the AmneziaWG endpoints that have a tunnel now: a lazy one only when loaded.
func (m *OutboundMonitoring) loadedAwg() int {
	reg := m.reg()
	if reg == nil {
		return 0
	}
	count := 0
	for _, state := range reg.outbounds {
		if state.outbound == nil || state.outbound.Type() != C.TypeAwg {
			continue
		}
		if lazy, isLazy := state.outbound.(adapter.LazyOutbound); isLazy && !lazy.Loaded() {
			continue
		}
		count++
	}
	return count
}

// diagnosis is what goes on the result line of a failed test of out, when it can tell its state
// (an AmneziaWG endpoint): "; state: handshake never, tunnel rx=0B tx=1.2KB, ...".
func (m *OutboundMonitoring) diagnosis(out adapter.Outbound) string {
	diagnostics, isDiagnostics := out.(adapter.OutboundDiagnostics)
	if !isDiagnostics {
		return ""
	}
	if state := diagnostics.Diagnose(); state != "" {
		return "; state: " + state
	}
	return ""
}

// loadCountingOutbound is an outbound whose TCP connections count their bytes for a probe. Its
// Upstream is the outbound, so what the URL test asks of it (multiplex) is still found.
type loadCountingOutbound struct {
	adapter.Outbound
	probe *loadProbe
}

func (o *loadCountingOutbound) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	conn, err := o.Outbound.DialContext(ctx, network, destination)
	if err != nil {
		return nil, err
	}
	return bufio.NewInt64CounterConn(conn, []*atomic.Int64{&o.probe.payloadRx}, []*atomic.Int64{&o.probe.payloadTx}), nil
}

func (o *loadCountingOutbound) Upstream() any {
	return o.Outbound
}

func readMemory() (uint64, bool) {
	if !memory.TotalAvailable() {
		return 0, false
	}
	total := memory.Total()
	return total, total > 0
}

func readAvailable() (uint64, bool) {
	if !memory.AvailableAvailable() {
		return 0, false
	}
	return memory.Available(), true
}

// readHeap is the bytes of live and not yet swept heap objects, read without stopping the world
// as runtime.ReadMemStats does.
func readHeap() (uint64, bool) {
	sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(sample)
	if sample[0].Value.Kind() != metrics.KindUint64 {
		return 0, false
	}
	return sample[0].Value.Uint64(), true
}

// formatBytes is a byte count for a log line: 512B, 1.2KB, 3.4MB.
func formatBytes(n uint64) string {
	switch {
	case n < 1<<10:
		return strconv.FormatUint(n, 10) + "B"
	case n < 1<<20:
		return strconv.FormatFloat(float64(n)/(1<<10), 'f', 1, 64) + "KB"
	case n < 1<<30:
		return strconv.FormatFloat(float64(n)/(1<<20), 'f', 1, 64) + "MB"
	default:
		return strconv.FormatFloat(float64(n)/(1<<30), 'f', 2, 64) + "GB"
	}
}
