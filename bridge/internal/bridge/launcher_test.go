package bridge

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestStudioLauncherTicket(t *testing.T) {
	srv, codes, _ := startTestBridge(t)
	s := srv.Config.Handler.(*Server)
	issue := func() string {
		t.Helper()
		url, err := s.StudioLaunchURL()
		prefix := srv.URL + "/studio#launch="
		if err != nil || !strings.HasPrefix(url, prefix) || len(url) != len(prefix)+64 {
			t.Fatal("missing local launch URL")
		}
		return strings.TrimPrefix(url, prefix)
	}
	first, next := issue(), issue()
	reject := func(role, code string) {
		t.Helper()
		c := dial(t, srv, srv.URL)
		send(t, c, "pair.request", "pair", map[string]string{"role": role, "code": code})
		requireErrorCode(t, readType(t, c, "error"), "auth_failed")
	}
	reject("studio", first)
	reject("device", next)
	studio, token := pair(t, srv, "studio", next)
	readType(t, studio, "profile.snapshot")
	reject("studio", next)
	device, _ := pair(t, srv, "device", codes.Device)
	readType(t, device, "profile.snapshot")
	expired := issue()
	s.auth.mu.Lock()
	s.auth.launchExpires = time.Now().Add(-time.Second)
	s.auth.mu.Unlock()
	reject("studio", expired)
	replaced := issue()
	if _, err := s.RenewPairingCodes(); err != nil {
		t.Fatal(err)
	}
	reject("studio", replaced)
	if _, ok := s.auth.authenticate(token); !ok {
		t.Fatal("unclaimed launch revoked session")
	}
	pair(t, srv, "studio", issue())
	if _, ok := s.auth.authenticate(token); ok {
		t.Fatal("prior session not revoked")
	}
}
func TestStudioLauncherRejectsRemoteAddress(t *testing.T) {
	srv, _, _ := startTestBridge(t)
	req := httptest.NewRequest("GET", srv.URL+"/ws", nil)
	req.Header.Set("Origin", srv.URL)
	req.RemoteAddr = "192.0.2.1:2345"
	w := httptest.NewRecorder()
	srv.Config.Handler.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("nonlocal request returned %d", w.Code)
	}
}
