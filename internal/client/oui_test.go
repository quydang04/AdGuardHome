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
		name:           "samsung_oui",
		mac:            "00:00:f0:aa:bb:cc",
		wantVendor:     "Samsung",
		wantRandomized: false,
	}, {
		name:           "xiaomi_oui",
		mac:            "00:9e:c8:aa:bb:cc",
		wantVendor:     "Xiaomi",
		wantRandomized: false,
	}, {
		name:           "oppo_oui",
		mac:            "00:22:de:aa:bb:cc",
		wantVendor:     "OPPO",
		wantRandomized: false,
	}, {
		name:           "intel_oui",
		mac:            "00:02:b3:aa:bb:cc",
		wantVendor:     "Intel",
		wantRandomized: false,
	}, {
		name:           "realtek_oui",
		mac:            "00:e0:4c:aa:bb:cc",
		wantVendor:     "Realtek",
		wantRandomized: false,
	}, {
		name:           "tplink_oui",
		mac:            "00:0a:eb:aa:bb:cc",
		wantVendor:     "TP-Link",
		wantRandomized: false,
	}, {
		name:           "vnpt_oui",
		mac:            "a0:65:18:aa:bb:cc",
		wantVendor:     "VNPT Technology",
		wantRandomized: false,
	}, {
		name:           "zte_oui",
		mac:            "00:15:eb:aa:bb:cc",
		wantVendor:     "ZTE",
		wantRandomized: false,
	}, {
		name:           "hikvision_oui",
		mac:            "00:bc:99:aa:bb:cc",
		wantVendor:     "Hikvision",
		wantRandomized: false,
	}, {
		name:           "synology_oui",
		mac:            "00:11:32:aa:bb:cc",
		wantVendor:     "Synology",
		wantRandomized: false,
	}, {
		name:           "espressif_oui",
		mac:            "24:0a:c4:aa:bb:cc",
		wantVendor:     "Espressif",
		wantRandomized: false,
	}, {
		name:           "proxmox_oui",
		mac:            "bc:24:11:aa:bb:cc",
		wantVendor:     "Proxmox",
		wantRandomized: false,
	}, {
		name:           "vmware_oui",
		mac:            "00:0c:29:44:55:66",
		wantVendor:     "VMware",
		wantRandomized: false,
	}, {
		name:           "docker_override",
		mac:            "02:42:ac:11:00:02",
		wantVendor:     "Docker",
		wantRandomized: false,
	}, {
		name:           "qemu_override",
		mac:            "52:54:00:12:34:56",
		wantVendor:     "QEMU/KVM",
		wantRandomized: false,
	}, {
		name:           "hyperv_oui",
		mac:            "00:15:5d:01:02:03",
		wantVendor:     "Hyper-V",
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

func TestInferVendorFromName(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "Apple", client.InferVendorFromName("iPhone của Quý", ""))
	assert.Equal(t, "Samsung", client.InferVendorFromName("SM-S928B", ""))
	assert.Equal(t, "Xiaomi", client.InferVendorFromName("Redmi-Note-13", ""))
	assert.Equal(t, "OPPO", client.InferVendorFromName("CPH2581", ""))
	assert.Equal(t, "Realme", client.InferVendorFromName("RMX3890", ""))
	assert.Equal(t, "TP-Link", client.InferVendorFromName("Archer-AX55", ""))
	assert.Equal(t, "ASUS", client.InferVendorFromName("RT-AX88U", ""))
	assert.Equal(t, "Hikvision", client.InferVendorFromName("hikvision-front", ""))
	// Ensure substring false positives are blocked.
	assert.Equal(t, "", client.InferVendorFromName("spacer-node", ""))
	assert.Equal(t, "", client.InferVendorFromName("san-francisco-srv", ""))
	assert.Equal(t, "", client.InferVendorFromName("program-host", ""))
	assert.Equal(t, "", client.InferVendorFromName("DESKTOP-8F9A1B2", ""))
}

func TestResolveAppleModel(t *testing.T) {
	t.Parallel()

	m, dt := client.ResolveAppleModel("iPhone16,2")
	assert.Equal(t, "iPhone 15 Pro Max", m)
	assert.Equal(t, "phone", dt)

	m, dt = client.ResolveAppleModel("MacBookPro18,1")
	assert.Equal(t, "MacBook Pro", m)
	assert.Equal(t, "laptop", dt)

	m, dt = client.ResolveAppleModel("AppleTV11,1")
	assert.Equal(t, "Apple TV", m)
	assert.Equal(t, "tv", dt)

	m, dt = client.ResolveAppleModel("AudioAccessory5,1")
	assert.Equal(t, "HomePod", m)
	assert.Equal(t, "iot", dt)
}

func TestInferDeviceType(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "phone", client.InferDeviceType("iPhone-cua-Quy.local", ""))
	assert.Equal(t, "laptop", client.InferDeviceType("MacBook-Pro.local", "Apple"))
	assert.Equal(t, "nas", client.InferDeviceType("DiskStation", "Synology"))
	assert.Equal(t, "iot", client.InferDeviceType("", "Espressif"))
	assert.Equal(t, "vm", client.InferDeviceType("ubuntu-vm", "VMware"))
	assert.Equal(t, "router", client.InferDeviceType("MikroTik", "MikroTik"))
	assert.Equal(t, "camera", client.InferDeviceType("cam-san-vuon", "Hikvision"))
	assert.Equal(t, "printer", client.InferDeviceType("office-printer", "Brother"))
	assert.Equal(t, "", client.InferDeviceType("unknown-host", ""))
	// Verify token boundaries ("active" must NOT match "tv", "bananas" must NOT match "nas").
	assert.Equal(t, "", client.InferDeviceType("active-bananas", ""))

	assert.Equal(t, "phone", client.InferDeviceTypeWithHints("My-Device", "Apple", "iPhone16,2", ""))
	assert.Equal(t, "printer", client.InferDeviceTypeWithHints("Laser-1", "Canon", "MF645C", "printer"))
}
