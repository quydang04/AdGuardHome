package client

import (
	"net"
	"strings"
)

// ouiVendors maps IEEE OUI 24-bit uppercase colon-separated prefixes to
// recognizable consumer, enterprise, networking, and IoT hardware vendors.
var ouiVendors = map[string]string{
	// Apple
	"00:03:93": "Apple",
	"00:0A:95": "Apple",
	"00:11:24": "Apple",
	"00:14:51": "Apple",
	"00:16:CB": "Apple",
	"00:17:F2": "Apple",
	"00:19:E3": "Apple",
	"00:1B:63": "Apple",
	"00:1E:C2": "Apple",
	"00:21:E9": "Apple",
	"00:23:12": "Apple",
	"00:23:32": "Apple",
	"00:23:DF": "Apple",
	"00:25:00": "Apple",
	"00:25:BC": "Apple",
	"00:26:08": "Apple",
	"00:26:B0": "Apple",
	"04:0C:CE": "Apple",
	"04:15:52": "Apple",
	"08:70:45": "Apple",
	"10:DD:B1": "Apple",
	"14:10:9F": "Apple",
	"18:E7:F4": "Apple",
	"20:C9:D0": "Apple",
	"24:A0:74": "Apple",
	"28:CF:DA": "Apple",
	"28:E0:2C": "Apple",
	"34:36:3B": "Apple",
	"38:C9:86": "Apple",
	"3C:15:C2": "Apple",
	"40:6C:8F": "Apple",
	"44:D8:84": "Apple",
	"48:60:BC": "Apple",
	"4C:57:CA": "Apple",
	"50:EA:D6": "Apple",
	"54:26:96": "Apple",
	"58:55:CA": "Apple",
	"5C:96:9D": "Apple",
	"60:03:08": "Apple",
	"60:F8:1D": "Apple",
	"64:B9:E8": "Apple",
	"68:5B:35": "Apple",
	"6C:40:08": "Apple",
	"70:56:81": "Apple",
	"70:CD:60": "Apple",
	"74:E2:F5": "Apple",
	"78:31:C1": "Apple",
	"7C:D1:C3": "Apple",
	"80:E6:50": "Apple",
	"84:38:35": "Apple",
	"88:66:5A": "Apple",
	"8C:85:90": "Apple",
	"90:72:40": "Apple",
	"94:E9:6A": "Apple",
	"98:01:A7": "Apple",
	"9C:20:7B": "Apple",
	"A4:5E:60": "Apple",
	"A8:20:66": "Apple",
	"AC:87:A3": "Apple",
	"B0:34:95": "Apple",
	"B8:09:8A": "Apple",
	"B8:E8:56": "Apple",
	"BC:52:B7": "Apple",
	"C0:CE:CD": "Apple",
	"C4:2C:03": "Apple",
	"C8:2A:14": "Apple",
	"CC:08:8D": "Apple",
	"D0:03:4B": "Apple",
	"D4:9A:20": "Apple",
	"D8:96:95": "Apple",
	"DC:2B:2A": "Apple",
	"E0:AC:CB": "Apple",
	"E4:CE:8F": "Apple",
	"E8:80:2E": "Apple",
	"EC:35:86": "Apple",
	"F0:18:98": "Apple",
	"F0:DB:E2": "Apple",
	"F4:5C:89": "Apple",
	"F8:1E:DF": "Apple",
	"FC:25:3F": "Apple",

	// Samsung
	"00:07:AB": "Samsung",
	"00:12:FB": "Samsung",
	"00:15:99": "Samsung",
	"00:16:32": "Samsung",
	"00:1D:25": "Samsung",
	"00:21:19": "Samsung",
	"00:24:54": "Samsung",
	"08:D4:2B": "Samsung",
	"10:1D:C0": "Samsung",
	"18:3A:2D": "Samsung",
	"20:64:32": "Samsung",
	"24:4B:81": "Samsung",
	"30:CD:A7": "Samsung",
	"34:23:BA": "Samsung",
	"38:AA:3C": "Samsung",
	"40:0E:85": "Samsung",
	"48:44:F7": "Samsung",
	"50:01:BB": "Samsung",
	"54:88:0E": "Samsung",
	"5C:0A:5B": "Samsung",
	"60:6B:BD": "Samsung",
	"68:EB:AE": "Samsung",
	"78:47:1D": "Samsung",
	"84:25:DB": "Samsung",
	"88:32:9B": "Samsung",
	"90:18:7C": "Samsung",
	"94:35:0A": "Samsung",
	"A0:82:1F": "Samsung",
	"AC:5F:3E": "Samsung",
	"B4:79:A7": "Samsung",
	"BC:44:86": "Samsung",
	"C4:73:1E": "Samsung",
	"CC:07:AB": "Samsung",
	"D0:22:BE": "Samsung",
	"D8:90:E8": "Samsung",
	"E4:7C:F9": "Samsung",
	"EC:1F:72": "Samsung",
	"F0:25:B7": "Samsung",
	"F4:7B:5E": "Samsung",

	// Xiaomi / Redmi / POCO
	"04:CF:8C": "Xiaomi",
	"0C:1D:AF": "Xiaomi",
	"10:2A:B3": "Xiaomi",
	"14:F6:5A": "Xiaomi",
	"18:59:36": "Xiaomi",
	"20:82:C0": "Xiaomi",
	"28:6C:07": "Xiaomi",
	"34:80:B3": "Xiaomi",
	"38:A4:ED": "Xiaomi",
	"44:23:7C": "Xiaomi",
	"50:64:2B": "Xiaomi",
	"58:44:98": "Xiaomi",
	"64:09:80": "Xiaomi",
	"64:B4:73": "Xiaomi",
	"68:DF:DD": "Xiaomi",
	"74:23:44": "Xiaomi",
	"78:11:DC": "Xiaomi",
	"7C:1D:D9": "Xiaomi",
	"8C:BE:BE": "Xiaomi",
	"98:FA:E3": "Xiaomi",
	"A4:77:33": "Google",
	"AC:F7:F3": "Xiaomi",
	"B0:E2:35": "Xiaomi",
	"C4:0B:CB": "Xiaomi",
	"D4:97:0B": "Xiaomi",
	"E4:46:DA": "Xiaomi",
	"F0:B4:29": "Xiaomi",
	"F8:A4:5F": "Xiaomi",

	// Oppo / OnePlus / Realme / Vivo
	"1C:77:F6": "Oppo",
	"2C:5B:B8": "Oppo",
	"38:29:5A": "Oppo",
	"64:9E:F3": "Oppo",
	"88:07:4B": "Oppo",
	"94:D0:29": "Oppo",
	"A4:3D:78": "Oppo",
	"AC:B5:7D": "Oppo",
	"C0:9F:05": "Oppo",
	"E8:91:20": "Oppo",
	"1C:5A:6B": "OnePlus",
	"64:A2:F9": "OnePlus",
	"94:65:2D": "OnePlus",
	"A0:91:69": "OnePlus",
	"C0:EE:FB": "OnePlus",
	"14:3E:60": "Vivo",
	"20:5D:47": "Vivo",
	"4C:1A:3A": "Vivo",
	"74:9E:AF": "Vivo",
	"9C:65:B0": "Vivo",
	"C4:7D:4F": "Vivo",

	// Huawei / Honor / ZTE
	"00:1E:10": "Huawei",
	"00:25:9E": "Huawei",
	"00:46:4B": "Huawei",
	"04:BD:70": "Huawei",
	"0C:37:DC": "Huawei",
	"10:47:80": "Huawei",
	"18:C5:8A": "Huawei",
	"20:A6:80": "Huawei",
	"24:69:A5": "Huawei",
	"34:6B:D3": "Huawei",
	"48:46:FB": "Huawei",
	"54:89:98": "Huawei",
	"70:72:3C": "Huawei",
	"88:28:B3": "Huawei",
	"AC:85:3D": "Huawei",
	"D4:6A:A8": "Huawei",
	"E0:24:7F": "Huawei",
	"F4:55:9C": "Huawei",
	"00:19:C6": "ZTE",
	"00:22:93": "ZTE",
	"2C:95:7F": "ZTE",
	"34:4B:50": "ZTE",
	"54:22:F8": "ZTE",
	"70:9F:2D": "ZTE",
	"98:F5:37": "ZTE",
	"CC:1A:FA": "ZTE",
	"D4:72:26": "ZTE",

	// Google
	"00:1A:11": "Google",
	"1C:F2:9A": "Google",
	"3C:5A:B4": "Google",
	"54:60:09": "Google",
	"6C:AD:F8": "Google",
	"94:EB:2C": "Google",
	"D8:6C:63": "Google",
	"F4:F5:D8": "Google",
	"F4:F5:E8": "Google",

	// Sony / LG / Nintendo / Microsoft
	"00:01:4A": "Sony",
	"00:13:A9": "Sony",
	"00:1D:BA": "Sony",
	"00:24:BE": "Sony",
	"30:17:C8": "Sony",
	"54:42:49": "Sony",
	"78:C8:81": "Sony",
	"B4:52:7E": "Sony",
	"00:1C:62": "LG",
	"00:1E:75": "LG",
	"10:68:3F": "LG",
	"20:3D:BD": "LG",
	"34:FC:EF": "LG",
	"64:BC:0C": "LG",
	"78:5D:C8": "LG",
	"A8:23:FE": "LG",
	"C4:36:6C": "LG",
	"00:09:BF": "Nintendo",
	"00:17:AB": "Nintendo",
	"00:1B:EA": "Nintendo",
	"00:22:AA": "Nintendo",
	"34:AF:2C": "Nintendo",
	"40:F4:07": "Nintendo",
	"58:BD:A3": "Nintendo",
	"7C:BB:8A": "Nintendo",
	"98:B6:E9": "Nintendo",
	"B8:AE:6E": "Nintendo",
	"E8:4E:CE": "Nintendo",
	"00:0D:3A": "Microsoft",
	"00:12:5A": "Microsoft",
	"00:15:5D": "Hyper-V",
	"00:50:F2": "Microsoft",
	"28:18:78": "Microsoft",
	"30:59:B7": "Microsoft",
	"50:1A:C5": "Microsoft",
	"60:45:BD": "Microsoft",
	"7C:1E:52": "Microsoft",
	"98:5F:D3": "Microsoft",
	"C8:3F:26": "Microsoft",

	// Amazon / Roku
	"00:FC:8B": "Amazon",
	"18:74:2E": "Amazon",
	"34:D2:70": "Amazon",
	"40:B4:CD": "Amazon",
	"44:65:0D": "Amazon",
	"50:DC:E7": "Amazon",
	"68:37:E9": "Amazon",
	"74:C2:46": "Amazon",
	"84:D6:D0": "Amazon",
	"A0:02:DC": "Amazon",
	"B4:7C:9C": "Amazon",
	"F0:27:2D": "Amazon",
	"F0:81:73": "Amazon",
	"00:0D:4B": "Roku",
	"08:05:81": "Roku",
	"B0:A7:37": "Roku",
	"B8:3E:59": "Roku",
	"CC:6D:A0": "Roku",
	"D8:31:34": "Roku",

	// PC / Server / NIC vendors
	"00:1B:21": "Intel",
	"00:1E:64": "Intel",
	"00:21:6A": "Intel",
	"00:24:D7": "Intel",
	"08:D4:0C": "Intel",
	"14:AB:C5": "Intel",
	"18:3D:A2": "Intel",
	"24:77:03": "Intel",
	"34:13:E8": "Intel",
	"3C:A9:F4": "Intel",
	"48:51:B7": "Intel",
	"5C:51:4F": "Intel",
	"68:05:CA": "Intel",
	"7C:7A:91": "Intel",
	"80:86:F2": "Intel",
	"8C:EC:4B": "Dell",
	"94:65:9C": "Intel",
	"A4:34:D9": "Intel",
	"B4:B6:76": "Intel",
	"D4:3D:7E": "MSI",
	"E4:B3:18": "Intel",
	"F4:06:69": "Intel",
	"00:E0:4C": "Realtek",
	"52:54:00": "QEMU/KVM",
	"00:0C:29": "VMware",
	"00:50:56": "VMware",
	"08:00:27": "VirtualBox",
	"00:14:22": "Dell",
	"00:21:9B": "Dell",
	"18:03:73": "Dell",
	"24:6E:96": "Dell",
	"54:9F:35": "Dell",
	"F8:BC:12": "Dell",
	"00:1E:68": "HP",
	"00:23:7D": "HP",
	"10:60:4B": "HP",
	"2C:27:D7": "HP",
	"3C:D9:2B": "HP",
	"6C:C2:17": "HP",
	"94:57:A5": "HP",
	"00:06:1B": "Lenovo",
	"00:21:86": "Lenovo",
	"28:D2:44": "Lenovo",
	"54:EE:75": "Lenovo",
	"60:D9:C7": "Lenovo",
	"98:FA:9B": "Lenovo",
	"C8:5B:76": "Lenovo",
	"E8:6A:64": "Lenovo",

	// Routers / Networking / NAS / IoT
	"00:1D:0F": "TP-Link",
	"14:CC:20": "TP-Link",
	"18:A6:F7": "TP-Link",
	"30:B5:C2": "TP-Link",
	"50:C7:BF": "TP-Link",
	"60:E3:27": "TP-Link",
	"70:4F:57": "TP-Link",
	"84:16:F9": "TP-Link",
	"98:DA:C4": "TP-Link",
	"A8:42:A1": "TP-Link",
	"B0:BE:76": "TP-Link",
	"C0:25:E9": "TP-Link",
	"D8:07:B6": "TP-Link",
	"E8:94:F6": "TP-Link",
	"F4:F2:6D": "TP-Link",
	"04:92:26": "ASUS",
	"08:60:6E": "ASUS",
	"10:C3:7B": "ASUS",
	"1C:87:2C": "ASUS",
	"2C:56:DC": "ASUS",
	"38:D5:47": "ASUS",
	"40:B0:76": "ASUS",
	"50:46:5D": "ASUS",
	"60:45:CB": "ASUS",
	"74:D0:2B": "ASUS",
	"AC:22:0B": "ASUS",
	"BC:AE:C5": "ASUS",
	"D8:50:E6": "ASUS",
	"F4:6D:04": "ASUS",
	"00:0C:42": "MikroTik",
	"08:55:31": "MikroTik",
	"18:FD:74": "MikroTik",
	"2C:C8:1B": "MikroTik",
	"48:8F:5A": "MikroTik",
	"4C:5E:0C": "MikroTik",
	"64:D1:54": "MikroTik",
	"6C:3B:6B": "MikroTik",
	"74:4D:28": "MikroTik",
	"B8:69:F4": "MikroTik",
	"CC:2D:E0": "MikroTik",
	"D4:01:C3": "MikroTik",
	"E4:8D:8C": "MikroTik",
	"00:15:6D": "Ubiquiti",
	"00:27:22": "Ubiquiti",
	"04:18:D6": "Ubiquiti",
	"18:E8:29": "Ubiquiti",
	"24:5A:4C": "Ubiquiti",
	"44:D9:E7": "Ubiquiti",
	"68:72:51": "Ubiquiti",
	"74:83:C2": "Ubiquiti",
	"78:8A:20": "Ubiquiti",
	"80:2A:A8": "Ubiquiti",
	"B4:FB:E4": "Ubiquiti",
	"DC:9F:DB": "Ubiquiti",
	"E0:63:DA": "Ubiquiti",
	"F0:9F:C2": "Ubiquiti",
	"FC:EC:DA": "Ubiquiti",
	"00:11:32": "Synology",
	"90:09:D0": "Synology",
	"00:08:9B": "QNAP",
	"24:5E:BE": "QNAP",
	"B8:27:EB": "Raspberry Pi",
	"D8:3A:DD": "Raspberry Pi",
	"DC:A6:32": "Raspberry Pi",
	"E4:5F:01": "Raspberry Pi",
	"24:0A:C4": "Espressif",
	"30:AE:A4": "Espressif",
	"3C:71:BF": "Espressif",
	"40:F5:20": "Espressif",
	"7C:DF:A1": "Espressif",
	"84:CC:A8": "Espressif",
	"94:B9:7E": "Espressif",
	"A4:CF:12": "Espressif",
	"B4:E6:2D": "Espressif",
	"C8:2B:96": "Espressif",
	"CC:50:E3": "Espressif",
	"DC:4F:22": "Espressif",
	"EC:FA:BC": "Espressif",
	"10:D5:61": "Tuya",
	"50:8A:06": "Tuya",
	"70:89:76": "Tuya",
	"D8:F1:5B": "Espressif",
}

