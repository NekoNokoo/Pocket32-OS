package bridge

import (
	"context"
	"crypto/rand"
	"errors"
	"log"
	"pocket32.local/pocket32/bridge/internal/language"
	"reflect"
	"slices"
	"time"

	"pocket32.local/pocket32/protocol"
)

const maxRunningActions = 4

type actionRequest struct {
	ID string `json:"id"`
}

type actionRequestKey struct {
	route      string
	requestID  string
	enrollment <-chan struct{}
}

type recordedAction struct {
	id          string
	revision    uint64
	lan         bool
	result      protocol.Message
	done        chan struct{}
	cancel      context.CancelFunc
	cancelRoute string
	progress    protocol.MacroProgress
	audit       auditEvent
}

func (s *Server) cancelAction(client credential, m protocol.Message, route, acknowledge string) protocol.Message {
	body, err := protocol.Decode[protocol.MacroCancel](m.Payload)
	if err != nil || !actionIdentifier.MatchString(body.RequestID) {
		return failure(m.RequestID, "invalid_payload", language.T("Укажите идентификатор запуска"))
	}
	s.actionMu.Lock()
	defer s.actionMu.Unlock()
	select {
	case <-client.revoked:
		return failure(m.RequestID, "auth_failed", language.T("Сессия отозвана"))
	default:
	}
	action := s.actions[actionRequestKey{route: route, requestID: body.RequestID, enrollment: client.revoked}]
	if action == nil {
		return failure(m.RequestID, "action_not_found", language.T("Запуск не найден"))
	}
	if action.cancelRoute != m.Type || action.cancel == nil {
		return failure(m.RequestID, "action_not_cancellable", language.T("Это действие нельзя остановить этим запросом"))
	}
	select {
	case <-action.done:
		return failure(m.RequestID, "action_finished", language.T("Запуск уже завершён"))
	default:
		action.cancel()
		return protocol.NewMessage(acknowledge, m.RequestID, body)
	}
}

func (s *Server) updateProfile(m protocol.Message) protocol.Message {
	update, err := protocol.Decode[Record](m.Payload)
	if err != nil {
		return failure(m.RequestID, "invalid_payload", language.T("Неверный формат профиля"))
	}
	saved, err := s.store.Save(update)
	return s.profileResult(m.RequestID, saved, err)
}

func (s *Server) runAction(m protocol.Message) (protocol.Message, *recordedAction) {
	body, err := protocol.Decode[actionRequest](m.Payload)
	if err != nil {
		return failure(m.RequestID, "invalid_payload", language.T("Укажите идентификатор действия")), nil
	}
	return s.startAction(m, body.ID, 0, nil, nil)
}

func (s *Server) previewAction(client credential, m protocol.Message) (protocol.Message, *recordedAction) {
	body, err := protocol.Decode[struct {
		ID       string `json:"id"`
		Revision uint64 `json:"revision"`
	}](m.Payload)
	if err != nil || body.Revision == 0 || body.Revision > maxRevision {
		return failure(m.RequestID, "invalid_payload", language.T("Укажите действие и текущую ревизию")), nil
	}
	return s.startAction(m, body.ID, body.Revision, client.revoked, nil)
}

