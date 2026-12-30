package bridge

import (
	"errors"
	"log"
	"pocket32.local/pocket32/bridge/internal/language"

	"pocket32.local/pocket32/protocol"
)

func (s *Server) handleProfiles(client credential, m protocol.Message) protocol.Message {
	if client.role != "studio" {
		return failure(m.RequestID, "forbidden", language.T("Библиотека профилей доступна в Studio"))
	}
	switch m.Type {
	case "profile.list":
		if _, err := protocol.Decode[struct{}](m.Payload); err != nil {
			return failure(m.RequestID, "invalid_payload", language.T("Неверный формат запроса"))
		}
		return protocol.NewMessage("profile.catalog", m.RequestID, s.store.ListProfiles())
	case "profile.validate":
		profile, err := protocol.Decode[protocol.Profile](m.Payload)
		if err != nil {
			return failure(m.RequestID, "invalid_payload", language.T("Неверный формат профиля"))
		}
		if err := validateStoredProfile(profile); err != nil {
			return profileFailure(m.RequestID, err)
		}
		return protocol.NewMessage("profile.validated", m.RequestID, profile)
	default:
		request, err := protocol.Decode[struct {
			ID       string `json:"id"`
			Revision uint64 `json:"revision"`
		}](m.Payload)
		if err != nil || request.ID == "" {
			return failure(m.RequestID, "invalid_payload", language.T("Укажите профиль и текущую ревизию"))
		}
		if m.Type == "profile.activate" {
			saved, err := s.store.ActivateProfile(request.Revision, request.ID)
			return s.profileResult(m.RequestID, saved, err)
		}
		saved, err := s.store.DeleteProfile(request.Revision, request.ID)
		return s.profileResult(m.RequestID, saved, err)
	}
}

func (s *Server) profileResult(id string, saved Record, err error) protocol.Message {
	if err != nil {
		return profileFailure(id, err)
	}
	s.notify(profileUpdated)
	return protocol.NewMessage("profile.saved", id, saved)
}

func profileFailure(id string, err error) protocol.Message {
	switch {
	case errors.Is(err, errConflict):
		return failure(id, "conflict", language.T("Профиль изменился. Загрузите текущую версию из Bridge."))
	case errors.Is(err, errInvalidProfile):
		return failure(id, "invalid_profile", err.Error())
	case errors.Is(err, errRecordTooLarge):
		return failure(id, "profile_too_large", language.T("Профиль слишком большой. Уменьшите число виджетов или длину подписей."))
	case errors.Is(err, errProfileMissing):
		return failure(id, "profile_missing", language.T("Профиль уже отсутствует в библиотеке"))
	case errors.Is(err, errActiveProfile):
		return failure(id, "active_profile", language.T("Сначала активируйте другой профиль"))
	case errors.Is(err, errLibraryFull):
		return failure(id, "library_full", language.T("В библиотеке уже 16 профилей. Удалите неактивный профиль."))
	default:
		log.Printf("profile.write error=%v", err)
		return failure(id, "storage_error", language.T("Bridge не смог сохранить профиль"))
	}
}
