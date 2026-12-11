package client

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/hex"
	"net"
	"strconv"
	"strings"
	"sync"
)

//go:embed oui_data.gz
var embeddedOUIData []byte

var (
	ouiLoadOnce    sync.Once
	ieeeOUIVendors map[[3]byte]string
)

// ouiOverrides holds deterministic vendor prefixes for virtual NICs,
// containers, and well-known locally-administered virtual MAC ranges so
// Docker, VMs, and hypervisors are identified explicitly rather than treated as
// anonymous randomized client MACs.
var ouiOverrides = map[[3]byte]string{
	{0x02, 0x42, 0xAC}: "Docker",
	{0x00, 0x0C, 0x29}: "VMware",
	{0x00, 0x1C, 0x14}: "VMware",
	{0x00, 0x50, 0x56}: "VMware",
	{0x00, 0x05, 0x69}: "VMware",
	{0x08, 0x00, 0x27}: "VirtualBox",
	{0x0A, 0x00, 0x27}: "VirtualBox",
	{0x52, 0x54, 0x00}: "QEMU/KVM",
	{0x00, 0x15, 0x5D}: "Hyper-V",
	{0x00, 0x16, 0x3E}: "Xen",
	{0x00, 0x1C, 0x42}: "Parallels",
	{0xBC, 0x24, 0x11}: "Proxmox",
}

func loadIEEEOUI() map[[3]byte]string {
	ouiLoadOnce.Do(func() {
		m := make(map[[3]byte]string, 42000)
		gz, err := gzip.NewReader(bytes.NewReader(embeddedOUIData))
		if err != nil {
			ieeeOUIVendors = m

			return
		}
		defer gz.Close()

		sc := bufio.NewScanner(gz)
		for sc.Scan() {
			line := sc.Text()
			tab := strings.IndexByte(line, '\t')
			if tab != 6 {
				continue
			}

			var raw [3]byte
			if _, decErr := hex.Decode(raw[:], []byte(line[:6])); decErr != nil {
				continue
			}

			vendor := strings.TrimSpace(line[tab+1:])
			if vendor != "" {
				m[raw] = vendor
			}
		}

		ieeeOUIVendors = m
	})

	return ieeeOUIVendors
}

// LookupMACVendor resolves the IEEE OUI hardware vendor for mac and reports
// whether mac uses a locally-administered (randomized) address.
func LookupMACVendor(mac net.HardwareAddr) (vendor string, isRandomized bool) {
	if len(mac) < 3 {
		return "", false
	}

	key := [3]byte{mac[0], mac[1], mac[2]}
	if v, ok := ouiOverrides[key]; ok {
		return v, false
	}

	// Locally administered bit (bit 1 of byte 0) with unicast bit cleared.
	isRandomized = mac[0]&0x02 != 0 && mac[0]&0x01 == 0
	if isRandomized {
		return "", true
	}

	if v, ok := loadIEEEOUI()[key]; ok {
		return v, false
	}

	return "", false
}

// ResolveAppleModel maps raw Apple mDNS/AirPlay model strings (such as
// "iPhone16,2" or "MacBookPro18,1") into a human-friendly model name and a
// normalized device type tag.
func ResolveAppleModel(raw string) (friendlyModel, deviceType string) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", ""
	}

	lower := strings.ToLower(s)
	switch {
	case strings.HasPrefix(lower, "iphone"):
		if m, ok := appleIPhoneModels[lower]; ok {
			return m, "phone"
		}

		return "iPhone", "phone"
	case strings.HasPrefix(lower, "ipad"):
		return "iPad", "tablet"
	case strings.HasPrefix(lower, "macbookpro"):
		return "MacBook Pro", "laptop"
	case strings.HasPrefix(lower, "macbookair"):
		return "MacBook Air", "laptop"
	case strings.HasPrefix(lower, "macbook"):
		return "MacBook", "laptop"
	case strings.HasPrefix(lower, "imac"):
		return "iMac", "desktop"
	case strings.HasPrefix(lower, "macmini"):
		return "Mac mini", "desktop"
	case strings.HasPrefix(lower, "macstudio"):
		return "Mac Studio", "desktop"
	case strings.HasPrefix(lower, "macpro"):
		return "Mac Pro", "desktop"
	case strings.HasPrefix(lower, "appletv"):
		return "Apple TV", "tv"
	case strings.HasPrefix(lower, "audioaccessory"):
		return "HomePod", "iot"
	case strings.HasPrefix(lower, "watch"):
		return "Apple Watch", "phone"
	default:
		return "", ""
	}
}

