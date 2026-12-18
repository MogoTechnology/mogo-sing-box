package awg

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sagernet/sing-box/log"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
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

func (b *hLogBuffer) String() string {
	b.access.Lock()
	defer b.access.Unlock()
	return b.text.String()
}

func hCaptureLogger(t *testing.T) (log.ContextLogger, *hLogBuffer) {
	buffer := &hLogBuffer{}
	factory := log.NewDefaultFactory(context.Background(), log.Formatter{BaseTime: time.Now(), DisableColors: true, DisableTimestamp: true}, buffer, "", nil, false)
	require.NoError(t, factory.Start())
	t.Cleanup(func() { factory.Close() })
	return factory.NewLogger("awg"), buffer
}

func hLines(text, part string) []string {
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, part) {
			lines = append(lines, line)
		}
	}
	return lines
}

// A tunnel that works counts its bytes on the network, more than the device counts for the
// tunnel (the framing), and its snapshot shows the handshake.
func TestH_DeviceSnapshotOfWorkingTunnel(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	serverAddress := netip.MustParsePrefix("10.77.0.1/32")
	server, client := hStartPathPair(t, ctx, serverAddress, func(serverPort uint16) netip.AddrPort {
		return netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), serverPort)
	}, DeviceOpts{MTU: 1408})
	listener, err := server.tun.(*networkTun).conn.ListenTCPAddrPort(netip.AddrPortFrom(serverAddress.Addr(), 8080))
	require.NoError(t, err)
	defer listener.Close()
	go func() {
		for {
			c, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			c.Close()
		}
	}()
	require.Eventually(t, func() bool {
		dialCtx, dialCancel := context.WithTimeout(ctx, time.Second)
		defer dialCancel()
		conn, err := client.DialContext(dialCtx, N.NetworkTCP, M.SocksaddrFrom(serverAddress.Addr(), 8080))
		if err == nil {
			conn.Close()
		}
		return err == nil
	}, 15*time.Second, 100*time.Millisecond)

	snapshot := client.Snapshot()
	require.True(t, snapshot.Up)
	require.True(t, snapshot.Client)
	require.False(t, snapshot.Handshake.IsZero())
	require.NotZero(t, snapshot.RxBytes)
	require.GreaterOrEqual(t, snapshot.WireTx, snapshot.TxBytes, "the wire carries the tunnel's packets and more")
	require.GreaterOrEqual(t, snapshot.WireRx, snapshot.RxBytes)
	tx, rx, ok := client.WireBytes()
	require.True(t, ok)
	require.GreaterOrEqual(t, tx, snapshot.WireTx)
	require.GreaterOrEqual(t, rx, snapshot.WireRx)

	text := snapshot.String()
	require.Contains(t, text, " ago")
	require.NotContains(t, text, "key")
}

// A peer that never answers: the client sends, receives nothing, and has no handshake; the
// snapshot says so.
func TestH_DeviceSnapshotOfSilentPeer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	serverAddress := netip.MustParsePrefix("10.77.0.1/32")
	dead := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), hFreeUDPPort(t))
	_, client := hStartPathPair(t, ctx, serverAddress, func(uint16) netip.AddrPort { return dead }, DeviceOpts{MTU: 1408})
	go func() {
		dialCtx, dialCancel := context.WithTimeout(ctx, 2*time.Second)
		defer dialCancel()
		if conn, err := client.DialContext(dialCtx, N.NetworkTCP, M.SocksaddrFrom(serverAddress.Addr(), 8080)); err == nil {
			conn.Close()
		}
	}()
	require.Eventually(t, func() bool { return client.Snapshot().WireTx > 0 }, 10*time.Second, 50*time.Millisecond)
	snapshot := client.Snapshot()
	require.True(t, snapshot.Handshake.IsZero())
	require.Zero(t, snapshot.WireRx)
	require.Zero(t, snapshot.RxBytes)
	require.Contains(t, snapshot.String(), "handshake never")
	require.Contains(t, snapshot.String(), "wire rx=0B")
}

