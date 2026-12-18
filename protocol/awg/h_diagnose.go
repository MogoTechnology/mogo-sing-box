package awg

import (
	"fmt"
	"net"
	"time"

	"github.com/sagernet/sing-box/log"
	E "github.com/sagernet/sing/common/exceptions"
	M "github.com/sagernet/sing/common/metadata"
)

// Diagnose describes the endpoint's tunnel for the log of a failed URL test: the handshake, the
// bytes in and out, the peer and the bind, without keys (see adapter.OutboundDiagnostics). WireBytes
// comes with the embedded device.
func (w *Endpoint) Diagnose() string {
	if w.Device == nil {
		return "no device"
	}
	return fmt.Sprint(w.Device.Snapshot(), ", ready check done ", w.started)
}

// logReadyCheck ends the ready check: how long it took, and the tunnel as it is then. Monitoring
// skips the endpoint's tests until then, so a test asked for in these seconds waits for it.
func (w *Endpoint) logReadyCheck(begun time.Time) {
	if w.Device == nil {
		return
	}
	log.URLTestLogger(w.logger).Info("AWG ready check done after ", time.Since(begun).Round(time.Millisecond), " (under load: ", w.deviceReady(), "): ", w.Device.Snapshot())
}

// resolveError is the error of the DNS lookup of a destination inside the tunnel.
func resolveError(destination M.Socksaddr, err error) error {
	return E.Cause(err, "resolve ", destination.Fqdn, " in tunnel")
}

// dialError is the error of a dial through the tunnel, nil when err is: a URL test that failed
// tells the lookup apart from the dial.
func dialError(destination M.Socksaddr, conn net.Conn, err error) (net.Conn, error) {
	if err != nil {
		return nil, E.Cause(err, "dial ", destination, " through tunnel")
	}
	return conn, nil
}
