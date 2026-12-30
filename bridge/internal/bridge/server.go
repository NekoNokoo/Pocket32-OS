package bridge

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/netip"
	"pocket32.local/pocket32/bridge/internal/language"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"pocket32.local/pocket32/protocol"
)

type updateKind uint8

const (
	profileUpdated updateKind = iota
	actionChanged
	catalogUpdated
	updateKindCount
)

type sessionUpdates [updateKindCount]chan struct{}
type sessionHandler func(credential, protocol.Message) (protocol.Message, *recordedAction)
type deviceLaunchers func(Record) protocol.Message

type Server struct {
	startupMu sync.Mutex
	sleep     sleepHub
	address   string
	store     *Store
	macros    *macroStore
	shortcuts *shortcutStore
	apps      *appPermissions
	host      HostAdapter
	auth      *pairing
	files     fs.FS
	slots     chan struct{}
	lan       atomic.Pointer[DeviceEndpoint]
	audit     actionAudit

	subsMu sync.Mutex
	subs   map[sessionUpdates]struct{}

	actionMu      sync.Mutex
	actions       map[actionRequestKey]*recordedAction
	lastAction    time.Time
	activeActions int
}

func New(address string, store *Store, host HostAdapter, files fs.FS) (*Server, Codes, error) {
	auth, codes, err := newPairing()
	if err != nil {
		return nil, Codes{}, err
	}
	macros, err := openMacros(store.path + ".macros.json")
	if err != nil {
		return nil, Codes{}, fmt.Errorf("open Studio macro catalog: %w", err)
	}
	shortcuts, err := openShortcuts(store.path + ".shortcuts.json")
	if err != nil {
		return nil, Codes{}, fmt.Errorf("open Studio shortcut catalog: %w", err)
	}
	apps, err := openAppPermissions(store.path + ".apps.json")
	if err != nil {
		return nil, Codes{}, fmt.Errorf("open app permissions: %w", err)
	}
	configureMediaProfile(host, store.Snapshot().Profile)
	return &Server{apps: apps,
		address: address, store: store, macros: macros, shortcuts: shortcuts, host: host, auth: auth, files: files,
		audit: actionAudit{path: store.path + ".audit.jsonl", maxBytes: auditMaxBytes},
		slots: make(chan struct{}, 16), subs: make(map[sessionUpdates]struct{}),
		actions: make(map[actionRequestKey]*recordedAction),
	}, codes, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Host != s.address {
		http.Error(w, "invalid host", http.StatusForbidden)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; object-src 'none'; base-uri 'none'; form-action 'self'")
	if r.URL.Path == "/ws" {
		s.serveSocket(w, r)
		return
	}
	if s.files == nil {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	switch r.URL.Path {
	case "/language.json":
		w.Header().Set("Content-Type", "application/json")
		_ = language.Write(w)
	case "/":
		http.Redirect(w, r, "/studio", http.StatusTemporaryRedirect)
	case "/studio", "/simulator":
		w.Header().Set("X-Pocket32-UI", "1")
		http.ServeFileFS(w, r, s.files, "index.html")
	default:
		// Vite emits public assets here. Everything else stays private.
		if len(r.URL.Path) <= 8 || r.URL.Path[:8] != "/assets/" {
			http.NotFound(w, r)
			return
		}
		http.FileServerFS(s.files).ServeHTTP(w, r)
	}
}

func (s *Server) serveSocket(w http.ResponseWriter, r *http.Request) {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || !peer.Addr().IsLoopback() || r.Header.Get("Origin") != "http://"+s.address {
		http.Error(w, "invalid origin", http.StatusForbidden)
		return
	}
	s.acceptSocket(w, r, s.auth, s.slots, s.handle, nil, nil, false)
}

func (s *Server) acceptSocket(w http.ResponseWriter, r *http.Request, auth *pairing, slots chan struct{}, handle sessionHandler,
	track func(credential) func(), launchers deviceLaunchers, profileSwitching bool) {
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	default:
		http.Error(w, "connection limit", http.StatusServiceUnavailable)
		return
	}

	upgrader := websocket.Upgrader{HandshakeTimeout: 3 * time.Second}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(protocol.MaxMessage)
	if write(conn, protocol.NewMessage("hello", "", protocol.Hello{
		Mode: s.host.Mode(), ActionEpoch: auth.actionEpoch,
	})) != nil {
		return
	}
	conn.SetReadDeadline(time.Now().Add(8 * time.Second))
	first, err := read(conn)
	if err != nil {
		return
	}
	client, response, ok := authenticate(auth, first)
	if write(conn, response) != nil || !ok {
		return
	}
	if track != nil {
		defer track(client)()
	}
	s.session(conn, client, handle, launchers, profileSwitching)
}

func authenticate(auth *pairing, m protocol.Message) (credential, protocol.Message, bool) {
	switch m.Type {
	case "pair.request":
		body, err := protocol.Decode[protocol.PairRequest](m.Payload)
		if err == nil {
			if token, client, ok := auth.claim(body.Role, body.Code, body.ActionEpoch); ok {
				return client, protocol.NewMessage("pair.response", m.RequestID, struct {
					Role  string `json:"role"`
					Token string `json:"token"`
				}{client.role, token}), true
			}
		}
	case "auth":
		body, err := protocol.Decode[struct {
			Token string `json:"token"`
		}](m.Payload)
		if err == nil {
			if client, ok := auth.authenticate(body.Token); ok {
				return client, protocol.NewMessage("auth", m.RequestID, struct {
					Role string `json:"role"`
				}{client.role}), true
			}
		}
	}
	return credential{}, failure(m.RequestID, "auth_failed", language.T("Код или сессия недействительны")), false
}

func (s *Server) subscribe() (sessionUpdates, func()) {
	updates := sessionUpdates{
		profileUpdated: make(chan struct{}, 1),
		actionChanged:  make(chan struct{}, 1),
		catalogUpdated: make(chan struct{}, 1),
	}
	s.subsMu.Lock()
	s.subs[updates] = struct{}{}
	s.subsMu.Unlock()
	return updates, func() {
		s.subsMu.Lock()
		delete(s.subs, updates)
		s.subsMu.Unlock()
	}
}

func (s *Server) notify(kind updateKind) {
	if kind == profileUpdated {
		configureMediaProfile(s.host, s.store.Snapshot().Profile)
	}
	s.subsMu.Lock()
	defer s.subsMu.Unlock()
	for updates := range s.subs {
		select {
		case updates[kind] <- struct{}{}:
		default: // Coalesce notifications when the session already has an update pending.
		}
	}
}

// RenewPairingCodes is the local operator entry point. It is never exposed over HTTP.
func (s *Server) RenewPairingCodes() (Codes, error) {
	return s.auth.renewCodes()
}

func (s *Server) session(conn *websocket.Conn, client credential, handle sessionHandler, launchers deviceLaunchers, profileSwitching bool) {
	select {
	case <-client.revoked:
		return
	default:
	}
	done := make(chan struct{})
	defer close(done)
	var sleepOutput <-chan protocol.Message
	var reader *sleepPeer
	if launchers != nil && client.role == "device" {
		peer, detach := s.sleep.attach(client.revoked, done)
		defer detach()
		reader, sleepOutput = peer, peer.send
	}
	inbox := make(chan protocol.Message, 1)
	go readSession(conn, inbox, done)
	updates, unsubscribe := s.subscribe()
	defer unsubscribe()
	sendProfile := func() error {
		record, catalog := s.store.snapshotAndCatalog(profileSwitching)
		if err := write(conn, protocol.NewMessage("profile.snapshot", "", record)); err != nil {
			return err
		}
		if launchers != nil {
			if err := write(conn, launchers(record)); err != nil {
				return err
			}
		}
		if catalog != nil {
			return write(conn, protocol.NewMessage("device.profile.catalog", "", catalog))
		}
		return nil
	}
	if sendProfile() != nil {
		return
	}
	if client.role == "studio" && write(conn, s.catalogMessage()) != nil {
		return
	}
	var lastCover string
	if write(conn, s.telemetryMessage(&lastCover)) != nil {
		return
	}

	type pendingAction struct {
		action    *recordedAction
		processed int
	}
	// A native dialog may outlive several heartbeat intervals.
	var picker <-chan protocol.Message
	pendingActions := make(map[string]pendingAction)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		var out protocol.Message
		select {
		case <-client.revoked:
			return
		case out = <-sleepOutput:
			select {
			case <-client.revoked:
				return
			default:
			}
		case out = <-picker:
			picker = nil
		case request, ok := <-inbox:
			if !ok {
				return
			}
			select {
			case <-client.revoked:
				return
			default:
			}
			if reader != nil && (request.Type == "sleep.ready" || request.Type == "sleep.ack" || request.Type == "eink.ready" || request.Type == "eink.ack" || request.Type == "power.ready" || request.Type == "power.ack") {
				out = reader.receive(request)
				break
			}
			if (request.Type == "application.pick" || request.Type == "startup.save") && client.role == "studio" && launchers == nil {
				if picker != nil {
					out = failure(request.RequestID, "busy", language.T("Окно выбора уже открыто"))
					break
				}
				result := make(chan protocol.Message, 1)
				picker = result
				go func() {
					reply, _ := handle(client, request)
					result <- reply
				}()
				continue
			}
			var action *recordedAction
			out, action = handle(client, request)
			if action != nil {
				pendingActions[request.RequestID] = pendingAction{action: action}
			} else if out.Type == "action.completed" || out.Type == "action.failed" {
				delete(pendingActions, request.RequestID)
			}
		case <-updates[profileUpdated]:
			if sendProfile() != nil {
				return
			}
			continue
		case <-updates[catalogUpdated]:
			if client.role == "studio" {
				out = s.catalogMessage()
			} else if launchers != nil {
				out = launchers(s.store.Snapshot())
			} else {
				continue
			}
		case <-updates[actionChanged]:
			select {
			case <-client.revoked:
				return
			default:
			}
			for id, pending := range pendingActions {
				s.actionMu.Lock()
				progress := pending.action.progress
				result := pending.action.result
				s.actionMu.Unlock()
				if progress.Processed > pending.processed {
					if write(conn, protocol.NewMessage("action.progress", id, progress)) != nil {
						return
					}
					pending.processed = progress.Processed
					pendingActions[id] = pending
				}
				if result.Type != "action.started" {
					if write(conn, result) != nil {
						return
					}
					delete(pendingActions, id)
				}
			}
			continue
		case <-ticker.C:
			out = s.telemetryMessage(&lastCover)
		}
		if write(conn, out) != nil {
			return
		}
	}
}