var appleIPhoneModels = map[string]string{
	"iphone12,1": "iPhone 11",
	"iphone12,3": "iPhone 11 Pro",
	"iphone12,5": "iPhone 11 Pro Max",
	"iphone12,8": "iPhone SE",
	"iphone13,1": "iPhone 12 mini",
	"iphone13,2": "iPhone 12",
	"iphone13,3": "iPhone 12 Pro",
	"iphone13,4": "iPhone 12 Pro Max",
	"iphone14,2": "iPhone 13 Pro",
	"iphone14,3": "iPhone 13 Pro Max",
	"iphone14,4": "iPhone 13 mini",
	"iphone14,5": "iPhone 13",
	"iphone14,6": "iPhone SE (3rd gen)",
	"iphone14,7": "iPhone 14",
	"iphone14,8": "iPhone 14 Plus",
	"iphone15,2": "iPhone 14 Pro",
	"iphone15,3": "iPhone 14 Pro Max",
	"iphone15,4": "iPhone 15",
	"iphone15,5": "iPhone 15 Plus",
	"iphone16,1": "iPhone 15 Pro",
	"iphone16,2": "iPhone 15 Pro Max",
	"iphone17,1": "iPhone 16 Pro",
	"iphone17,2": "iPhone 16 Pro Max",
	"iphone17,3": "iPhone 16",
	"iphone17,4": "iPhone 16 Plus",
	"iphone17,5": "iPhone 16e",
}

