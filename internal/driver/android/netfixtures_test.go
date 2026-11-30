package android

import "slices"

// Shared fixtures the network tests use. Tailscale itself is gone; these
// names only describe a phone the other tests already talk about.
const (
	wifiAddr   = "192.168.1.42"
	tailAddr   = "100.101.2.2"
	localWiFi  = wifiAddr + ":41000" // the phone over Wireless debugging
	piHW       = "R5CN20ABC"         // its hardware serial
	usbLine    = piHW + "\tdevice usb:1-1 product:x model:Pixel_9 device:x transport_id:5"
	phoneProps = "Pixel 9\n16\n36\nPixel 9\n" + piHW + "\n"
	phoneAddrs = "1: lo    inet 127.0.0.1/8 scope host lo\n" +
		"30: wlan0    inet " + wifiAddr + "/24 brd 192.168.1.255 scope global wlan0\n" +
		"31: tun0    inet " + tailAddr + "/32 scope global tun0\n" +
		"31: tun0    inet6 fd7a:115c:a1e0::2/128 scope global\n"
)

func (f *fakeADB) connected() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.connects)
}

// tried returns the addresses the network code tried, connected or not.
func (f *fakeADB) tried() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.probes)
}
