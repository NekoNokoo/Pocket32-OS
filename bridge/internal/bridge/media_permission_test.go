package bridge

import (
	"path/filepath"
	"pocket32.local/pocket32/protocol"
	"testing"
	"time"
)

type permissionPlayer struct{ MockHost }

func (permissionPlayer) mediaActions() []ActionInfo {
	return installMediaActions(make(map[string]windowsActionConfig))
}
func (permissionPlayer) configureMedia(string, bool) {}
func (permissionPlayer) sampleMedia(time.Time) (*MediaSession, metricValue) {
	return nil, metricValue{}
}
func (permissionPlayer) Allows(id string) bool {
	return id == "demo.ping" || id == "media.play_pause" || id == "media.forward"
}
func (permissionPlayer) Execute(id string) (ActionResult, error) { return ActionResult{id, "ok"}, nil }

func TestReaderMediaPermission(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	r := store.Snapshot()
	target := "media.play_pause"
	for i, page := range r.Profile.Pages {
		for j, w := range page.Widgets {
			if w.Target == "demo.ping" {
				r.Profile.Pages[i].Widgets[j].Target = target
				target = "media.forward"
			}
		}
	}
	if _, err := store.Save(r); err != nil {
		t.Fatal(err)
	}
	s, _, err := New("127.0.0.1:47322", store, permissionPlayer{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	const addr = "192.168.10.2:47323"
	if err := SaveDeviceLANPreference(path, DeviceLANPreference{Listen: addr, Actions: []string{"demo.ping"}, ProfileSwitching: true}); err != nil {
		t.Fatal(err)
	}
	d, _, err := s.NewDeviceEndpointWithOptions(addr, DeviceEndpointOptions{Actions: []string{"demo.ping"}, ManagedListen: addr})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	run := func(req string) string {
		id := "media.play_pause"
		if req == "seek" {
			id = "media.forward"
		}
		s.actionMu.Lock()
		s.lastAction = time.Time{}
		s.actionMu.Unlock()
		m, a := d.handle(credential{role: "device"}, protocol.NewMessage("action.execute", req, protocol.DeviceActionRequest{ID: id}))
		if a != nil {
			<-a.done
			if a.result.Type != "action.completed" {
				t.Fatal(a.result.Type)
			}
		}
		return m.Type
	}
	change := func(role string, enable bool) string {
		m, _ := s.handle(credential{role: role}, protocol.NewMessage("device.media.set", "toggle", map[string]bool{"enabled": enable}))
		return m.Type
	}
	if run("before") != "error" || change("device", true) != "error" {
		t.Fatal("permission bypass")
	}
	if change("studio", true) != "device.status" || run("after") != "action.started" || run("seek") != "action.started" {
		t.Fatal("could not enable on a live connection")
	}
	pref, err := LoadDeviceLANPreference(path)
	if err != nil || !pref.Media || !pref.ProfileSwitching || len(pref.Actions) != 1 {
		t.Fatal(pref, err)
	}
	s.actionMu.Lock()
	s.lastAction = time.Time{}
	s.actionMu.Unlock()
	if change("studio", false) != "device.status" || run("revoked") != "error" {
		t.Fatal("revocation failed")
	}
}
