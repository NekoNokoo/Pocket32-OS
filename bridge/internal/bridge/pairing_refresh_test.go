package bridge

import "testing"

func TestRefreshingCodesKeepsActiveRolesUntilTheNewCodeIsRedeemed(t *testing.T) {
	pairing, initial, err := newPairing()
	if err != nil {
		t.Fatal(err)
	}
	studio, firstStudio, ok := pairing.claim("studio", initial.Studio, "")
	if !ok {
		t.Fatal("initial Studio pairing failed")
	}
	fresh, err := pairing.renewCodes()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := pairing.claim("device", initial.Device, ""); ok {
		t.Fatal("an older pending code remained valid")
	}
	if _, ok := pairing.authenticate(studio); !ok {
		t.Fatal("refreshing the codes disconnected the active Studio")
	}
	device, firstDevice, ok := pairing.claim("device", fresh.Device, "")
	if !ok {
		t.Fatal("new simulator code was rejected")
	}
	if _, ok := pairing.authenticate(studio); !ok {
		t.Fatal("pairing the simulator disconnected Studio")
	}
	replacement, _, ok := pairing.claim("studio", fresh.Studio, "")
	if !ok {
		t.Fatal("new Studio code was rejected")
	}
	if _, ok := pairing.authenticate(studio); ok {
		t.Fatal("replaced Studio credential remained valid")
	}
	select {
	case <-firstStudio.revoked:
	default:
		t.Fatal("old Studio socket was not signaled")
	}
	select {
	case <-firstDevice.revoked:
		t.Fatal("simulator socket was signaled")
	default:
	}
	for _, token := range []string{device, replacement} {
		if _, ok := pairing.authenticate(token); !ok {
			t.Fatal("active credential was rejected")
		}
	}
}

func TestRepairingOneRoleClosesItsOldWebSocketOnly(t *testing.T) {
	server, initial, _ := startTestBridge(t)
	oldStudio, _ := pair(t, server, "studio", initial.Studio)
	device, _ := pair(t, server, "device", initial.Device)
	fresh, err := server.Config.Handler.(*Server).RenewPairingCodes()
	if err != nil {
		t.Fatal(err)
	}
	newStudio, _ := pair(t, server, "studio", fresh.Studio)
	readType(t, newStudio, "profile.snapshot")

	for {
		if _, _, err := oldStudio.ReadMessage(); err != nil {
			if timeout, ok := err.(interface{ Timeout() bool }); ok && timeout.Timeout() {
				t.Fatal("old Studio socket remained connected")
			}
			break
		}
	}
	send(t, device, "heartbeat", "device-alive", struct{}{})
	if heartbeat := readType(t, device, "heartbeat"); heartbeat.RequestID != "device-alive" {
		t.Fatalf("unexpected heartbeat: %+v", heartbeat)
	}
}
