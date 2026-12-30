package bridge

import (
	"encoding/hex"
	"pocket32.local/pocket32/bridge/internal/language"
	"slices"
	"strings"
	"time"

	"pocket32.local/pocket32/protocol"
)

type manualAppHost interface {
	appHost
	pickApp() (string, error)
	inspectApp(path string) (appGrant, error)
	validAppDir(path string) bool
}

type appPreview struct {
	Signed       bool                 `json:"signed,omitempty"`
	Strict       bool                 `json:"strict,omitempty"`
	Token        string               `json:"token"`
	ID           string               `json:"id"`
	Label        string               `json:"label"`
	Path         string               `json:"path"`
	Shortcut     string               `json:"shortcut,omitempty"`
	Args         []string             `json:"args"`
	WorkingDir   string               `json:"workingDir"`
	Icon         *protocol.ImageAsset `json:"icon,omitempty"`
	OriginalIcon *protocol.ImageAsset `json:"originalIcon,omitempty"`
	Allowed      bool                 `json:"allowed"`
	Changed      bool                 `json:"changed,omitempty"`
	Saved        bool                 `json:"saved,omitempty"`
}

type appSave struct {
	Strict     bool                 `json:"strict,omitempty"`
	Token      string               `json:"token"`
	Label      string               `json:"label"`
	Args       []string             `json:"args"`
	WorkingDir string               `json:"workingDir"`
	Icon       *protocol.ImageAsset `json:"icon,omitempty"`
}

type appDraft struct {
	token       string
	owner       chan struct{}
	expires     time.Time
	grant       appGrant
	unavailable bool
}

func validDigest(value string) bool {
	_, err := hex.DecodeString(value)
	return len(value) == 64 && err == nil
}

func (a appGrant) valid() bool {
	if a.Signer != "" && !validDigest(a.Signer) {
		return false
	}
	origin := a.Path
	if a.Origin != "" {
		origin = a.Origin
	}
	if !validActionTarget(origin, "application") || a.ID != (appTarget{Path: origin}).id() || !validActionTarget(a.Path, "application") || !validDigest(a.Digest) || a.Label == "" || a.Label != applicationText(a.Label, 60) {
		return false
	}
	if a.Shortcut != "" || a.LinkDigest != "" {
		if !validActionTarget(a.Shortcut, "link") || !validDigest(a.LinkDigest) {
			return false
		}
	}
	if len(a.Args) > maxActionArguments || (a.WorkingDir != "" && !validWindowsActionPath(a.WorkingDir)) {
		return false
	}
	for _, arg := range a.Args {
		if !validActionText(arg, maxArgumentChars) {
			return false
		}
	}
	if a.Icon != nil {
		if a.Icon.Width > 128 || a.Icon.Height > 128 {
			return false
		}
		p := protocol.DefaultProfile()
		p.Assets = map[string]protocol.ImageAsset{"app": *a.Icon}
		if protocol.Validate(p) != nil {
			return false
		}
	}
	return true
}

func (a appGrant) source() string {
	if a.Shortcut != "" {
		return a.Shortcut
	}
	return a.Path
}
func (a appGrant) sameFiles(b appGrant) bool {
	return a.sameTarget(b) && a.Digest == b.Digest
}

func (a appGrant) sameTarget(b appGrant) bool {
	return strings.EqualFold(a.Path, b.Path) && strings.EqualFold(a.Shortcut, b.Shortcut) && a.LinkDigest == b.LinkDigest
}

func (p *appPermissions) snapshot() []appGrant {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return slices.Clone(p.grants)
}
func (p *appPermissions) lookup(id string) (appGrant, bool) {
	for _, a := range p.snapshot() {
		if a.ID == id {
			return a, true
		}
	}
	return appGrant{}, false
}