// InferVendorFromName infers a canonical hardware brand name from a device
// hostname and/or model string.  This is especially useful when phones or
// laptops use randomized/private MACs or sit behind Docker/routed hops.
func InferVendorFromName(name, model string) string {
	combined := strings.ToLower(strings.TrimSpace(name + " " + model))
	if combined == "" {
		return ""
	}

	tokens := splitAlnumTokens(combined)

	switch {
	case hasAnySubstring(combined, "iphone", "ipad", "ipod", "macbook", "imac", "macmini", "macstudio", "appletv", "homepod") ||
		hasAnyExactToken(tokens, "apple", "mac", "mbp", "mba") ||
		hasTokenSequence(tokens, "mac", "mini") ||
		hasTokenSequence(tokens, "mac", "studio") ||
		hasTokenSequence(tokens, "mac", "pro") ||
		hasTokenSequence(tokens, "apple", "tv"):
		return "Apple"
	case hasAnySubstring(combined, "samsung", "galaxy", "tizen") ||
		hasSamsungModelPrefix(tokens):
		return "Samsung"
	case hasAnySubstring(combined, "xiaomi", "redmi", "poco", "mibox", "mitv", "mi-box") ||
		hasAnyPrefixToken(tokens, "mi-", "redmi") ||
		hasTokenSequence(tokens, "mi", "box") ||
		hasTokenSequence(tokens, "mi", "tv"):
		return "Xiaomi"
	case hasAnyExactToken(tokens, "oppo") || hasOPPOOrRealmeCode(tokens, "cph"):
		return "OPPO"
	case hasAnyExactToken(tokens, "vivo") || hasAlphaNumCodePrefix(tokens, "vivo"):
		return "Vivo"
	case hasAnyExactToken(tokens, "realme") || hasOPPOOrRealmeCode(tokens, "rmx"):
		return "Realme"
	case hasAnySubstring(combined, "oneplus"):
		return "OnePlus"
	case hasAnySubstring(combined, "huawei", "matepad", "matebook"):
		return "Huawei"
	case hasAnyExactToken(tokens, "honor"):
		return "Honor"
	case hasAnySubstring(combined, "pixel", "chromecast", "google"):
		return "Google"
	case hasAnySubstring(combined, "thinkpad", "ideapad", "legion", "lenovo"):
		return "Lenovo"
	case hasAnySubstring(combined, "asuswrt", "zenbook", "vivobook", "rt-ax", "rt-ac", "gt-ax", "zenwifi") ||
		hasAnyExactToken(tokens, "asus", "rog") ||
		hasAnyPrefixToken(tokens, "asus"):
		return "ASUS"
	case hasAnySubstring(combined, "optiplex", "inspiron", "alienware") ||
		hasAnyExactToken(tokens, "dell", "xps", "latitude"):
		return "Dell"
	case hasAnySubstring(combined, "elitebook", "probook", "laserjet", "deskjet", "officejet") ||
		hasAnyExactToken(tokens, "hp", "pavilion"):
		return "HP"
	case hasAnyExactToken(tokens, "acer", "predator", "nitro", "aspire"):
		return "Acer"
	case hasAnyExactToken(tokens, "msi"):
		return "MSI"
	case hasAnyExactToken(tokens, "surface", "xbox"):
		return "Microsoft"
	case hasAnySubstring(combined, "playstation", "bravia") ||
		hasAnyExactToken(tokens, "sony", "ps4", "ps5"):
		return "Sony"
	case hasAnySubstring(combined, "lgwebos", "webos") ||
		hasAnyExactToken(tokens, "lg"):
		return "LG"
	case hasAnySubstring(combined, "nintendo"):
		return "Nintendo"
	case hasAnySubstring(combined, "synology", "diskstation", "rackstation", "xpenology"):
		return "Synology"
	case hasAnySubstring(combined, "qnap"):
		return "QNAP"
	case hasAnySubstring(combined, "mikrotik"):
		return "MikroTik"
	case hasAnySubstring(combined, "ubiquiti", "unifi"):
		return "Ubiquiti"
	case hasAnySubstring(combined, "tp-link", "tplink") ||
		hasAnyExactToken(tokens, "archer", "deco", "tapo", "kasa"):
		return "TP-Link"
	case hasAnySubstring(combined, "netgear") || hasAnyExactToken(tokens, "orbi", "nighthawk"):
		return "Netgear"
	case hasAnySubstring(combined, "d-link", "dlink"):
		return "D-Link"
	case hasAnySubstring(combined, "linksys"):
		return "Linksys"
	case hasAnyExactToken(tokens, "cisco"):
		return "Cisco"
	case hasAnySubstring(combined, "draytek"):
		return "DrayTek"
	case hasAnyExactToken(tokens, "tenda"):
		return "Tenda"
	case hasAnySubstring(combined, "totolink"):
		return "Totolink"
	case hasAnySubstring(combined, "ruijie", "reyee"):
		return "Ruijie"
	case hasAnyExactToken(tokens, "zte"):
		return "ZTE"
	case hasAnySubstring(combined, "fiberhome"):
		return "FiberHome"
	case hasAnyExactToken(tokens, "vnpt"):
		return "VNPT Technology"
	case hasAnyExactToken(tokens, "fpt"):
		return "FPT"
	case hasAnyExactToken(tokens, "viettel"):
		return "Viettel"
	case hasAnySubstring(combined, "hikvision"):
		return "Hikvision"
	case hasAnySubstring(combined, "ezviz"):
		return "Ezviz"
	case hasAnySubstring(combined, "dahua"):
		return "Dahua"
	case hasAnyExactToken(tokens, "imou"):
		return "Imou"
	case hasAnySubstring(combined, "espressif", "esp32", "esp8266", "esp-") || hasAnyExactToken(tokens, "esp"):
		return "Espressif"
	case hasAnyExactToken(tokens, "tuya"):
		return "Tuya"
	case hasAnyExactToken(tokens, "sonoff"):
		return "Sonoff"
	case hasAnyExactToken(tokens, "shelly"):
		return "Shelly"
	case hasAnyExactToken(tokens, "aqara"):
		return "Aqara"
	case hasAnySubstring(combined, "roborock"):
		return "Roborock"
	case hasAnyExactToken(tokens, "epson"):
		return "Epson"
	case hasAnyExactToken(tokens, "canon"):
		return "Canon"
	case hasAnyExactToken(tokens, "brother"):
		return "Brother"
	case hasAnySubstring(combined, "raspberry", "raspberrypi"):
		return "Raspberry Pi"
	case hasAnySubstring(combined, "vmware"):
		return "VMware"
	case hasAnySubstring(combined, "virtualbox"):
		return "VirtualBox"
	case hasAnySubstring(combined, "proxmox"):
		return "Proxmox"
	case hasAnyExactToken(tokens, "docker"):
		return "Docker"
	default:
		return ""
	}
}

// InferDeviceType infers a normalized device category icon tag from hostname
// and hardware vendor hints.
func InferDeviceType(name, vendor string) string {
	return InferDeviceTypeWithHints(name, vendor, "", "")
}

