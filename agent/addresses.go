package main

import (
	"net"
	"os"
	"regexp"
)

// localAddresses lists this PC's usable IPv4 addresses (the ones the phone could connect to).
func localAddresses() []string {
	var out []string
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if ipnet, ok := a.(*net.IPNet); ok {
			if ip := ipnet.IP.To4(); ip != nil && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() {
				out = append(out, ip.String())
			}
		}
	}
	return out
}

var plainHostname = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.-]{0,61}$`)

// pairingHosts is what the QR code offers the phone: every address, then this PC's name. Addresses can change (a restart
// may hand out a new one), a name often still works because most home routers resolve the names of their devices; and
// the phone can search the network for the PC by its certificate if neither works. The name is left out if it has
// characters the QR code or the phone's address check don't allow.
func pairingHosts() []string {
	hosts := localAddresses()
	if name, err := os.Hostname(); err == nil && plainHostname.MatchString(name) {
		hosts = append(hosts, name)
	}
	return hosts
}

// virtualAdapter is true for network cards that are not a real wired or Wi-Fi card (virtual switches, VPNs, Bluetooth,
// virtual machines): a PC can't be woken through them, so they are not offered as the PC's hardware address.
var virtualAdapter = regexp.MustCompile(`(?i)vethernet|virtual|vmware|vbox|hyper-v|tailscale|wireguard|tap-|tun|loopback|bluetooth|docker|wsl|npcap|zerotier|vpn`)

var wirelessAdapter = regexp.MustCompile(`(?i)wi-?fi|wireless|wlan`)

// wakeAddresses lists the hardware (MAC) addresses of this PC's real network cards that are connected, as "aa:bb:cc:dd:ee:ff",
// wired cards first (a wired card is far more likely to wake the PC than Wi-Fi). The phone needs one to send a Wake-on-LAN packet.
func wakeAddresses() []string {
	ifaces, _ := net.Interfaces()
	var wired, wireless []string
	for _, i := range ifaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 || len(i.HardwareAddr) != 6 || virtualAdapter.MatchString(i.Name) {
			continue
		}
		addrs, _ := i.Addrs()
		hasIPv4 := false
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLinkLocalUnicast() {
				hasIPv4 = true
			}
		}
		if !hasIPv4 || i.HardwareAddr[0]&2 != 0 { // 2 = locally administered, i.e. made up by software, not a real card
			continue
		}
		if wirelessAdapter.MatchString(i.Name) {
			wireless = append(wireless, i.HardwareAddr.String())
		} else {
			wired = append(wired, i.HardwareAddr.String())
		}
	}
	return append(wired, wireless...)
}
