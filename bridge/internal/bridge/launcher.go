package bridge

import (
	"crypto/sha256"
	"errors"
	"net/netip"
	"time"
)

// StudioLaunchURL is callable only by the local launcher. Never send or log this URL.
func (s *Server) StudioLaunchURL() (string, error) {
	endpoint, err := netip.ParseAddrPort(s.address)
	if err != nil || !endpoint.Addr().IsLoopback() || endpoint.Port() == 0 {
		return "", errors.New("Studio requires a loopback listener")
	}
	ticket, err := randomHex(32)
	if err != nil {
		return "", err
	}
	s.auth.mu.Lock()
	defer s.auth.mu.Unlock()
	s.auth.launchHash = sha256.Sum256([]byte(ticket))
	s.auth.launchExpires = time.Now().Add(time.Minute)
	return "http://" + s.address + "/studio#launch=" + ticket, nil
}
