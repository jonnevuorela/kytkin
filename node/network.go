package main

import (
	"bufio"
	"net"
	"os"
	"sort"
	"strings"

	"kytkin/protocol"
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

func isVirtualInterface(name string) bool {
	for _, prefix := range []string{
		"docker", "br-", "veth", "virbr", "podman", "cni", "flannel", "kube",
		"lxc", "lxd", "incus", "vmnet", "vboxnet", "tunl", "sit", "ip6tnl",
	} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func addressKind(name, primary string) string {
	switch {
	case strings.HasPrefix(name, "tailscale"):
		return "tailscale"
	case strings.HasPrefix(name, "wg"), strings.HasPrefix(name, "tun"),
		strings.HasPrefix(name, "utun"), strings.HasPrefix(name, "zt"),
		strings.HasPrefix(name, "nebula"):
		return "vpn"
	case name == primary:
		return "lan"
	default:
		return ""
	}
}

// detectNodeAddresses returns usable IPv4 addresses for clients that connect
// directly to the Node, such as Moonlight. It keeps the default-route LAN
// address and Tailscale or other VPN interfaces and skips container bridges.
func detectNodeAddresses() []protocol.NodeAddress {
	primary := primaryInterface()
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	type ranked struct {
		addr  protocol.NodeAddress
		order int
	}
	var found []ranked
	seen := map[string]bool{}
	for _, iface := range ifaces {
		name := iface.Name
		if iface.Flags&net.FlagLoopback != 0 || isVirtualInterface(name) {
			continue
		}
		kind := addressKind(name, primary)
		if kind == "" {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		order := 2
		if kind == "lan" {
			order = 0
		} else if kind == "tailscale" {
			order = 1
		}
		for _, raw := range addrs {
			ipnet, ok := raw.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipnet.IP.To4()
			if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || seen[ip.String()] {
				continue
			}
			seen[ip.String()] = true
			found = append(found, ranked{
				addr:  protocol.NodeAddress{Interface: name, Address: ip.String(), Kind: kind},
				order: order,
			})
			break
		}
	}
	sort.Slice(found, func(i, j int) bool {
		if found[i].order != found[j].order {
			return found[i].order < found[j].order
		}
		return found[i].addr.Interface < found[j].addr.Interface
	})
	out := make([]protocol.NodeAddress, 0, len(found))
	for _, item := range found {
		out = append(out, item.addr)
	}
	return out
}
