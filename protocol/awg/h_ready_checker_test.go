package awg

import (
	"context"
	"net/netip"
	"testing"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json/badoption"
	"github.com/stretchr/testify/require"
)

// A lazy endpoint is unloaded by closing the scope it was started in, while the box goes on. The
// ready check started at PostStart waits on the endpoint's context and then tests the endpoint:
// when that context is the box's, the check of an unloaded endpoint outlives it, its test loads
// the endpoint again, and that starts the next check, about every 10 seconds for as long as the
// box runs. The endpoint's context has to end with its scope.
func TestH_EndpointContextEndsWithItsScope(t *testing.T) {
	logger := log.NewNOPFactory().NewLogger("awg")
	box, closeBox := context.WithCancel(context.Background())
	defer closeBox()
	created, err := NewEndpoint(box, nil, logger, "awg", option.AwgEndpointOptions{
		PrivateKey: hKey(t).String(),
		Address:    badoption.Listable[netip.Prefix]{netip.MustParsePrefix("10.79.0.2/32")},
		MTU:        1280,
		Peers: []option.AwgPeerOptions{{
			Address:    "127.0.0.1",
			Port:       9,
			PublicKey:  hKey(t).PublicKey().String(),
			AllowedIPs: badoption.Listable[netip.Prefix]{netip.MustParsePrefix("0.0.0.0/0")},
		}},
	})
	require.NoError(t, err)
	endpoint := created.(*Endpoint)

	// started the way adapter/outbound/h_lazy.go loads it: a scope of its own under the box
	scope := adapter.NewScope(box, logger)
	for _, stage := range adapter.ListStartStages {
		require.NoError(t, scope.Start("endpoint/awg[awg]", endpoint, stage))
	}
	require.NoError(t, endpoint.ctx.Err())

	require.NoError(t, scope.Close()) // unloaded; the box still runs
	require.NoError(t, box.Err())
	require.ErrorIs(t, endpoint.ctx.Err(), context.Canceled)
}
