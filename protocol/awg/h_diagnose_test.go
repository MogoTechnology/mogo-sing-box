package awg

import (
	"errors"
	"testing"

	M "github.com/sagernet/sing/common/metadata"
	"github.com/stretchr/testify/require"
)

var errTest = errors.New("test")

// A dial through the tunnel tells the lookup of its domain apart from the dial itself.
func TestH_EndpointDialErrorsNameTheStep(t *testing.T) {
	_, err := dialError(M.ParseSocksaddr("10.0.0.1:443"), nil, errTest)
	require.ErrorIs(t, err, errTest)
	require.Contains(t, err.Error(), "dial 10.0.0.1:443 through tunnel")
	conn, err := dialError(M.ParseSocksaddr("10.0.0.1:443"), nil, nil)
	require.NoError(t, err)
	require.Nil(t, conn)

	err = resolveError(M.ParseSocksaddr("probe.example:443"), errTest)
	require.ErrorIs(t, err, errTest)
	require.Contains(t, err.Error(), "resolve probe.example in tunnel")
}