func (s *Server) previewApp(client credential, m protocol.Message) protocol.Message {
	host, ok := s.host.(manualAppHost)
	if !ok {
		return failure(m.RequestID, "unsupported_host", language.T("Нужен Windows Bridge"))
	}
	req, err := protocol.Decode[struct {
		ID string `json:"id,omitempty"`
	}](m.Payload)
	edit := m.Type == "application.edit"
	p := s.apps
	if !p.dialog.TryLock() {
		return failure(m.RequestID, "busy", language.T("Окно выбора уже открыто"))
	}
	defer p.dialog.Unlock()
	p.changes.Lock()
	rev := p.revision
	old, saved := p.lookup(req.ID)
	p.changes.Unlock()
	if err != nil || ((edit || req.ID != "") && !saved) {
		return failure(m.RequestID, "invalid_payload", language.T("Выберите приложение из каталога"))
	}
	unavailable := func() protocol.Message {
		return failure(m.RequestID, "application_unavailable", language.T("Выберите доступный локальный EXE или ярлык на него"))
	}
	source := old.source()
	if !edit {
		source, err = host.pickApp()
		if err != nil {
			return unavailable()
		}
		if source == "" {
			return protocol.NewMessage("application.preview", m.RequestID, map[string]bool{"cancelled": true})
		}
	}
	a, err := host.inspectApp(source)
	missing := err != nil
	if missing {
		if !edit || !saved {
			return unavailable()
		}
		a = old
	}
	p.changes.Lock()
	defer p.changes.Unlock()
	if p.revision != rev {
		return failure(m.RequestID, "application_changed", language.T("Каталог изменился. Повторите выбор"))
	}
	for _, other := range p.snapshot() {
		if other.ID == req.ID {
			continue
		}
		if other.id() == a.id() || (a.Shortcut != "" && strings.EqualFold(other.Shortcut, a.Shortcut)) {
			if saved {
				return failure(m.RequestID, "duplicate", language.T("Это приложение уже есть в каталоге"))
			}
			old, saved = other, true
		} else if other.ID == a.id() {
			return failure(m.RequestID, "duplicate", language.T("Этот путь закреплён за другим приложением"))
		}
	}
	var original *protocol.ImageAsset
	if !missing {
		if icon, err := host.appIcon(a); err == nil {
			original = &icon
		}
	}
	a.ID = a.id()
	a.Icon = original
	if saved {
		a.ID = old.ID
		a.Origin = old.Origin
		if a.Origin == "" {
			a.Origin = old.Path
		}
		if edit || (old.checkTarget(a) == nil && old.acceptsBinary(a.Digest, a.Signer)) {
			a.Label, a.Args, a.WorkingDir = old.Label, old.Args, old.WorkingDir
			if old.Manual {
				a.Icon = old.Icon
			}
		}
	}
	if s.host.Allows(a.ID) || !a.valid() {
		return unavailable()
	}
	token, err := randomHex(16)
	if err != nil {
		return unavailable()
	}
	p.pending = &appDraft{token, client.revoked, time.Now().Add(10 * time.Minute), a, missing}
	preview := appPreview{
		Token: token, ID: a.ID, Label: a.Label, Path: a.Path, Shortcut: a.Shortcut,
		Args: append([]string{}, a.Args...), WorkingDir: a.WorkingDir, Icon: a.Icon, OriginalIcon: original,
		Allowed: saved && !old.Revoked, Saved: saved, Signed: !missing && a.Signer != "", Strict: old.Strict,
		Changed: missing || (saved && (old.checkTarget(a) != nil || !old.acceptsBinary(a.Digest, a.Signer))),
	}
	return protocol.NewMessage("application.preview", m.RequestID, preview)
}

// Called under changes. The path and both fingerprints come only from the
// native selection, never from a client-supplied payload.
func (s *Server) saveApp(client credential, m protocol.Message) protocol.Message {
	host, ok := s.host.(manualAppHost)
	req, err := protocol.Decode[appSave](m.Payload)
	draft := s.apps.pending
	if !ok || err != nil {
		return failure(m.RequestID, "invalid_payload", language.T("Проверьте параметры приложения"))
	}
	if draft == nil || draft.token != req.Token || draft.owner != client.revoked || time.Now().After(draft.expires) {
		return failure(m.RequestID, "selection_expired", language.T("Повторите выбор приложения"))
	}
	a := draft.grant
	a.Manual = true
	a.Strict = req.Strict
	a.Checked = true
	a.Revoked = false
	a.Label, a.Args, a.WorkingDir, a.Icon = req.Label, req.Args, req.WorkingDir, req.Icon
	if !a.valid() || (a.WorkingDir != "" && !host.validAppDir(a.WorkingDir)) {
		return failure(m.RequestID, "invalid_payload", language.T("Проверьте название, аргументы, локальный рабочий каталог и значок"))
	}
	current, err := host.inspectApp(a.source())
	if draft.unavailable || err != nil || !a.sameFiles(current) {
		reason := errDraftChanged
		if safe, ok := err.(appFailure); ok {
			reason = safe
		}
		return failure(m.RequestID, "application_changed", reason.Error())
	}
	if a.Signer != current.Signer {
		a.Signer = ""
	}
	if err := s.apps.set(a.ID, &a); err != nil {
		return failure(m.RequestID, "storage_error", err.Error())
	}
	s.notify(catalogUpdated)
	return protocol.NewMessage("application.allowed", m.RequestID, actionRequest{ID: a.ID})
}
