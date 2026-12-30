package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"pocket32.local/pocket32/bridge/internal/language"
	"reflect"
	"strings"
	"sync"
	"time"

	"pocket32.local/pocket32/protocol"
)

const (
	macroFileVersion     = 1
	maxMacroCatalogBytes = 64 * 1024
)

type macroFile struct {
	Version int                   `json:"version"`
	Catalog protocol.MacroCatalog `json:"catalog"`
}

type macroHost interface {
	ExecuteContext(context.Context, string) (ActionResult, error)
}

type macroStore struct {
	mu      sync.Mutex
	path    string
	catalog protocol.MacroCatalog
}

func openMacros(path string) (*macroStore, error) {
	store := &macroStore{path: path, catalog: protocol.MacroCatalog{Revision: 1, Macros: []protocol.StudioMacro{}}}
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxMacroCatalogBytes+1))
	if err != nil {
		return nil, err
	}
	saved, err := protocol.DecodeDocument[macroFile](data, maxMacroCatalogBytes)
	if err != nil {
		return nil, err
	}
	if saved.Version != macroFileVersion {
		return nil, errors.New("unsupported macro catalog file version")
	}
	if err := validateMacros(saved.Catalog); err != nil {
		return nil, err
	}
	store.catalog = saved.Catalog
	return store, nil
}

func (s *macroStore) snapshot() protocol.MacroCatalog {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.catalog
}

func (s *macroStore) save(next protocol.MacroCatalog, host HostAdapter) (protocol.MacroCatalog, *macroSaveError) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if next.Revision != s.catalog.Revision {
		return protocol.MacroCatalog{}, &macroSaveError{"conflict", language.T("Каталог изменился. Загрузите актуальную версию.")}
	}
	if next.Revision == maxRevision {
		return protocol.MacroCatalog{}, &macroSaveError{"session_limit", language.T("Достигнут предел ревизий каталога")}
	}
	if err := validateMacros(next); err != nil {
		return protocol.MacroCatalog{}, &macroSaveError{"invalid_macro", err.Error()}
	}
	kinds := catalogKinds(host.Catalog())
	previous := make(map[string]protocol.StudioMacro, len(s.catalog.Macros))
	for _, macro := range s.catalog.Macros {
		previous[macro.ID] = macro
	}
	for _, macro := range next.Macros {
		if !reflect.DeepEqual(previous[macro.ID], macro) && !canRunMacro(macro, host, kinds) {
			return protocol.MacroCatalog{}, &macroSaveError{"invalid_macro", fmt.Sprintf(language.T("Проверьте ID и разрешённые действия макроса «%s»"), macro.Label)}
		}
	}
	next.Revision++
	data, err := json.Marshal(macroFile{macroFileVersion, next})
	if err != nil || len(data) > maxMacroCatalogBytes || writeRecord(s.path, data) != nil {
		return protocol.MacroCatalog{}, &macroSaveError{"storage_error", language.T("Не удалось сохранить макросы")}
	}
	s.catalog = next
	return next, nil
}

type macroSaveError struct {
	code, message string
}

func macroLeafKind(kind string) bool {
	switch kind {
	case "application", "script", "media", "diagnostic", "open", "link":
		return true
	default:
		return false
	}
}

func isStudioMacroID(id string) bool {
	return len(id) > len("macro.") && strings.HasPrefix(id, "macro.") && actionIdentifier.MatchString(id)
}

func validateMacros(catalog protocol.MacroCatalog) error {
	if catalog.Revision == 0 || catalog.Revision > maxRevision || catalog.Macros == nil || len(catalog.Macros) > protocol.MaxStudioMacros {
		return errors.New(language.T("Каталог должен содержать до 24 макросов и действующую ревизию"))
	}
	seen := map[string]bool{}
	for _, macro := range catalog.Macros {
		if !isStudioMacroID(macro.ID) || seen[macro.ID] {
			return errors.New(language.T("У каждого макроса должен быть уникальный идентификатор"))
		}
		seen[macro.ID] = true
		if strings.TrimSpace(macro.Label) != macro.Label || macro.Label == "" || !validActionText(macro.Label, 80) {
			return errors.New(language.T("Введите название макроса длиной до 80 символов"))
		}
		if macro.OnError != "stop" && macro.OnError != "continue" {
			return errors.New(language.T("Выберите поведение макроса при ошибке"))
		}
		if len(macro.Steps) == 0 || len(macro.Steps) > protocol.MaxMacroSteps {
			return errors.New(language.T("Макрос должен содержать от 1 до 8 шагов"))
		}
		totalDelay := 0
		for i, step := range macro.Steps {
			switch {
			case step.Action != nil && step.DelayMS == nil:
				if !actionIdentifier.MatchString(*step.Action) {
					return fmt.Errorf(language.T("Шаг %d должен ссылаться на разрешённое действие Bridge"), i+1)
				}
			case step.Action == nil && step.DelayMS != nil:
				if *step.DelayMS < 1 || *step.DelayMS > protocol.MaxStepDelayMS {
					return fmt.Errorf(language.T("Допустимая задержка для шага %d — от 1 до 5000 мс"), i+1)
				}
				totalDelay += *step.DelayMS
			default:
				return fmt.Errorf(language.T("Укажите действие или задержку для шага %d"), i+1)
			}
		}
		if totalDelay > protocol.MaxMacroDelayMS {
			return errors.New(language.T("Сумма задержек макроса должна быть не более 10 секунд"))
		}
	}
	return nil
}

