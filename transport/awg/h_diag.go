package awg

import (
	"bufio"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Snapshot is a device's state for a log line, without its keys: what a failed URL test of an
// AmneziaWG endpoint is reported with, to tell a peer that never answered from a tunnel that came
// up and then failed.
type Snapshot struct {
	Up          bool      // the device was started
	Handshake   time.Time // the latest handshake; zero for none
	RxBytes     uint64    // the tunnel's, as the device counts them
	TxBytes     uint64
	Endpoint    string // the peer's address the device sends to; "" when the device has none
	Client      bool   // the bind is the client one, so the fields below are known
	WireTx      uint64 // on the network, framing and junk packets included, see hWire
	WireRx      uint64
	FailedTx    uint64 // bytes of the sends that failed
	FailedSends uint64
	Opens       int  // of the bind; each after the first is a path change
	Pending     bool // the peer is given by a domain not resolved yet
}

// Snapshot reads the device's state. The UAPI dump is read for the handshake, the byte counts and
// the endpoint only: its keys are never kept.
func (d *Device) Snapshot() Snapshot {
	var s Snapshot
	if state, err := d.IpcGet(); err == nil {
		s.Up = true
		s.Handshake, s.RxBytes, s.TxBytes, s.Endpoint = parsePeerState(state)
	}
	if bind, isBind := d.bind.(*bind_adapter); isBind {
		s.Client = true
		s.WireTx, s.WireRx = bind.wire.tx.Load(), bind.wire.rx.Load()
		s.FailedTx, s.FailedSends = bind.failedTx.Load(), bind.wire.failures.Load()
		bind.mutex.Lock()
		s.Opens, s.Pending = bind.opens, bind.pending
		bind.mutex.Unlock()
	}
	return s
}

func (s Snapshot) String() string {
	if !s.Up {
		return "device not up"
	}
	var b strings.Builder
	if s.Handshake.IsZero() {
		b.WriteString("handshake never")
	} else {
		fmt.Fprint(&b, "handshake ", time.Since(s.Handshake).Round(time.Second), " ago")
	}
	fmt.Fprint(&b, ", tunnel rx=", formatBytes(s.RxBytes), " tx=", formatBytes(s.TxBytes))
	if s.Endpoint != "" {
		fmt.Fprint(&b, ", peer ", s.Endpoint)
	}
	if s.Client {
		fmt.Fprint(&b, ", wire rx=", formatBytes(s.WireRx), " tx=", formatBytes(s.WireTx))
		fmt.Fprint(&b, ", failed sends ", s.FailedSends, " (", formatBytes(s.FailedTx), "), bind opens ", s.Opens)
		if s.Pending {
			b.WriteString(", peer address not resolved yet")
		}
	}
	return b.String()
}

// parsePeerState reads the handshake, the byte counts and the endpoint of a UAPI dump, of the
// peers together; nothing else of it.
func parsePeerState(state string) (handshake time.Time, rx, tx uint64, endpoint string) {
	var seconds int64
	scanner := bufio.NewScanner(strings.NewReader(state))
	for scanner.Scan() {
		key, value, _ := strings.Cut(scanner.Text(), "=")
		switch key {
		case "last_handshake_time_sec":
			seconds, _ = strconv.ParseInt(value, 10, 64)
		case "last_handshake_time_nsec":
			nanoseconds, _ := strconv.ParseInt(value, 10, 64)
			if at := time.Unix(seconds, nanoseconds); (seconds > 0 || nanoseconds > 0) && at.After(handshake) {
				handshake = at
			}
		case "rx_bytes":
			n, _ := strconv.ParseUint(value, 10, 64)
			rx += n
		case "tx_bytes":
			n, _ := strconv.ParseUint(value, 10, 64)
			tx += n
		case "endpoint":
			if endpoint == "" {
				endpoint = value
			}
		}
	}
	return
}

// formatBytes is a byte count for a log line: 512B, 1.2KB, 3.4MB.
func formatBytes(n uint64) string {
	switch {
	case n < 1<<10:
		return fmt.Sprint(n, "B")
	case n < 1<<20:
		return strconv.FormatFloat(float64(n)/(1<<10), 'f', 1, 64) + "KB"
	case n < 1<<30:
		return strconv.FormatFloat(float64(n)/(1<<20), 'f', 1, 64) + "MB"
	default:
		return strconv.FormatFloat(float64(n)/(1<<30), 'f', 2, 64) + "GB"
	}
}
