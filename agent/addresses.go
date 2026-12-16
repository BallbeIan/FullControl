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