// InferDeviceTypeWithHints infers a normalized device category icon tag using
// hostname, hardware vendor, model, and explicit protocol hints (e.g. from
// mDNS DNS-SD service announcements).
func InferDeviceTypeWithHints(name, vendor, model, hint string) string {
	switch strings.ToLower(strings.TrimSpace(hint)) {
	case "phone", "tablet", "laptop", "desktop", "tv", "console", "nas", "vm", "router", "camera", "printer", "iot", "server":
		return strings.ToLower(strings.TrimSpace(hint))
	}

	if _, appleType := ResolveAppleModel(model); appleType != "" {
		return appleType
	}
	if _, appleType := ResolveAppleModel(name); appleType != "" {
		return appleType
	}

	combined := strings.ToLower(strings.TrimSpace(strings.Join([]string{model, name, vendor}, " ")))
	if combined == "" {
		return ""
	}

	tokens := splitAlnumTokens(combined)

	switch {
	// Explicit phone indicators.
	case hasAnySubstring(combined, "iphone", "galaxy", "pixel", "redmi", "poco", "oneplus", "realme", "android", "smartphone") ||
		hasAnyExactToken(tokens, "phone", "mobile", "oppo", "vivo", "honor", "tecno", "watch") ||
		hasSamsungModelPrefix(tokens) ||
		hasOPPOOrRealmeCode(tokens, "cph") ||
		hasOPPOOrRealmeCode(tokens, "rmx"):
		return "phone"

	// Tablets.
	case hasAnySubstring(combined, "ipad", "tablet", "matepad", "kindle", "galaxytab") ||
		hasAnyExactToken(tokens, "tab") ||
		hasTokenSequence(tokens, "galaxy", "tab"):
		return "tablet"

	// Laptops & notebooks.
	case hasAnySubstring(combined, "macbook", "thinkpad", "ideapad", "zenbook", "vivobook", "elitebook", "probook", "latitude", "inspiron", "matebook", "notebook", "surface") ||
		hasAnyExactToken(tokens, "laptop", "mbp", "mba", "xps"):
		return "laptop"

	// Desktop PCs & workstations (check "pc" at token boundary).
	case hasAnySubstring(combined, "imac", "macmini", "macstudio", "workstation", "optiplex") ||
		hasTokenSequence(tokens, "mac", "mini") ||
		hasTokenSequence(tokens, "mac", "studio") ||
		hasAnyExactToken(tokens, "desktop", "pc", "windows", "minipc", "nuc"):
		return "desktop"

	// Smart TVs & streaming boxes.
	case hasAnySubstring(combined, "appletv", "chromecast", "bravia", "lgwebos", "webos", "tizen", "roku", "firetv", "firestick", "mibox", "smarttv", "google-tv", "googletv", "hisense", "vizio") ||
		hasTokenSequence(tokens, "apple", "tv") ||
		hasTokenSequence(tokens, "mi", "tv") ||
		hasTokenSequence(tokens, "mi", "box") ||
		hasTokenSequence(tokens, "nvidia", "shield") ||
		hasTokenSequence(tokens, "smart", "tv") ||
		hasAnyExactToken(tokens, "tv", "tcl"):
		return "tv"

	// Game consoles.
	case hasAnySubstring(combined, "playstation", "xbox", "nintendo", "steamdeck") ||
		hasAnyExactToken(tokens, "ps4", "ps5"):
		return "console"

	// NAS systems.
	case hasAnySubstring(combined, "synology", "xpenology", "qnap", "truenas", "unraid", "diskstation", "rackstation", "asustor", "terramaster") ||
		hasAnyExactToken(tokens, "nas"):
		return "nas"

	// Virtual machines & containers.
	case hasAnySubstring(combined, "vmware", "virtualbox", "proxmox", "kubernetes", "parallels") ||
		hasAnyExactToken(tokens, "vm", "qemu", "kvm", "hyper-v", "hyperv", "pve", "esxi", "docker", "xen"):
		return "vm"

	// Cameras & NVR.
	case hasAnySubstring(combined, "hikvision", "dahua", "ezviz", "reolink", "tapo-cam") ||
		hasAnyExactToken(tokens, "camera", "cam", "imou", "ipcam", "nvr", "dvr", "cctv"):
		return "camera"

	// Printers & scanners.
	case hasAnySubstring(combined, "laserjet", "deskjet", "officejet", "inkjet") ||
		hasAnyExactToken(tokens, "printer", "epson", "canon", "brother", "xerox", "ricoh", "kyocera"):
		return "printer"

	// Routers, ONTs, access points, firewalls.
	case hasAnySubstring(combined, "router", "gateway", "openwrt", "mikrotik", "ubiquiti", "unifi", "tp-link", "tplink", "mercusys", "totolink", "ruijie", "reyee", "netgear", "d-link", "dlink", "linksys", "draytek", "asuswrt", "vnpt", "fiberhome", "pfsense", "opnsense", "rt-ax", "rt-ac", "gt-ax", "zenwifi") ||
		hasAnyExactToken(tokens, "archer", "deco", "orbi", "eero", "tenda", "zte", "fritz", "fritzbox", "efm", "cisco", "aruba", "ruckus", "avm", "ont", "ap", "wifi"):
		return "router"

	// IoT & smart home devices.
	case hasAnySubstring(combined, "espressif", "esp32", "esp8266", "esp-", "homekit", "homepod", "roborock", "yeelight", "philips", "alexa", "amazon") ||
		hasAnyExactToken(tokens, "tuya", "sonoff", "shelly", "tapo", "kasa", "aqara", "dreame", "esp", "iot", "echo", "ring", "wyze"):
		return "iot"

	// Servers & homelab hosts.
	case hasAnySubstring(combined, "raspberry", "supermicro", "homelab") ||
		hasAnyExactToken(tokens, "server", "ubuntu", "debian", "alpine", "linux", "freebsd"):
		return "server"

	// Conservative vendor-only fallbacks when no model/name cues matched.
	case hasAnyExactToken(tokens, "apple"):
		return "phone"
	case hasAnyExactToken(tokens, "samsung", "xiaomi", "huawei"):
		return "phone"
	case hasAnyExactToken(tokens, "dell", "hp", "lenovo", "asus", "acer", "msi", "intel", "realtek", "microsoft", "mediatek", "qualcomm", "broadcom"):
		return "laptop"
	default:
		return ""
	}
}

