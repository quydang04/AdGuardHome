package client_test

import (
	"net"
	"testing"

	"github.com/AdguardTeam/AdGuardHome/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLookupMACVendor(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name           string
		mac            string
		wantVendor     string
		wantRandomized bool
	}{{
		name:           "apple_oui",
		mac:            "3c:15:c2:11:22:33",
		wantVendor:     "Apple",
		wantRandomized: false,
	}, {
		name:           "espressif_oui",
		mac:            "24:0a:c4:aa:bb:cc",
		wantVendor:     "Espressif",
		wantRandomized: false,
	}, {
		name:           "vmware_oui",
		mac:            "00:0c:29:44:55:66",
		wantVendor:     "VMware",
		wantRandomized: false,
	}, {
		name:           "randomized_mac",
		mac:            "da:a1:19:01:02:03",
		wantVendor:     "",
		wantRandomized: true,
	}}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			hw, err := net.ParseMAC(tc.mac)
			require.NoError(t, err)

			vendor, isRand := client.LookupMACVendor(hw)
			assert.Equal(t, tc.wantVendor, vendor)
			assert.Equal(t, tc.wantRandomized, isRand)
		})
	}
}

func TestInferDeviceType(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "phone", client.InferDeviceType("iPhone-cua-Quy.local", ""))
	assert.Equal(t, "laptop", client.InferDeviceType("MacBook-Pro.local", "Apple"))
	assert.Equal(t, "nas", client.InferDeviceType("DiskStation", "Synology"))
	assert.Equal(t, "iot", client.InferDeviceType("", "Espressif"))
	assert.Equal(t, "vm", client.InferDeviceType("ubuntu-vm", "VMware"))
	assert.Equal(t, "router", client.InferDeviceType("MikroTik", "MikroTik"))
	assert.Equal(t, "", client.InferDeviceType("unknown-host", ""))
}
