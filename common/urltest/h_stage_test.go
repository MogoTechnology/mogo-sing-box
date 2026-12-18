package urltest

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	M "github.com/sagernet/sing/common/metadata"
	"github.com/stretchr/testify/require"
)

// hStageDialer dials with dial: a failure, a connection whose peer never answers, ...
type hStageDialer struct {
	dial func(ctx context.Context) (net.Conn, error)
}

func (d *hStageDialer) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	return d.dial(ctx)
}

func (d *hStageDialer) ListenPacket(ctx context.Context, destination M.Socksaddr) (net.PacketConn, error) {
	return nil, net.ErrClosed
}

func hRequireStage(t *testing.T, err error, stage string) *StageError {
	t.Helper()
	var stageErr *StageError
	require.ErrorAs(t, err, &stageErr)
	require.Equal(t, stage, stageErr.Stage)
	require.Contains(t, err.Error(), stage+" after ")
	return stageErr
}

// A failed test names the stage it stopped at, and the error of the stage is still found in it.
func TestH_URLTestStageOfDial(t *testing.T) {
	refused := errors.New("refused")
	_, err := URLTest(context.Background(), "http://probe.example/generate_204", &hStageDialer{dial: func(context.Context) (net.Conn, error) {
		return nil, refused
	}})
	hRequireStage(t, err, StageDial)
	require.ErrorIs(t, err, refused)
}

// A tunnel that connects and never answers times out in the first request: the stage a tunnel's
// own handshake belongs to.
func TestH_URLTestStageOfFirstRequest(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, err := URLTest(ctx, "http://probe.example/generate_204", &hStageDialer{dial: func(context.Context) (net.Conn, error) {
		local, remote := net.Pipe()
		t.Cleanup(func() { remote.Close() })
		return local, nil // nothing reads from remote
	}})
	stageErr := hRequireStage(t, err, StageFirstRequest)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.GreaterOrEqual(t, stageErr.After, 150*time.Millisecond)
}

// With unified delay, a second request that does not answer is told apart from the first.
func TestH_URLTestStageOfSecondRequest(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) > 1 {
			<-r.Context().Done()
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	_, err := URLTest(ContextWithIsUnifiedDelay(ctx), "http://probe.example/generate_204", &loopbackDialer{addr: server.Listener.Addr().String()})
	hRequireStage(t, err, StageSecondRequest)
	require.ErrorIs(t, err, context.DeadlineExceeded)
}
