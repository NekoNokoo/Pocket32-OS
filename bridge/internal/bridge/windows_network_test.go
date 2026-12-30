package bridge

import (
	"testing"
	"time"
)

func TestWindowsNetworkUsesStablePhysicalInterfaces(t *testing.T) {
	const mib = 1 << 20
	at := time.Unix(100, 0)
	rows := map[uint64]networkOctets{11: {100, 200}, 22: {300, 400}}
	reads := 0
	s := windowsNetworkSampler{read: func() (map[uint64]networkOctets, bool) {
		reads++
		return rows, true
	}}
	up := metricValue{1, true}
	if got := s.sample(at); got != (networkTelemetry{link: up}) {
		t.Fatalf("expected a connected link and a baseline, got %+v", got)
	}
	rows = map[uint64]networkOctets{11: {100 + 3*mib, 200 + mib}, 22: {300 + 2*mib, 400 + 3*mib}}
	if got := s.sample(at.Add(time.Second / 2)); got != (networkTelemetry{link: up}) || reads != 1 {
		t.Fatalf("expected a cached baseline, got %+v after %d reads", got, reads)
	}
	if got := s.sample(at.Add(2 * time.Second)); got != (networkTelemetry{metricValue{2.5, true}, metricValue{2, true}, up}) {
		t.Fatalf("expected both adapter deltas across two seconds, got %+v", got)
	}
	rows = map[uint64]networkOctets{33: {900 * mib, 800 * mib}}
	if got := s.sample(at.Add(3 * time.Second)); got != (networkTelemetry{link: up}) {
		t.Fatalf("expected switch to establish a new baseline, got %+v", got)
	}
	idle := metricValue{0, true}
	if got := s.sample(at.Add(4 * time.Second)); got != (networkTelemetry{idle, idle, up}) {
		t.Fatalf("expected a measured zero on the new adapter, got %+v", got)
	}
	rows = map[uint64]networkOctets{33: {1, 1}}
	if got := s.sample(at.Add(5 * time.Second)); got != (networkTelemetry{link: up}) {
		t.Fatalf("expected no rate on counter reset, got %+v", got)
	}
}

func TestWindowsNetworkDistinguishesDisconnectedFromMissingData(t *testing.T) {
	at := time.Unix(100, 0)
	var rows map[uint64]networkOctets
	ok := true
	s := windowsNetworkSampler{read: func() (map[uint64]networkOctets, bool) { return rows, ok }}
	if got := s.sample(at); got != (networkTelemetry{link: metricValue{0, true}}) {
		t.Fatalf("expected disconnected, got %+v", got)
	}
	rows = map[uint64]networkOctets{4: {100, 200}}
	s.sample(at.Add(time.Second))
	ok = false
	if got := s.sample(at.Add(2 * time.Second)); got != (networkTelemetry{}) {
		t.Fatalf("expected all values unavailable, got %+v", got)
	}
	ok = true
	if got := s.sample(at.Add(3 * time.Second)); got != (networkTelemetry{link: metricValue{1, true}}) {
		t.Fatalf("expected a new baseline after recovery, got %+v", got)
	}
}
