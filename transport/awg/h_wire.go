package awg

import (
	"sync/atomic"
	"time"

	"github.com/sagernet/sing/common/logger"
)

// hSendWarnEvery is how often a bind warns of its failed sends: the first at once, then at most
// one in this time, with the count of them all. A send fails for each packet while the network
// is down, and a warning each would flood the log.
const hSendWarnEvery = time.Minute

// hWire counts the bytes a bind sends and receives on the network: AmneziaWG's own framing, its
// handshakes and junk packets included, which is what a URL test costs the user's data plan.
// The device's own counters (IpcGet) count only the packets of the tunnel.
type hWire struct {
	tx       atomic.Uint64
	rx       atomic.Uint64
	failures atomic.Uint64 // sends that failed
	warnedAt atomic.Int64  // UnixNano of the last warning of a failed send; 0 for none
}

func (w *hWire) sent(bufs [][]byte) {
	var n uint64
	for _, buf := range bufs {
		n += uint64(len(buf))
	}
	w.tx.Add(n)
}

// failed counts a failed send and warns of it: the first at once, then once in hSendWarnEvery.
func (w *hWire) failed(logger logger.ContextLogger, err error) {
	count := w.failures.Add(1)
	if logger == nil {
		return
	}
	now := time.Now().UnixNano()
	last := w.warnedAt.Load()
	if last != 0 && now-last < int64(hSendWarnEvery) {
		return
	}
	if w.warnedAt.CompareAndSwap(last, now) {
		logger.Warn("AWG send failed (", count, " failed sends so far): ", err)
	}
}

// WireBytes is what the device sent and received on the network, its bind's count; false for a
// device whose bind is not the client one (a server's).
func (d *Device) WireBytes() (tx, rx uint64, ok bool) {
	bind, isBind := d.bind.(*bind_adapter)
	if !isBind {
		return 0, 0, false
	}
	return bind.wire.tx.Load(), bind.wire.rx.Load(), true
}