// The UAPI dump is read for the handshake, the bytes and the endpoint only.
func TestH_ParsePeerState(t *testing.T) {
	handshake, rx, tx, endpoint := parsePeerState("private_key=abcd\npublic_key=ef01\nendpoint=192.0.2.1:51820\n" +
		"last_handshake_time_sec=1700000000\nlast_handshake_time_nsec=5\nrx_bytes=100\ntx_bytes=250\n")
	require.Equal(t, time.Unix(1700000000, 5), handshake)
	require.Equal(t, uint64(100), rx)
	require.Equal(t, uint64(250), tx)
	require.Equal(t, "192.0.2.1:51820", endpoint)

	handshake, _, _, _ = parsePeerState("last_handshake_time_sec=0\nlast_handshake_time_nsec=0\n")
	require.True(t, handshake.IsZero())
	require.Equal(t, "device not up", Snapshot{}.String())
}

// A failed send is a warning: the first at once, then one a minute at most, with the count.
func TestH_WireSendFailureWarnsOnce(t *testing.T) {
	logger, buffer := hCaptureLogger(t)
	var wire hWire
	for range 5 {
		wire.failed(logger, errors.New("network is unreachable"))
	}
	require.Equal(t, uint64(5), wire.failures.Load())
	warnings := hLines(buffer.String(), "AWG send failed")
	require.Len(t, warnings, 1)
	require.Contains(t, warnings[0], "WARN")
	require.Contains(t, warnings[0], "network is unreachable")

	wire.warnedAt.Store(time.Now().Add(-2 * hSendWarnEvery).UnixNano())
	wire.failed(logger, errors.New("network is unreachable"))
	warnings = hLines(buffer.String(), "AWG send failed")
	require.Len(t, warnings, 2)
	require.Contains(t, warnings[1], "6 failed sends so far")

	wire.sent([][]byte{make([]byte, 10), make([]byte, 5)})
	require.Equal(t, uint64(15), wire.tx.Load())
}

// The verbose lines of a failed handshake are warnings, a few at most; the rest stay debug.
func TestH_VerboseWarnsFailedHandshakes(t *testing.T) {
	log.URLTestDebugEnabled = false // the levels of a release build, see TestH_VerbosePromotesURLTestLines
	t.Cleanup(func() { log.URLTestDebugEnabled = true })
	logger, buffer := hCaptureLogger(t)
	verbose := newHVerbose(logger)
	verbose.log("%v - Sending handshake initiation", "peer(abcd)")
	for range 3 {
		verbose.log("%s - Handshake did not complete after %d seconds, retrying (try %d)", "peer(abcd)", 5, 2)
	}
	text := buffer.String()
	require.Len(t, hLines(text, "WARN"), 1)
	require.Len(t, hLines(text, "handshake did not complete"), 3, "the others are debug lines")
	require.Contains(t, hLines(text, "WARN")[0], "handshake did not complete after 5 seconds")
	require.NotContains(t, hLines(text, "sending handshake initiation")[0], "WARN")

	verbose.warnedAt.Store(time.Now().Add(-2 * hVerboseWarnEvery).UnixNano())
	verbose.log("%s - Handshake did not complete after %d attempts, giving up", "peer(abcd)", 20)
	warnings := hLines(buffer.String(), "WARN")
	require.Len(t, warnings, 2)
	require.Contains(t, warnings[1], "(2 more since the last warning)")
}

// A debug build promotes the verbose lines a URL test waits on (log/h_urltest_debug.go): the
// handshakes are errors with the mark and their level, the routines and UAPI lines stay debug.
func TestH_VerbosePromotesURLTestLines(t *testing.T) {
	logger, buffer := hCaptureLogger(t)
	verbose := newHVerbose(logger)
	verbose.log("Routine: decryption worker %d - started", 1)
	verbose.log("UAPI: Updating junk count")
	verbose.log("%v - Sending handshake initiation", "peer(abcd)")
	verbose.log("%s - Handshake did not complete after %d seconds, retrying (try %d)", "peer(abcd)", 5, 2)

	text := buffer.String()
	sent := hLines(text, "sending handshake initiation")
	require.Len(t, sent, 1)
	require.Contains(t, sent[0], "ERROR")
	require.Contains(t, sent[0], log.URLTestDebugMark+"[debug]")
	failed := hLines(text, "handshake did not complete")
	require.Len(t, failed, 1)
	require.Contains(t, failed[0], log.URLTestDebugMark+"[warn]")
	for _, quiet := range []string{"routine: decryption worker", "uapi: updating junk count"} {
		lines := hLines(text, quiet)
		require.Len(t, lines, 1)
		require.NotContains(t, lines[0], log.URLTestDebugMark)
		require.Contains(t, lines[0], "DEBUG")
	}
}