func readSession(conn *websocket.Conn, inbox chan<- protocol.Message, done <-chan struct{}) {
	defer close(inbox)
	window := time.Now()
	count := 0
	for {
		conn.SetReadDeadline(time.Now().Add(35 * time.Second))
		m, err := read(conn)
		if err != nil {
			return
		}
		if now := time.Now(); now.Sub(window) >= time.Second {
			window, count = now, 0
		}
		count++
		if count > 16 {
			return
		}
		select {
		case inbox <- m:
		case <-done:
			return
		}
	}
}

func read(conn *websocket.Conn) (protocol.Message, error) {
	kind, data, err := conn.ReadMessage()
	if err != nil {
		return protocol.Message{}, err
	}
	if kind != websocket.TextMessage {
		return protocol.Message{}, errors.New("expected text frame")
	}
	return protocol.ParseMessage(data)
}

func write(conn *websocket.Conn, m protocol.Message) error {
	if err := conn.SetWriteDeadline(time.Now().Add(3 * time.Second)); err != nil {
		return err
	}
	return conn.WriteJSON(m)
}

func (s *Server) actionCatalog() []ActionInfo {
	actions := append([]ActionInfo{}, s.host.Catalog()...)
	if player, ok := s.host.(mediaHost); ok {
		actions = append(actions, player.mediaActions()...)
	}
	return actions
}

