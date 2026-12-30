package bridge

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"pocket32.local/pocket32/bridge/internal/language"
	"regexp"
	"slices"
	"strings"
	"sync"

	"pocket32.local/pocket32/protocol"
)

// Only a local Studio can select a target supplied by the host. A device
// cannot supply a path, override arguments or grant access by importing a profile.
type appHost interface {
	launchTargets() []appTarget
	appFingerprint(path string) (string, error)
	runApplication(appGrant) (ActionResult, error)
	appIcon(appGrant) (protocol.ImageAsset, error)
}

type appTarget struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}

func (a appTarget) id() string {
	sum := sha256.Sum256([]byte(strings.ToLower(a.Path)))
	return fmt.Sprintf("winapp.%x", sum[:16])
}

type appGrant struct {
	Signer     string `json:"signer,omitempty"`
	Checked    bool   `json:"checked,omitempty"`
	Strict     bool   `json:"strict,omitempty"`
	appTarget  `json:"app"`
	ID         string               `json:"id"`
	Digest     string               `json:"digest"`
	Origin     string               `json:"origin,omitempty"`
	Shortcut   string               `json:"shortcut,omitempty"`
	LinkDigest string               `json:"linkDigest,omitempty"`
	Args       []string             `json:"args,omitempty"`
	WorkingDir string               `json:"workingDir,omitempty"`
	Icon       *protocol.ImageAsset `json:"icon,omitempty"`
	Manual     bool                 `json:"manual,omitempty"`
	Revoked    bool                 `json:"revoked,omitempty"`
}

type appChoice struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Allowed bool   `json:"allowed"`
	Saved   bool   `json:"saved,omitempty"`
}

type appPage struct {
	Items []appChoice `json:"items"`
	Next  int         `json:"next,omitempty"`
}

type appQuery struct {
	Query  string `json:"query,omitempty"`
	Offset int    `json:"offset,omitempty"`
}

type appPermissions struct {
	mu       sync.RWMutex
	path     string
	grants   []appGrant
	changes  sync.Mutex
	dialog   sync.Mutex
	pending  *appDraft
	revision uint64
}

var errAppChanged = errors.New("application file validation failed")

const maxAppGrants = 32
const maxAppGrantBytes = 1024 * 1024

func openAppPermissions(path string) (*appPermissions, error) {
	p := &appPermissions{path: path}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxAppGrantBytes+1))
	if err != nil {
		return nil, err
	}
	items, err := protocol.DecodeDocument[[]appGrant](data, maxAppGrantBytes)
	if err != nil || len(items) > maxAppGrants {
		return nil, errors.New("invalid app permissions")
	}
	seen := map[string]bool{}
	for _, a := range items {
		if seen[a.ID] || seen[a.id()] || !a.valid() {
			return nil, errors.New("invalid app permission")
		}
		seen[a.ID] = true
		seen[a.id()] = true
	}
	p.grants = items
	return p, nil
}

func (s *Server) approvedApps() []appGrant {
	if _, ok := s.host.(appHost); !ok || s.apps == nil {
		return nil
	}
	s.apps.mu.RLock()
	defer s.apps.mu.RUnlock()
	out := make([]appGrant, 0, len(s.apps.grants))
	for _, a := range s.apps.grants {
		if !a.Revoked && !s.host.Allows(a.ID) {
			out = append(out, a)
		}
	}
	return out
}

func (s *Server) approvedApp(id string) (appGrant, bool) {
	if strings.HasPrefix(id, "winapp.") {
		for _, a := range s.approvedApps() {
			if a.ID == id {
				return a, true
			}
		}
	}
	return appGrant{}, false
}

func (p *appPermissions) set(id string, grant *appGrant) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	next := make([]appGrant, 0, len(p.grants)+1)
	for _, existing := range p.grants {
		if existing.ID != id {
			next = append(next, existing)
		}
	}
	if grant != nil {
		next = append(next, *grant)
	}
	if len(next) > maxAppGrants {
		return errors.New(language.T("Доступно до 32 приложений. Удалите ненужные"))
	}
	data, err := json.Marshal(next)
	if err != nil || len(data) > maxAppGrantBytes || writeRecord(p.path, data) != nil {
		return errors.New(language.T("Не удалось сохранить разрешения"))
	}
	p.grants = next
	p.pending = nil
	p.revision++
	return nil
}

var appIDPattern = regexp.MustCompile(`^winapp\.[0-9a-f]{32}$`)

