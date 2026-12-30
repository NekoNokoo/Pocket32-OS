package bridge

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pocket32.local/pocket32/protocol"
)

type grantTestHost struct {
	MockHost
	fingerprint string
	runs        int
}

func (h *grantTestHost) launchTargets() []appTarget {
	return []appTarget{{Label: "Steam", Path: `C:\Games\Steam.exe`}}
}
func (h *grantTestHost) appFingerprint(path string) (string, error) { return h.fingerprint, nil }
func (h *grantTestHost) runApplication(app appGrant) (ActionResult, error) {
	if app.Digest != h.fingerprint {
		return ActionResult{}, errBinaryChanged
	}
	h.runs++
	return ActionResult{ID: app.ID, Message: "OK"}, nil
}
func (h *grantTestHost) appIcon(app appGrant) (protocol.ImageAsset, error) {
	return protocol.ImageAsset{}, errors.New("no icon")
}

func TestApplicationGrantFlow(t *testing.T) {
	host := &grantTestHost{fingerprint: strings.Repeat("a", 64)}
	path := filepath.Join(t.TempDir(), "profile.json")
	open := func() *Server {
		store, err := OpenStore(path)
		if err != nil {
			t.Fatal(err)
		}
		s, _, err := New("", store, host, nil)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	call := func(role, typ string, body any) protocol.Message {
		reply, _ := s.handle(credential{role: role}, protocol.NewMessage("application."+typ, "req", body))
		if strings.Contains(string(reply.Payload), "Games") {
			t.Fatal("local path leaked")
		}
		return reply
	}
	list := call("studio", "launchers", struct{}{})
	page, err := protocol.Decode[appPage](list.Payload)
	if err != nil || len(page.Items) != 1 || page.Items[0].Allowed {
		t.Fatalf("catalog: %s %v", list.Payload, err)
	}
	id := page.Items[0].ID
	req := actionRequest{ID: id}
	requireErrorCode(t, call("device", "allow", req), "forbidden")
	requireErrorCode(t, call("studio", "allow", map[string]string{"id": id, "args": "bad"}), "invalid_payload")
	requireErrorCode(t, call("studio", "allow", actionRequest{ID: "demo.ping"}), "invalid_payload")
	invoke := func() string {
		endpoint := &DeviceEndpoint{bridge: s, allowed: map[string]struct{}{}, auth: emptyPairing()}
		device := credential{role: "device", persistent: true}
		request := protocol.DeviceActionRequest{ID: id, ActionEpoch: endpoint.auth.actionEpoch}
		msg, op := endpoint.handle(device, protocol.NewMessage("action.execute", "test", request))
		if op != nil {
			select {
			case <-op.done:
				return op.result.Type
			case <-time.After(time.Second):
				t.Fatal("action timeout")
			}
		}
		return msg.Type
	}
	if call("studio", "allow", req).Type != "application.allowed" {
		t.Fatal("approval failed")
	}
	if invoke() != "error" {
		t.Fatal("cannot launch outside active profile")
	}
	record := s.store.Snapshot()
	record.Profile.Pages[0].Widgets[4].Target = id
	if _, err := s.store.Save(record); err != nil {
		t.Fatal(err)
	}
	s = open()
	ep := &DeviceEndpoint{bridge: s, allowed: map[string]struct{}{}}
	launchers, err := protocol.Decode[protocol.DeviceLaunchers](ep.launchersMessage(s.store.Snapshot()).Payload)
	if err != nil || len(launchers.Items) != 1 || launchers.Items[0].ID != id || launchers.Items[0].Kind != "application" {
		t.Fatalf("invalid LAN launcher: %+v %v", launchers, err)
	}
	if invoke() != "action.completed" || host.runs != 1 {
		t.Fatal("approved app did not launch")
	}
	host.fingerprint = strings.Repeat("b", 64)
	s = open()
	if invoke() != "action.failed" || host.runs != 1 {
		t.Fatal("changed target launched")
	}
	s = open()
	preview, op := s.previewAction(credential{role: "studio"}, protocol.NewMessage("action.preview", "test-preview", map[string]any{"id": id, "revision": s.store.Snapshot().Revision}))
	if op == nil {
		t.Fatalf("preview rejected: %s", preview.Payload)
	}
	select {
	case <-op.done:
	case <-time.After(time.Second):
		t.Fatal("preview timeout")
	}
	if op.result.Type != "action.failed" || !strings.Contains(string(op.result.Payload), "[EXE-01]") || strings.Contains(string(op.result.Payload), "Games") {
		t.Fatalf("incorrect diagnosis: %s", op.result.Payload)
	}
	if call("studio", "revoke", req).Type != "application.revoked" {
		t.Fatal("revoke failed")
	}
	s = open()
	if invoke() != "error" || host.runs != 1 {
		t.Fatal("revocation not persisted")
	}
}

func TestRegisteredApplicationIcon(t *testing.T) {
	for path, want := range map[string]string{
		`"C:\Игры\Steam.exe",0`:      `C:\Игры\Steam.exe`,
		`C:\Игры\STEAM.EXE`:          `C:\Игры\STEAM.EXE`,
		`C:\Игры\Steam.exe -command`: "",
		`C:\Игры\uninstall.exe`:      "",
		`C:\Игры\Steam.exe,broken`:   "",
		`\\server\share\Steam.exe`:   "",
		`C:\Игры\Steam.dll,0`:        "",
	} {
		if got := registeredApplicationIcon(path, "Steam"); got != want {
			t.Errorf("%q => %q, want %q", path, got, want)
		}
	}
}

type manualHost struct {
	grantTestHost
	selection, target, linkHash, signer string
	picked                              int
}

func (h *manualHost) pickApp() (string, error) { h.picked++; return h.selection, nil }
func (h *manualHost) inspectApp(path string) (appGrant, error) {
	if h.fingerprint == "" {
		return appGrant{}, errAppChanged
	}
	a := appGrant{appTarget: appTarget{Label: "Игра", Path: path}, Digest: h.fingerprint, Signer: h.signer}
	if strings.HasSuffix(path, ".lnk") {
		a.Shortcut = path
		a.LinkDigest = h.linkHash
		a.Path = h.target
	}
	return a, nil
}
func (h *manualHost) validAppDir(path string) bool { return path != `D:\missing` }
func (h *manualHost) appIcon(a appGrant) (protocol.ImageAsset, error) {
	return protocol.ImageAsset{Name: "Game", Width: 1, Height: 1, Bits: "gA=="}, nil
}

func TestManualApplicationGrant(t *testing.T) {
	host := &manualHost{grantTestHost: grantTestHost{fingerprint: strings.Repeat("a", 64)}, target: `D:\Мои игры\Игра.exe`, linkHash: strings.Repeat("b", 64)}
	store, err := OpenStore(filepath.Join(t.TempDir(), "profile.json"))
	if err != nil {
		t.Fatal(err)
	}
	s, _, err := New("", store, host, nil)
	if err != nil {
		t.Fatal(err)
	}
	studio := credential{role: "studio", revoked: make(chan struct{})}
	call := func(typ string, body any) protocol.Message {
		reply, _ := s.handle(studio, protocol.NewMessage("application."+typ, "req", body))
		return reply
	}
	empty := struct{}{}
	for _, typ := range []string{"pick", "edit", "save", "remove"} {
		m := protocol.NewMessage("application."+typ, "req", empty)
		reply, _ := s.handle(credential{role: "device"}, m)
		requireErrorCode(t, reply, "forbidden")
		reply, _ = (&DeviceEndpoint{bridge: s}).handle(studio, m)
		if reply.Type != "error" {
			t.Fatal("LAN management")
		}
	}
	requireErrorCode(t, call("pick", map[string]string{"path": host.target}), "invalid_payload")
	if host.picked != 0 || string(call("pick", empty).Payload) != `{"cancelled":true}` {
		t.Fatal("unexpected picker or cancellation")
	}
	host.selection = `C:\Меню\Игра.lnk`
	preview := func(typ string, body any) appPreview {
		m := call(typ, body)
		p, err := protocol.Decode[appPreview](m.Payload)
		if err != nil || m.Type != "application.preview" || p.Token == "" {
			t.Fatalf("%v %s", err, m.Payload)
		}
		return p
	}
	p := preview("pick", empty)
	if p.Path != host.target || p.Icon == nil || p.Icon.Bits != "gA==" || len(s.approvedApps()) > 0 {
		t.Fatal("bad preview")
	}
	req := appSave{Token: p.Token, Label: "Моя игра", Args: []string{"--name", "А Б & C"}, WorkingDir: `D:\Мои игры`, Icon: &protocol.ImageAsset{Name: "Mine", Width: 1, Height: 1, Bits: "AA=="}}
	host.linkHash = strings.Repeat("c", 64)
	requireErrorCode(t, call("save", req), "application_changed")
	req.Token = preview("pick", empty).Token
	other := credential{role: "studio", revoked: make(chan struct{})}
	reply, _ := s.handle(other, protocol.NewMessage("application.save", "req", req))
	requireErrorCode(t, reply, "selection_expired")
	host.selection = ""
	if string(call("pick", empty).Payload) != `{"cancelled":true}` {
		t.Fatal("cancel reselect")
	}
	host.selection = p.Shortcut
	bad := req
	bad.WorkingDir = `\\server\dir`
	requireErrorCode(t, call("save", bad), "invalid_payload")
	bad.WorkingDir = `D:\missing`
	requireErrorCode(t, call("save", bad), "invalid_payload")
	bad = req
	bad.Args = []string{"a\x00b"}
	requireErrorCode(t, call("save", bad), "invalid_payload")
	bad = req
	bad.Icon = &protocol.ImageAsset{Name: "Mine", Width: 1, Height: 1, Bits: "bad"}
	requireErrorCode(t, call("save", bad), "invalid_payload")
	if r := call("save", req); r.Type != "application.allowed" {
		t.Fatal(string(r.Payload))
	}
	if call("save", req).Type != "error" {
		t.Fatal("replayed token")
	}
	s, _, err = New("", store, host, nil)
	if err != nil {
		t.Fatal(err)
	}
	a, ok := s.approvedApp(p.ID)
	if !ok || a.Args[1] != "А Б & C" || a.WorkingDir != req.WorkingDir || a.Icon.Bits != "AA==" {
		t.Fatalf("restart: %+v", a)
	}
	if dup := preview("pick", empty); dup.ID != p.ID || !dup.Saved || !dup.Allowed || dup.Label != req.Label {
		t.Fatal("duplicate")
	}
	id := actionRequest{ID: p.ID}
	host.target = `D:\Moved\New.exe`
	edit := preview("edit", id)
	if !edit.Changed || edit.Path != host.target {
		t.Fatal("shortcut change undetected")
	}
	req.Token = edit.Token
	if call("save", req).Type != "application.allowed" {
		t.Fatal("confirm changed target")
	}
	if call("revoke", id).Type != "application.revoked" || len(s.approvedApps()) != 0 {
		t.Fatal("revoke")
	}
	host.fingerprint = ""
	if missing := preview("edit", id); !missing.Changed || missing.Allowed || !missing.Saved {
		t.Fatal("missing")
	}
	host.fingerprint = strings.Repeat("d", 64)
	host.selection = `E:\Новый путь\Game.exe`
	replacement := preview("pick", id)
	req.Token = replacement.Token
	if replacement.ID != p.ID || call("save", req).Type != "application.allowed" {
		t.Fatal("reselect")
	}
	s, _, err = New("", store, host, nil)
	if err != nil {
		t.Fatal(err)
	}
	if a, ok := s.approvedApp(p.ID); !ok || a.Path != host.selection || a.Shortcut != "" {
		t.Fatal("lost ID")
	}
	host.selection = `C:\Games\Steam.exe`
	second := preview("pick", empty)
	req.Token = second.Token
	if call("save", req).Type != "application.allowed" {
		t.Fatal("new grant")
	}
	host.selection = p.Path
	requireErrorCode(t, call("pick", actionRequest{ID: second.ID}), "duplicate")
	if call("remove", actionRequest{ID: second.ID}).Type != "application.removed" {
		t.Fatal("remove second")
	}
	if call("remove", id).Type != "application.removed" || len(s.apps.grants) != 0 {
		t.Fatal("remove")
	}
}

func TestAppUpdateTrust(t *testing.T) {
	a := appGrant{appTarget: appTarget{Label: "Программа", Path: `C:\Games\App.exe`}, Digest: strings.Repeat("a", 64)}
	a.ID = a.id()
	key := strings.Repeat("b", 64)
	other := strings.Repeat("c", 64)
	if !a.acceptsBinary(a.Digest, "") || a.acceptsBinary(other, key) || a.acceptsBinary(other, "") {
		t.Fatal("unapproved update")
	}
	a.Signer = key
	if !a.acceptsBinary(other, key) || a.acceptsBinary(other, "") || a.acceptsBinary(other, other) {
		t.Fatal("signer mismatch")
	}
	p := &appPermissions{path: filepath.Join(t.TempDir(), "permissions.json")}
	if err := p.set(a.ID, &a); err != nil {
		t.Fatal(err)
	}
	loaded, err := openAppPermissions(p.path)
	if err != nil || loaded.grants[0].Signer != key {
		t.Fatal("pin lost", err)
	}
	a.Signer = "invalid"
	if a.valid() {
		t.Fatal("invalid signer")
	}
}

func TestAppUpdateLegacy(t *testing.T) {
	host := &manualHost{grantTestHost: grantTestHost{fingerprint: strings.Repeat("a", 64)}}
	store, err := OpenStore(filepath.Join(t.TempDir(), "profile.json"))
	if err != nil {
		t.Fatal(err)
	}
	s, _, err := New("", store, host, nil)
	if err != nil {
		t.Fatal(err)
	}
	a, err := host.inspectApp(`C:\Games\app.exe`)
	if err != nil {
		t.Fatal(err)
	}
	a.ID = a.id()
	if err = s.apps.set(a.ID, &a); err != nil {
		t.Fatal(err)
	}
	host.signer = strings.Repeat("b", 64)
	host.fingerprint = strings.Repeat("c", 64)
	if _, err = s.enrollLegacy(a); err != errBinaryChanged {
		t.Fatal("pin from unapproved binary", err)
	}
	host.fingerprint = a.Digest
	pinned, err := s.enrollLegacy(a)
	if err != nil || pinned.Signer != host.signer {
		t.Fatal("enrollment failed", err)
	}
	pinned.Strict = true
	if pinned.acceptsBinary(strings.Repeat("c", 64), host.signer) {
		t.Fatal("strict grant accepted update")
	}
	saved, err := openAppPermissions(s.apps.path)
	if err != nil || saved.grants[0].Signer != host.signer {
		t.Fatal("missing persisted pin", err)
	}
}

func TestAppLinkChangeReasons(t *testing.T) {
	a := appGrant{appTarget: appTarget{Path: `D:\Games\Game.exe`}, Shortcut: `C:\Games\Game.lnk`, LinkDigest: strings.Repeat("a", 64), Args: []string{"-play"}, WorkingDir: `D:\Games`}
	b := a
	b.LinkDigest = strings.Repeat("b", 64)
	if err := a.checkTarget(b); err != nil {
		t.Fatal(err)
	}
	b.Args = []string{"--other"}
	if err := a.checkTarget(b); err != errLinkArgs {
		t.Fatal(err)
	}
	b.Args = a.Args
	b.WorkingDir = `C:\Other`
	if err := a.checkTarget(b); err != errLinkDir {
		t.Fatal(err)
	}
	b.Path = `C:\Other\Game.exe`
	if err := a.checkTarget(b); err != errLinkTarget {
		t.Fatal(err)
	}
	b = a
	b.Args = nil
	if err := a.checkTarget(b); err != nil {
		t.Fatal("Studio override on unchanged shortcut", err)
	}
	b.LinkDigest = strings.Repeat("c", 64)
	a.Strict = true
	if err := a.checkTarget(b); err != errLinkStrict {
		t.Fatal(err)
	}
}