func (s *Server) catalogMessage() protocol.Message {
	catalog := s.macros.snapshot()
	actions := s.actionCatalog()
	kinds := catalogKinds(actions)
	for _, macro := range catalog.Macros {
		if canRunMacro(macro, s.host, kinds) {
			actions = append(actions, ActionInfo{macro.ID, macro.Label, "macro"})
		}
	}
	if _, ok := s.host.(shortcutHost); ok {
		for _, shortcut := range s.shortcuts.snapshot().Shortcuts {
			if !s.host.Allows(shortcut.ID) {
				actions = append(actions, ActionInfo{shortcut.ID, shortcut.Label, "shortcut"})
			}
		}
	}
	for _, app := range s.approvedApps() {
		actions = append(actions, ActionInfo{app.ID, app.Label, "application"})
	}
	return protocol.NewMessage("action.catalog", "", struct {
		Actions []ActionInfo `json:"actions"`
	}{actions})
}

func (s *Server) telemetryMessage(lastCover *string) protocol.Message {
	now := time.Now()
	snapshot := s.host.Sample(now)
	if player, ok := s.host.(mediaHost); ok {
		media, volume := player.sampleMedia(now)
		_, offset := now.Zone()
		snapshot.Metrics["audio.volume.percent"] = volume.metric()
		return protocol.NewMessage("telemetry.snapshot", "", struct {
			Telemetry
			Media  *MediaSession `json:"media,omitempty"`
			Offset int           `json:"utcOffsetMinutes"`
		}{snapshot, media.forPeer(lastCover), offset / 60})
	}
	return protocol.NewMessage("telemetry.snapshot", "", snapshot)
}

