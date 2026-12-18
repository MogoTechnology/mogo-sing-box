package awg

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json/badoption"
	"github.com/stretchr/testify/require"
)

// The UAPI configuration the endpoint logs at debug keeps no secret: the private, preshared and
// header protection keys are masked, and what a mismatch with the server shows in stays.
func TestH_MaskIpcHidesSecrets(t *testing.T) {
	private, peer, preshared := hKey(t), hKey(t), hKey(t)
	headerKey := strings.Repeat("ab", 32)
	ipc, err := genIpcConfig(option.AwgEndpointOptions{
		PrivateKey: private.String(),
		Address:    badoption.Listable[netip.Prefix]{netip.MustParsePrefix("10.79.0.2/32")},
		Awg:        option.AwgOptions{Jc: 4, Jmin: 40, Jmax: 70, H1: "1234", HeaderProtectionKey: headerKey},
		Peers: []option.AwgPeerOptions{{
			Address:      "127.0.0.1",
			Port:         9,
			PublicKey:    peer.PublicKey().String(),
			PresharedKey: preshared.String(),
			AllowedIPs:   badoption.Listable[netip.Prefix]{netip.MustParsePrefix("0.0.0.0/0")},
		}},
	}, nil)
	require.NoError(t, err)
	require.Contains(t, ipc, hHex(private), "the test needs the key in the configuration")

	masked := maskIpc(ipc)
	for _, secret := range []string{hHex(private), hHex(preshared), headerKey} {
		require.NotContains(t, masked, secret)
	}
	require.Contains(t, masked, "private_key=***")
	require.Contains(t, masked, "preshared_key=***")
	require.Contains(t, masked, "header_protection_key=***")
	require.Contains(t, masked, "public_key="+hHex(peer.PublicKey()))
	require.Contains(t, masked, "jc=4")
	require.Contains(t, masked, "h1=1234")
	require.Equal(t, strings.Count(ipc, "\n"), strings.Count(masked, "\n"), "every other line stays")
}