func (s *Server) startAction(m protocol.Message, id string, revision uint64, enrollment <-chan struct{}, lanPolicy map[string]struct{}) (protocol.Message, *recordedAction) {
	if !actionIdentifier.MatchString(id) {
		return failure(m.RequestID, "invalid_payload", language.T("Укажите идентификатор действия")), nil
	}
	s.actionMu.Lock()
	defer s.actionMu.Unlock()

	select {
	case <-enrollment:
		return failure(m.RequestID, "auth_failed", language.T("Сессия отозвана")), nil
	default:
	}

	lan := lanPolicy != nil
	app, hasApp := s.approvedApp(id)
	shortcut, hasShortcut := s.findShortcut(id)
	if lan {
		_, nativeAllowed := lanPolicy[id]
		if !hasApp && !nativeAllowed && (!hasShortcut || !shortcut.Device) {
			return failure(m.RequestID, "action_not_allowed", language.T("Действие недоступно через LAN")), nil
		}
	}
	key := actionRequestKey{route: m.Type, requestID: m.RequestID, enrollment: enrollment}
	if previous, ok := s.actions[key]; ok {
		if previous.id != id || previous.revision != revision {
			return failure(m.RequestID, "request_reused", language.T("Идентификатор запроса уже использован")), nil
		}
		select {
		case <-previous.done:
			return previous.result, nil
		default:
			if m.Type == "macro.run" {
				s.notify(actionChanged)
			}
			return previous.result, previous
		}
	}
	var macro protocol.StudioMacro
	if !lan {
		catalog := s.macros.snapshot()
		if m.Type == "macro.run" && revision != catalog.Revision {
			return failure(m.RequestID, "conflict", language.T("Каталог изменился. Загрузите актуальную версию.")), nil
		}
		index := slices.IndexFunc(catalog.Macros, func(candidate protocol.StudioMacro) bool { return candidate.ID == id })
		if index >= 0 && canRunMacro(catalog.Macros[index], s.host, catalogKinds(s.host.Catalog())) {
			macro = catalog.Macros[index]
		}
	}
	if m.Type == "macro.run" {
		if macro.ID == "" {
			return failure(m.RequestID, "action_not_allowed", language.T("Макрос недоступен. Проверьте его шаги.")), nil
		}
	} else {
		active := s.store.Snapshot()
		if revision != 0 && revision != active.Revision {
			return profileFailure(m.RequestID, errConflict), nil
		}
		if (macro.ID == "" && !hasShortcut && !hasApp && !s.host.Allows(id)) || !active.Profile.HasAction(id) {
			return failure(m.RequestID, "action_not_allowed", language.T("Действие недоступно в активном профиле")), nil
		}
	}
	if len(s.actions) >= 1024 {
		return failure(m.RequestID, "session_limit", language.T("Достигнут лимит сессии. Перезапустите Bridge.")), nil
	}
	if s.activeActions == maxRunningActions {
		return failure(m.RequestID, "action_busy", language.T("Дождитесь завершения предыдущих действий")), nil
	}
	if time.Since(s.lastAction) < 200*time.Millisecond {
		return failure(m.RequestID, "rate_limited", language.T("Подождите перед следующим действием")), nil
	}

	source := "local"
	if lan {
		source = "lan"
	}
	audit := auditEvent{
		Version: 1, Timestamp: time.Now().UTC(), Attempt: rand.Text(), Event: "action.started",
		Action: id, Route: m.Type, Source: source, Mode: s.host.Mode(),
	}
	if err := s.audit.append(audit); err != nil {
		log.Printf("action audit start failed id=%s: %v", id, err)
		return failure(m.RequestID, "audit_unavailable", language.T("Журнал действий недоступен")), nil
	}
	s.lastAction = time.Now()
	started := protocol.NewMessage("action.started", m.RequestID, actionRequest{ID: id})
	action := &recordedAction{id: id, revision: revision, lan: lan, result: started, done: make(chan struct{}), audit: audit}
	execute := func() (ActionResult, error) { return s.host.Execute(id) }
	var script *scriptReport
	if m.Type == "action.preview" && !hasShortcut && macro.ID == "" {
		if host, ok := s.host.(scriptPreviewHost); ok && slices.ContainsFunc(s.host.Catalog(), func(item ActionInfo) bool {
			return item.ID == id && item.Kind == "script"
		}) {
			script = &scriptReport{}
			ctx, cancel := context.WithCancel(context.Background())
			action.cancel, action.cancelRoute = cancel, "script.cancel"
			execute = func() (ActionResult, error) {
				defer cancel()
				return host.executeScriptPreview(ctx, id, script)
			}
		}
	}
	if hasApp {
		execute = func() (ActionResult, error) {
			if current, ok := s.approvedApp(id); !ok || !reflect.DeepEqual(current, app) {
				return ActionResult{}, errGrantChanged
			}
			approved, err := s.enrollLegacy(app)
			if err != nil {
				return ActionResult{}, err
			}
			return s.host.(appHost).runApplication(approved)
		}
	}
	if hasShortcut {
		execute = func() (ActionResult, error) { return s.executeShortcut(shortcut) }
	}
	if macro.ID != "" {
		ctx, cancel := context.WithTimeout(context.Background(), windowsActionTimeout)
		action.cancel = cancel
		if m.Type == "macro.run" {
			action.cancelRoute = "macro.cancel"
		}
		execute = func() (ActionResult, error) {
			defer cancel()
			return executeStudioMacro(ctx, macro, s.host.(macroHost), func(progress protocol.MacroProgress) {
				if m.Type == "macro.run" {
					s.actionMu.Lock()
					action.progress = progress
					s.actionMu.Unlock()
					s.notify(actionChanged)
				}
			})
		}
	}
	s.actions[key] = action
	s.activeActions++
	go s.executeAction(m.RequestID, action, execute, script)
	return started, action
}

func (s *Server) executeAction(requestID string, action *recordedAction, execute func() (ActionResult, error), script *scriptReport) {
	result, err := execute()
	kind := "action.completed"
	if err != nil {
		kind = "action.failed"
		message := language.T("Действие не выполнено")
		var safeAppError appFailure
		var stepError macroStepError
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			message = language.T("Превышено время выполнения действия")
		case errors.Is(err, context.Canceled) && script != nil:
			message = language.T("Сценарий остановлен")
		case errors.Is(err, context.Canceled) && action.cancel != nil:
			message = language.T("Макрос отменён")
		case errors.As(err, &safeAppError):
			message = safeAppError.Error()
		case errors.Is(err, errAppChanged):
			message = errBinaryUnavailable.Error()
		case errors.Is(err, errShortcutHeld):
			message = language.T("Отпустите клавиши сочетания и попробуйте снова")
		case errors.Is(err, errMacroSteps):
			message = result.Message
		case errors.As(err, &stepError):
			message = stepError.Error()
		}
		result = ActionResult{action.id, message}
	}
	var payload any = result
	if script != nil {
		payload = scriptActionResult{ID: result.ID, Message: result.Message, Script: *script}
	}
	terminal := protocol.NewMessage(kind, requestID, payload)
	audit := action.audit
	audit.Timestamp = time.Now().UTC()
	audit.Event = kind
	if err := s.audit.append(audit); err != nil {
		log.Printf("action audit finish failed attempt=%s: %v", audit.Attempt, err)
	}
	log.Printf("action id=%s attempt=%s result=%s mode=%s source=%s", action.id, audit.Attempt, kind, audit.Mode, audit.Source)

	s.actionMu.Lock()
	action.result = terminal
	close(action.done)
	s.activeActions--
	s.actionMu.Unlock()
	s.notify(actionChanged)
}
