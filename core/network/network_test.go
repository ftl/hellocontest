package network

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseTCPAddr(t *testing.T) {
	tt := []struct {
		desc     string
		arg      string
		wantHost string
		wantPort int
	}{
		{desc: "host and port", arg: "127.0.0.1:1234", wantHost: "127.0.0.1", wantPort: 1234},
		{desc: "host without port uses the default port", arg: "127.0.0.1", wantHost: "127.0.0.1", wantPort: 6789},
		{desc: "port without host uses localhost", arg: ":1234", wantHost: "127.0.0.1", wantPort: 1234},
		{desc: "empty address uses localhost and the default port", arg: "", wantHost: "127.0.0.1", wantPort: 6789},
	}
	for _, tc := range tt {
		t.Run(tc.desc, func(t *testing.T) {
			addr, err := ParseTCPAddr(tc.arg, 6789)

			require.NoError(t, err)
			assert.Equal(t, tc.wantHost, addr.IP.String())
			assert.Equal(t, tc.wantPort, addr.Port)
		})
	}
}