func failure(id, code, message string) protocol.Message {
	return protocol.NewMessage("error", id, struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}{code, message})
}

func (s *Server) handle(client credential, m protocol.Message) (protocol.Message, *recordedAction) {
	switch m.Type {
	case "heartbeat":
		if _, err := protocol.Decode[struct{}](m.Payload); err != nil {
			return failure(m.RequestID, "invalid_payload", language.T("Неверный формат запроса")), nil
		}
		return protocol.NewMessage("heartbeat", m.RequestID, struct{}{}), nil
	case "profile.list", "profile.validate", "profile.activate", "profile.delete":
		return s.handleProfiles(client, m), nil
	case "profile.update":
		if client.role != "studio" {
			return failure(m.RequestID, "forbidden", language.T("Публикация доступна в Studio")), nil
		}
		return s.updateProfile(m), nil
	case "action.execute":
		if client.role != "device" {
			return failure(m.RequestID, "forbidden", language.T("Действие доступно на устройстве")), nil
		}
		return s.runAction(m)
	case "action.preview":
		if client.role != "studio" {
			return failure(m.RequestID, "forbidden", language.T("Предпросмотр действия доступен в Studio")), nil
		}
		return s.previewAction(client, m)
	case "script.cancel":
		if client.role != "studio" {
			return failure(m.RequestID, "forbidden", language.T("Остановка сценария доступна в Studio")), nil
		}
		return s.cancelAction(client, m, "action.preview", "script.cancel.accepted"), nil
	case "macro.list", "macro.save", "macro.run", "macro.cancel":
		return s.manageMacros(client, m)
	case "shortcut.list", "shortcut.save":
		return s.manageShortcuts(client, m), nil
	case "power.get", "power.set":
		return s.sleep.power(client, m), nil
	case "eink.get", "eink.set", "eink.clear":
		return s.sleep.eink(client, m), nil
	case "sleep.set":
		return s.sleep.set(client, m), nil
	case "desktop.open":
		h, ok := s.host.(interface{ openPanel(string, string) error })
		if !ok || client.role != "studio" {
			return failure(m.RequestID, "forbidden", language.T("Нужен Windows Bridge")), nil
		}
		req, err := protocol.ParseDesktopPanel(m.Payload)
		if err != nil {
			return failure(m.RequestID, "invalid_payload", language.T("Неверный формат запроса")), nil
		}
		if err := h.openPanel(req.Panel, s.store.path); err != nil {
			return failure(m.RequestID, "desktop", language.T("Проверьте наличие Pocket32-Studio.exe в папке программы.")), nil
		}
		return protocol.NewMessage("desktop.opened", m.RequestID, req), nil
	case "startup.get", "startup.save", "startup.probe":
		return s.manageStartup(client, m), nil
	case "device.status", "device.media.set", "device.pairing.renew", "device.revoke":
		return s.manageDevice(client, m), nil
	case "process.list":
		if client.role != "studio" {
			return failure(m.RequestID, "forbidden", language.T("Список процессов доступен в локальной Studio")), nil
		}
		return s.processList(m), nil
	case "application.launchers", "application.allow", "application.revoke",
		"application.pick", "application.edit", "application.save", "application.remove":
		return s.manageApps(client, m), nil
	case "application.list":
		if client.role != "studio" {
			return failure(m.RequestID, "forbidden", language.T("Список приложений доступен в локальной Studio")), nil
		}
		return s.applicationList(m), nil
	case "network.interface.list":
		if client.role != "studio" {
			return failure(m.RequestID, "forbidden", language.T("Сетевые интерфейсы доступны в локальной Studio")), nil
		}
		return s.networkInterfaceList(m), nil
	case "asset.actionIcon":
		if client.role != "studio" {
			return failure(m.RequestID, "forbidden", language.T("Импорт значка доступен в Studio")), nil
		}
		return s.importActionIcon(m), nil
	default:
		return failure(m.RequestID, "unknown_type", language.T("Этот тип сообщения не поддерживается")), nil
	}
}