func (s *Server) manageApps(client credential, m protocol.Message) protocol.Message {
	if client.role != "studio" {
		return failure(m.RequestID, "forbidden", language.T("Только локальная Studio управляет приложениями"))
	}
	host, ok := s.host.(appHost)
	if !ok || s.apps == nil {
		return failure(m.RequestID, "unsupported_host", language.T("Запуск программ доступен в Windows Bridge"))
	}
	invalid := func() protocol.Message {
		return failure(m.RequestID, "invalid_payload", language.T("Выберите приложение из списка"))
	}
	if m.Type == "application.launchers" {
		q, err := protocol.Decode[appQuery](m.Payload)
		if err != nil || len(q.Query) > 512 || q.Offset < 0 || q.Offset > applicationMaxOffset {
			return invalid()
		}
		choices := map[string]appChoice{}
		for _, a := range host.launchTargets() {
			if !s.host.Allows(a.id()) {
				choices[a.id()] = appChoice{ID: a.id(), Label: a.Label}
			}
		}
		// Also list missing applications so users can revoke stale permissions.
		for _, a := range s.apps.snapshot() {
			delete(choices, a.id())
			if !s.host.Allows(a.ID) {
				choices[a.ID] = appChoice{ID: a.ID, Label: a.Label, Allowed: !a.Revoked, Saved: true}
			}
		}
		matches := make([]appChoice, 0, len(choices))
		filter := strings.ToLower(strings.TrimSpace(q.Query))
		for _, a := range choices {
			if strings.Contains(strings.ToLower(a.Label), filter) {
				matches = append(matches, a)
			}
		}
		slices.SortFunc(matches, func(a, b appChoice) int {
			if a.Allowed != b.Allowed {
				if a.Allowed {
					return -1
				}
				return 1
			}
			return cmp.Or(strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label)), strings.Compare(a.ID, b.ID))
		})
		start := min(len(matches), q.Offset)
		end := min(len(matches), start+applicationPageSize)
		page := appPage{Items: matches[start:end]}
		if end < len(matches) {
			page.Next = end
		}
		return protocol.NewMessage("application.launchers.result", m.RequestID, page)
	}
	if m.Type == "application.pick" || m.Type == "application.edit" {
		return s.previewApp(client, m)
	}
	s.apps.changes.Lock()
	defer s.apps.changes.Unlock()
	if m.Type == "application.save" {
		return s.saveApp(client, m)
	}
	req, err := protocol.Decode[actionRequest](m.Payload)
	if err != nil || !appIDPattern.MatchString(req.ID) {
		return invalid()
	}
	var grant *appGrant
	result := "application.revoked"
	existing, found := s.apps.lookup(req.ID)
	switch m.Type {
	case "application.remove":
		result = "application.removed"
	case "application.revoke":
		if found {
			existing.Revoked = true
			grant = &existing
		}
	case "application.allow":
		for _, saved := range s.apps.snapshot() {
			if saved.Manual && (saved.ID == req.ID || saved.id() == req.ID) {
				return failure(m.RequestID, "application_changed", language.T("Откройте настройки приложения и подтвердите запуск"))
			}
		}
		if s.host.Allows(req.ID) {
			return invalid()
		}
		for _, a := range host.launchTargets() {
			if a.id() == req.ID {
				if native, ok := host.(manualAppHost); ok {
					inspected, err := native.inspectApp(a.Path)
					if err != nil || inspected.id() != req.ID {
						break
					}
					inspected.ID, inspected.Label, inspected.Checked = req.ID, a.Label, true
					grant = &inspected
					break
				}
				digest, err := host.appFingerprint(a.Path)
				if err != nil {
					break
				}
				grant = &appGrant{appTarget: a, ID: req.ID, Digest: digest}
				break
			}
		}
		if grant == nil {
			return failure(m.RequestID, "application_unavailable", language.T("Приложение недоступно. Обновите список"))
		}
		result = "application.allowed"
	default:
		return invalid()
	}
	if err := s.apps.set(req.ID, grant); err != nil {
		return failure(m.RequestID, "storage_error", err.Error())
	}
	s.notify(catalogUpdated)
	return protocol.NewMessage(result, m.RequestID, req)
}

// Some DisplayIcon values identify uninstallers, helper programs or DLLs.
// Require a single drive-rooted EXE matching the installed product's name.
var appIconPattern = regexp.MustCompile(`(?i)^(?:"([^"]+\.exe)"|([^"]+\.exe))(?:\s*,\s*-?[0-9]+)?$`)

func registeredApplicationIcon(value, product string) string {
	match := appIconPattern.FindStringSubmatch(strings.TrimSpace(value))
	if match == nil {
		return ""
	}
	path := match[1] + match[2]
	if !validActionTarget(path, "application") {
		return ""
	}
	name := path[strings.LastIndexByte(path, '\\')+1 : len(path)-4]
	if !strings.Contains(strings.ToLower(product), strings.ToLower(name)) {
		return ""
	}
	return path
}
