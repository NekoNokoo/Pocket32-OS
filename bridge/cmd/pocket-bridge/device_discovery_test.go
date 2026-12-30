package main

import (
	"crypto/sha256"
	"net"
	"testing"

	"github.com/miekg/dns"
)

func TestDeviceDiscoveryZone(t *testing.T) {
	cert := []byte("certificate fixture")
	addr := &net.TCPAddr{IP: net.ParseIP("192.0.2.19"), Port: 48123}
	zone, err := deviceDiscoveryZone(addr, cert)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(cert)
	instance := deviceDiscoveryInstance(digest, addr.Port)
	records := zone.Records(dns.Question{Name: "_pocket32._tcp.local.", Qtype: dns.TypePTR, Qclass: dns.ClassINET})
	var ptr, srv, ipv4 bool
	for _, record := range records {
		switch item := record.(type) {
		case *dns.PTR:
			ptr = item.Ptr == instance+"._pocket32._tcp.local."
		case *dns.SRV:
			srv = item.Port == uint16(addr.Port) && item.Target == instance+".local."
		case *dns.A:
			ipv4 = item.A.Equal(addr.IP)
		}
	}
	if !ptr || !srv || !ipv4 {
		t.Fatalf("missing advertised service endpoint: %v", records)
	}
}

func TestDeviceDiscoveryInstanceFormat(t *testing.T) {
	digest := [32]byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff, 0x10, 0x23}
	if got := deviceDiscoveryInstance(digest, 47323); got != "pocket32-aabbccddeeff1023-47323" {
		t.Fatalf("unexpected discovery name: %s", got)
	}
}

func TestDeviceDiscoveryRequiresLANListener(t *testing.T) {
	if _, err := (deviceOptions{advertise: true}).address(); err == nil {
		t.Fatal("discovery must require explicit LAN listener")
	}
	if _, err := (deviceOptions{advertise: true, listen: "127.0.0.1:0", cert: "cert", key: "key"}).address(); err == nil {
		t.Fatal("discovery must reject a loopback listener")
	}
}