func splitAlnumTokens(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
	})
}

func hasAnyExactToken(tokens []string, candidates ...string) bool {
	for _, tok := range tokens {
		for _, cand := range candidates {
			if tok == cand {
				return true
			}
		}
	}

	return false
}

func hasAnyPrefixToken(tokens []string, prefixes ...string) bool {
	for _, tok := range tokens {
		for _, p := range prefixes {
			// Support both dashed prefixes in raw names and split prefixes.
			pClean := strings.ReplaceAll(p, "-", "")
			if strings.HasPrefix(tok, pClean) && len(tok) > len(pClean) {
				return true
			}
		}
	}

	return false
}

func hasTokenSequence(tokens []string, seq ...string) bool {
	if len(seq) == 0 || len(tokens) < len(seq) {
		return false
	}
	for i := 0; i <= len(tokens)-len(seq); i++ {
		matched := true
		for j := range seq {
			if tokens[i+j] != seq[j] {
				matched = false

				break
			}
		}
		if matched {
			return true
		}
	}

	return false
}

func hasAnySubstring(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}

	return false
}

func hasSamsungModelPrefix(tokens []string) bool {
	for i, tok := range tokens {
		if tok == "sm" && i+1 < len(tokens) {
			next := tokens[i+1]
			if len(next) >= 4 && strings.ContainsRune("sgafmntpx", rune(next[0])) {
				if _, err := strconv.Atoi(next[1:3]); err == nil {
					return true
				}
			}
		}
		if strings.HasPrefix(tok, "sm") && len(tok) >= 6 {
			sub := tok[2:]
			if strings.ContainsRune("sgafmntpx", rune(sub[0])) {
				if _, err := strconv.Atoi(sub[1:3]); err == nil {
					return true
				}
			}
		}
	}

	return false
}

func hasOPPOOrRealmeCode(tokens []string, prefix string) bool {
	for _, tok := range tokens {
		if strings.HasPrefix(tok, prefix) && len(tok) == len(prefix)+4 {
			if _, err := strconv.Atoi(tok[len(prefix):]); err == nil {
				return true
			}
		}
	}

	return false
}

func hasAlphaNumCodePrefix(tokens []string, prefix string) bool {
	for _, tok := range tokens {
		if strings.HasPrefix(tok, prefix) && len(tok) > len(prefix) {
			return true
		}
	}

	return false
}
