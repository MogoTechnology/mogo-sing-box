package daemon_test

import (
	"context"
	"testing"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/common/trafficcontrol"
	"github.com/sagernet/sing-box/daemon"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing/service"

	"github.com/stretchr/testify/require"
)

type platoTestHandler struct{ daemon.PlatformHandler }

func (platoTestHandler) WriteDebugMessage(string) {}

func TestPlato_InstanceHook(t *testing.T) {
	var started []context.Context
	closed := 0
	daemon.RegisterInstanceHook(func(ctx context.Context) func() {
		started = append(started, ctx)
		return func() {
			require.NoError(t, ctx.Err(), "called before the instance closes")
			closed++
		}
	})
	daemon.RegisterInstanceHook(func(context.Context) func() { return nil })

	ctx := include.Context(context.Background())
	s := daemon.NewStartedService(daemon.ServiceOptions{Context: ctx, Handler: platoTestHandler{}, LogMaxLines: 10})
	t.Cleanup(s.Close)
	const profile = `{"log":{"level":"panic"},"outbounds":[{"type":"direct","tag":"direct"}]}`

	require.Error(t, s.StartOrReloadService(ctx, `{"outbounds":[{"type":"no-such-type"}]}`, nil))
	require.Empty(t, started, "no hook for an instance that did not start")

	require.NoError(t, s.StartOrReloadService(ctx, profile, nil))
	require.Len(t, started, 1)
	require.NoError(t, started[0].Err())
	_, loaded := service.FromContext[adapter.OutboundManager](started[0]).Outbound("direct")
	require.True(t, loaded)
	require.NotNil(t, service.PtrFromContext[trafficcontrol.Manager](started[0]))
	require.NotNil(t, service.FromContext[log.Factory](started[0]))

	// a restart closes the first instance and starts another
	require.NoError(t, s.StartOrReloadService(ctx, profile, nil))
	require.Len(t, started, 2)
	require.Equal(t, 1, closed)
	require.Error(t, started[0].Err())
	require.NoError(t, started[1].Err())

	require.NoError(t, s.CloseService())
	require.Error(t, started[1].Err())
	require.Len(t, started, 2)
	require.Equal(t, 2, closed)
}
