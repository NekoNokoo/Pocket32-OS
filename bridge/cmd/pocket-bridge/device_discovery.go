package main

import (
	"crypto/sha256"
	"fmt"
	"net"

	"github.com/hashicorp/mdns"
)

const deviceServiceType = "_pocket32._tcp"

func deviceDiscoveryInstance(digest [32]byte, port int) string {
	return fmt.Sprintf("pocket32-%x-%d", digest[:8], port)
}

func deviceDiscoveryZone(addr *net.TCPAddr, cert []byte) (*mdns.MDNSService, error) {
	instance := deviceDiscoveryInstance(sha256.Sum256(cert), addr.Port)
	return mdns.NewMDNSService(instance, deviceServiceType, "local.", instance+".local.", addr.Port,
		[]net.IP{addr.IP}, []string{"v=1"})
}

func startDeviceDiscovery(addr *net.TCPAddr, cert []byte) (*mdns.Server, error) {
	zone, err := deviceDiscoveryZone(addr, cert)
	if err != nil {
		return nil, err
	}
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	for _, iface := range interfaces {
		if iface.Flags&(net.FlagUp|net.FlagMulticast) != (net.FlagUp|net.FlagMulticast) || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, entry := range addrs {
			if address, ok := entry.(*net.IPNet); ok && address.IP.Equal(addr.IP) {
				return mdns.NewServer(&mdns.Config{Zone: zone, Iface: &iface})
			}
		}
	}
	return nil, fmt.Errorf("no multicast interface owns the device listener IPv4 address")
}
