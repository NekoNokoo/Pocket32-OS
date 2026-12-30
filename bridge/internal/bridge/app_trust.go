package bridge

import (
	"pocket32.local/pocket32/bridge/internal/language"
	"reflect"
	"slices"
	"strings"
)

// Safe for action responses. Do not send Windows paths or raw system errors.
type appFailure string

func (e appFailure) Error() string { return language.T(string(e)) }

const (
	errGrantChanged   appFailure = "[APP-01] Разрешение изменилось во время запуска. Повторите запуск из актуального профиля."
	errGrantWrite     appFailure = "[APP-02] Bridge не смог записать обновлённое разрешение на ПК."
	errLinkTarget     appFailure = "[LNK-01] Ярлык указывает на другую программу. Проверьте путь в «Изменить»."
	errLinkArgs       appFailure = "[LNK-02] Ярлык изменился, аргументы отличаются от разрешённых. Проверьте параметры запуска."
	errLinkDir        appFailure = "[LNK-03] Ярлык изменился, рабочая папка отличается от разрешённой. Проверьте параметры запуска."
	errLinkStrict     appFailure = "[LNK-04] Изменился файл ярлыка. В строгом режиме требуется повторное разрешение."
	errDraftChanged   appFailure = "[SAVE-01] Файл изменился после выбора. Откройте «Изменить» и проверьте актуальную версию."
	errStartDenied    appFailure = "[WIN-05] Windows запретила запуск программы. Проверьте её разрешения."
	errStartElevation appFailure = "[WIN-740] Программа требует повышения прав. Выберите обычный запуск без прав администратора."
	errStartInvalid   appFailure = "[WIN-193] Windows не распознала исполняемый файл."
	errStartFailed    appFailure = "[WIN-00] Windows не удалось создать процесс."

	errBinaryChanged     appFailure = "[EXE-01] EXE изменился. Откройте «Добавить приложение» → «Изменить», проверьте программу и подтвердите новую версию."
	errSignerChanged     appFailure = "[EXE-02] EXE изменился. Windows не подтвердила подпись прежним ключом. Проверьте обновление в Studio."
	errBinaryMissing     appFailure = "[EXE-03] EXE не найден. В настройках приложения выберите файл заново."
	errBinaryBusy        appFailure = "[EXE-04] EXE занят другим процессом. Дождитесь окончания обновления и повторите запуск."
	errBinaryDenied      appFailure = "[EXE-05] Windows не разрешила прочитать EXE. Проверьте доступ к файлу."
	errBinaryUnavailable appFailure = "[EXE-06] Не удалось проверить локальный EXE. Проверьте диск и путь к программе."
	errWorkingDir        appFailure = "[DIR-01] Рабочая папка недоступна. Исправьте или очистите её в параметрах запуска."
	errLinkUnavailable   appFailure = "[LNK-05] Ярлык недоступен. Проверьте файл LNK в настройках приложения."
)

func (a appGrant) acceptsBinary(digest, signer string) bool {
	return a.Digest == digest || (a.Signer != "" && signer == a.Signer && !a.Strict)
}

// A rewritten .lnk can have a new description, icon or timestamp. Never
// execute it or adopt parameters from it. Only the approved command is run.
func (a appGrant) checkTarget(current appGrant) error {
	if !strings.EqualFold(a.Path, current.Path) || !strings.EqualFold(a.Shortcut, current.Shortcut) {
		return errLinkTarget
	}
	if a.Shortcut == "" || a.LinkDigest == current.LinkDigest {
		return nil
	}
	if a.Strict {
		return errLinkStrict
	}
	if !slices.Equal(a.Args, current.Args) {
		return errLinkArgs
	}
	if !strings.EqualFold(a.WorkingDir, current.WorkingDir) {
		return errLinkDir
	}
	return nil
}

// Legacy grants can enroll only from the exact previously approved bytes.
// Never let an in-flight check overwrite edits or resurrect a revoked grant.
func (s *Server) enrollLegacy(a appGrant) (appGrant, error) {
	if a.Strict || a.Signer != "" || a.Checked {
		return a, nil
	}
	host, ok := s.host.(manualAppHost)
	if !ok {
		return a, nil
	}
	current, err := host.inspectApp(a.source())
	if err != nil {
		return a, err
	}
	if err := a.checkTarget(current); err != nil {
		return a, err
	}
	if a.Digest != current.Digest {
		return a, errBinaryChanged
	}
	s.apps.changes.Lock()
	defer s.apps.changes.Unlock()
	if saved, ok := s.approvedApp(a.ID); !ok || !reflect.DeepEqual(saved, a) {
		return a, errGrantChanged
	}
	a.Signer = current.Signer
	a.Checked = true
	if err := s.apps.set(a.ID, &a); err != nil {
		return a, errGrantWrite
	}
	return a, nil
}