// LookupMACVendor resolves the IEEE OUI hardware vendor for mac and reports
// whether mac uses a locally-administered (randomized) address.
func LookupMACVendor(mac net.HardwareAddr) (vendor string, isRandomized bool) {
	if len(mac) < 3 {
		return "", false
	}

	// Locally administered bit (bit 1 of byte 0) with unicast bit cleared.
	isRandomized = mac[0]&0x02 != 0 && mac[0]&0x01 == 0

	prefix := strings.ToUpper(net.HardwareAddr(mac[:3]).String())
	if v, ok := ouiVendors[prefix]; ok {
		return v, isRandomized
	}

	return "", isRandomized
}

// InferDeviceType infers a normalized device category icon tag from hostname
// and hardware vendor hints.
func InferDeviceType(name, vendor string) string {
	combined := strings.ToLower(strings.TrimSpace(name + " " + vendor))
	if combined == "" {
		return ""
	}

	switch {
	case hasAnyToken(combined, "iphone", "galaxy", "pixel", "redmi", "poco", "oneplus", "oppo", "vivo", "realme", "android", "phone", "mobile"):
		return "phone"
	case hasAnyToken(combined, "ipad", "tablet", "tab-", "matepad", "kindle"):
		return "tablet"
	case hasAnyToken(combined, "macbook", "laptop", "thinkpad", "ideapad", "zenbook", "vivobook", "xps", "latitude", "inspiron", "notebook", "surface"):
		return "laptop"
	case hasAnyToken(combined, "imac", "mac-mini", "macmini", "mac-studio", "desktop", "workstation", "windows", "pc-", "-pc"):
		return "desktop"
	case hasAnyToken(combined, "apple-tv", "appletv", "chromecast", "bravia", "webos", "tizen", "roku", "firetv", "smarttv", "smart-tv", "tv"):
		return "tv"
	case hasAnyToken(combined, "ps4", "ps5", "playstation", "xbox", "nintendo", "steamdeck"):
		return "console"
	case hasAnyToken(combined, "synology", "qnap", "truenas", "nas", "diskstation"):
		return "nas"
	case hasAnyToken(combined, "vmware", "virtualbox", "qemu", "kvm", "hyper-v", "proxmox", "docker", "kubernetes"):
		return "vm"
	case hasAnyToken(combined, "router", "gateway", "openwrt", "mikrotik", "ubiquiti", "unifi", "tp-link", "draytek", "asuswrt", "zte", "fritz"):
		return "router"
	case hasAnyToken(combined, "espressif", "tuya", "sonoff", "shelly", "esp32", "esp8266", "esp-", "homekit", "camera", "cam-", "printer", "epson", "canon", "brother", "echo", "alexa", "amazon"):
		return "iot"
	case hasAnyToken(combined, "raspberry", "ubuntu", "debian", "server", "homelab", "linux"):
		return "server"
	case hasAnyToken(combined, "apple"):
		return "phone"
	case hasAnyToken(combined, "samsung", "xiaomi", "huawei"):
		return "phone"
	case hasAnyToken(combined, "dell", "hp", "lenovo", "asus", "msi", "intel", "microsoft"):
		return "laptop"
	default:
		return ""
	}
}

func hasAnyToken(s string, tokens ...string) bool {
	for _, t := range tokens {
		if strings.Contains(s, t) {
			return true
		}
	}

	return false
}
