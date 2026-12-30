package bridge

import (
	"sync"
	"time"
)

type networkOctets struct {
	received, sent uint64
}

type networkTelemetry struct {
	received, sent, link metricValue
}

func (n networkTelemetry) addMetrics(metrics map[string]Metric) {
	metrics["network.recv.mibps"] = n.received.metric()
	metrics["network.send.mibps"] = n.sent.metric()
	metrics["network.link"] = n.link.metric()
}

type windowsNetworkSampler struct {
	read func() (map[uint64]networkOctets, bool)

	mu       sync.Mutex
	at       time.Time
	previous map[uint64]networkOctets
	reported networkTelemetry
}

func (s *windowsNetworkSampler) sample(now time.Time) networkTelemetry {
	s.mu.Lock()
	defer s.mu.Unlock()

	elapsed := now.Sub(s.at)
	if !s.at.IsZero() && elapsed < time.Second {
		return s.reported
	}
	current, ok := s.read()
	s.reported = networkTelemetry{}
	if ok {
		s.reported.link = metricValue{ok: true}
		if len(current) != 0 {
			s.reported.link.value = 1
			s.reported.received, s.reported.sent = networkRates(s.previous, current, elapsed)
		}
	} else {
		current = nil
	}
	s.at, s.previous = now, current
	return s.reported
}

func networkRates(previous, current map[uint64]networkOctets, elapsed time.Duration) (metricValue, metricValue) {
	if len(previous) != len(current) || elapsed <= 0 {
		return metricValue{}, metricValue{}
	}
	var rxBytes, txBytes float64
	for luid, now := range current {
		before, ok := previous[luid]
		if !ok || now.received < before.received || now.sent < before.sent {
			return metricValue{}, metricValue{}
		}
		rxBytes += float64(now.received - before.received)
		txBytes += float64(now.sent - before.sent)
	}
	return bytesPerSecondMetric(rxBytes / elapsed.Seconds()), bytesPerSecondMetric(txBytes / elapsed.Seconds())
}
