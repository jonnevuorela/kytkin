package main

import (
	"bufio"
	"os"
	"strings"
)

// primaryInterface returns the interface carrying the default IPv4 route, or
// the first non-loopback interface with a usable MAC address.
func primaryInterface() string {
	if f, err := os.Open("/proc/net/route"); err == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		first := true
		for sc.Scan() {
			if first {
				first = false
				continue
			}
			fields := strings.Fields(sc.Text())
			if len(fields) >= 3 && fields[1] == "00000000" {
				if iface := fields[0]; iface != "" && iface != "lo" {
					if mac := interfaceMAC(iface); mac != "" {
						return iface
					}
				}
			}
		}
	}
	entries, _ := os.ReadDir("/sys/class/net")
	for _, e := range entries {
		if e.Name() == "lo" {
			continue
		}
		if mac := interfaceMAC(e.Name()); mac != "" {
			return e.Name()
		}
	}
	return ""
}

func interfaceMAC(iface string) string {
	data, err := os.ReadFile("/sys/class/net/" + iface + "/address")
	if err != nil {
		return ""
	}
	mac := strings.ToLower(strings.TrimSpace(string(data)))
	if mac == "" || mac == "00:00:00:00:00:00" {
		return ""
	}
	parts := strings.Split(mac, ":")
	if len(parts) != 6 {
		return ""
	}
	return mac
}

func detectNodeMAC() string {
	if iface := primaryInterface(); iface != "" {
		return interfaceMAC(iface)
	}
	return ""
}