func catalogKinds(actions []ActionInfo) map[string]string {
	kinds := make(map[string]string, len(actions))
	for _, entry := range actions {
		kinds[entry.ID] = entry.Kind
	}
	return kinds
}

func canRunMacro(macro protocol.StudioMacro, host HostAdapter, kinds map[string]string) bool {
	if _, ok := host.(macroHost); !ok || kinds[macro.ID] != "" || host.Allows(macro.ID) {
		return false
	}
	for _, step := range macro.Steps {
		if step.Action != nil && (!macroLeafKind(kinds[*step.Action]) || !host.Allows(*step.Action)) {
			return false
		}
	}
	return true
}

func (s *Server) manageMacros(client credential, m protocol.Message) (protocol.Message, *recordedAction) {
	if client.role != "studio" {
		return failure(m.RequestID, "forbidden", language.T("Редактор макросов доступен в Studio")), nil
	}
	switch m.Type {
	case "macro.list":
		if _, err := protocol.Decode[struct{}](m.Payload); err != nil {
			return failure(m.RequestID, "invalid_payload", language.T("Неверный формат запроса")), nil
		}
		return protocol.NewMessage("macro.catalog", m.RequestID, s.macros.snapshot()), nil
	case "macro.save":
		update, err := protocol.Decode[protocol.MacroCatalog](m.Payload)
		if err != nil {
			return failure(m.RequestID, "invalid_payload", language.T("Неверный формат макросов")), nil
		}
		saved, problem := s.macros.save(update, s.host)
		if problem != nil {
			return failure(m.RequestID, problem.code, problem.message), nil
		}
		s.notify(catalogUpdated)
		return protocol.NewMessage("macro.saved", m.RequestID, saved), nil
	case "macro.run":
		body, err := protocol.Decode[protocol.MacroRun](m.Payload)
		if err != nil || !isStudioMacroID(body.ID) || body.Revision == 0 || body.Revision > maxRevision {
			return failure(m.RequestID, "invalid_payload", language.T("Укажите макрос и текущую ревизию")), nil
		}
		return s.startAction(m, body.ID, body.Revision, client.revoked, nil)
	default: // macro.cancel
		return s.cancelAction(client, m, "macro.run", "macro.cancelled"), nil
	}
}

type macroStepError struct{ step int }

func (e macroStepError) Error() string {
	return fmt.Sprintf(language.T("Ошибка на шаге %d"), e.step)
}

func executeStudioMacro(ctx context.Context, macro protocol.StudioMacro, host macroHost, progress func(protocol.MacroProgress)) (ActionResult, error) {
	state := protocol.MacroProgress{Total: len(macro.Steps)}
	for index, step := range macro.Steps {
		if err := ctx.Err(); err != nil {
			return ActionResult{}, err
		}
		var err error
		if step.DelayMS != nil {
			if err := waitMacroDelay(ctx, *step.DelayMS); err != nil {
				return ActionResult{}, err
			}
		} else {
			_, err = host.ExecuteContext(ctx, *step.Action)
		}
		if ctx.Err() != nil {
			return ActionResult{}, ctx.Err()
		}
		state.Processed++
		if err != nil {
			state.Failed++
		}
		progress(state)
		if err != nil && macro.OnError == "stop" {
			return ActionResult{}, macroStepError{step: index + 1}
		}
	}
	if state.Failed > 0 {
		return ActionResult{macro.ID, fmt.Sprintf(language.T("Макрос завершён с ошибками: %d из %d шагов"), state.Failed, state.Total)}, errMacroSteps
	}
	return ActionResult{macro.ID, language.T("Макрос выполнен")}, nil
}

var errMacroSteps = errors.New("macro completed with failed steps")

func waitMacroDelay(ctx context.Context, delayMS int) error {
	timer := time.NewTimer(time.Duration(delayMS) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-timer.C:
		return ctx.Err()
	case <-ctx.Done():
		return ctx.Err()
	}
}
