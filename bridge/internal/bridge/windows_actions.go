package bridge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"pocket32.local/pocket32/bridge/internal/language"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"pocket32.local/pocket32/protocol"
)

const (
	maxActionFileBytes   = 64 * 1024
	maxCatalogActions    = 64
	maxActionPathUnits   = 259
	maxActionArguments   = 16
	maxArgumentChars     = 256
	maxMacroSteps        = protocol.MaxMacroSteps
	maxStepDelayMS       = protocol.MaxStepDelayMS
	maxMacroDelayMS      = protocol.MaxMacroDelayMS
	windowsActionTimeout = 30 * time.Second
)

var actionIdentifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)

type windowsActionConfig struct {
	ID          string             `json:"id"`
	Label       string             `json:"label"`
	Kind        string             `json:"kind"`
	Path        *string            `json:"path,omitempty"`
	URL         *string            `json:"url,omitempty"`
	Args        []string           `json:"args,omitempty"`
	Steps       []windowsMacroStep `json:"steps,omitempty"`
	Command     *string            `json:"command,omitempty"`
	CWD         *string            `json:"cwd,omitempty"`
	Env         map[string]string  `json:"env,omitempty"`
	TimeoutMS   *uint32            `json:"timeoutMs,omitempty"`
	Interpreter *string            `json:"interpreter,omitempty"`
}

type windowsMacroStep = protocol.MacroStep

func loadWindowsActions(path string, optional bool) ([]windowsActionConfig, error) {
	info, err := os.Stat(path)
	if optional && errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("action catalog must be a regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxActionFileBytes+1))
	if err != nil {
		return nil, err
	}
	return parseWindowsActions(data)
}

func parseWindowsActions(data []byte) ([]windowsActionConfig, error) {
	if len(data) > maxActionFileBytes {
		return nil, errors.New("action catalog exceeds 64 KiB")
	}
	catalog, err := protocol.Decode[struct {
		Actions []windowsActionConfig `json:"actions"`
	}](data)
	if err != nil {
		return nil, fmt.Errorf("invalid action catalog: %w", err)
	}
	if len(catalog.Actions) > maxCatalogActions {
		return nil, fmt.Errorf("action catalog exceeds %d entries", maxCatalogActions)
	}
	kinds := make(map[string]string, len(catalog.Actions))
	for i, action := range catalog.Actions {
		_, seen := kinds[action.ID]
		if !actionIdentifier.MatchString(action.ID) || seen {
			return nil, fmt.Errorf("action %d must have a valid, unique id", i+1)
		}
		kinds[action.ID] = action.Kind
		if action.Label == "" || strings.TrimSpace(action.Label) != action.Label || !validActionText(action.Label, 80) {
			return nil, fmt.Errorf("action %d must have a printable label of up to 80 characters", i+1)
		}
		if action.URL != nil && action.Kind != "open" {
			return nil, fmt.Errorf("action %d may specify a URL only for open actions", i+1)
		}
		if err := validateWindowsScriptOptions(action); err != nil {
			return nil, fmt.Errorf("action %d: %w", i+1, err)
		}
		if action.Kind == "media" {
			if action.Command == nil || windowsMediaVirtualKey(*action.Command) == 0 || action.Path != nil || action.Args != nil || action.Steps != nil {
				return nil, fmt.Errorf("action %d must specify exactly one supported media command without a path, arguments or steps", i+1)
			}
			continue
		}
		if action.Command != nil {
			return nil, fmt.Errorf("action %d may specify a command only for media actions", i+1)
		}
		if action.Kind == "macro" {
			if action.Path != nil || action.Args != nil || len(action.Steps) == 0 || len(action.Steps) > maxMacroSteps {
				return nil, fmt.Errorf("action %d must specify between 1 and %d macro steps without a path or arguments", i+1, maxMacroSteps)
			}
			continue
		}
		if action.Steps != nil {
			return nil, fmt.Errorf("action %d may specify steps only for macros", i+1)
		}
		if action.Kind == "open" {
			if action.Args != nil || !validWindowsOpenTarget(action.Path, action.URL) {
				return nil, fmt.Errorf("action %d must specify one local path or HTTP(S) URL without arguments", i+1)
			}
			continue
		}
		if action.Path == nil || !validActionTarget(*action.Path, action.Kind) {
			return nil, fmt.Errorf("action %d must designate an absolute local .exe, .ps1, .py, .bat, .cmd or .lnk file for its kind", i+1)
		}
		if len(action.Args) > maxActionArguments || (action.Kind != "application" && action.Kind != "script" && action.Args != nil) {
			return nil, fmt.Errorf("action %d may specify up to %d arguments for an application or script", i+1, maxActionArguments)
		}
		for _, arg := range action.Args {
			if !validActionText(arg, maxArgumentChars) {
				return nil, fmt.Errorf("action %d has an invalid argument", i+1)
			}
		}
	}
	for i, action := range catalog.Actions {
		if action.Kind == "macro" {
			if err := validateWindowsMacroSteps(action.Steps, kinds); err != nil {
				return nil, fmt.Errorf("action %d: %w", i+1, err)
			}
		}
	}
	return catalog.Actions, nil
}

func validateWindowsMacroSteps(steps []windowsMacroStep, kinds map[string]string) error {
	totalDelay := 0
	for i, step := range steps {
		switch {
		case step.Action != nil && step.DelayMS == nil:
			if !macroLeafKind(kinds[*step.Action]) {
				return fmt.Errorf("macro step %d must reference a supported local action", i+1)
			}
		case step.Action == nil && step.DelayMS != nil:
			if *step.DelayMS <= 0 || *step.DelayMS > maxStepDelayMS {
				return fmt.Errorf("macro step %d delay must be between 1 and %d milliseconds", i+1, maxStepDelayMS)
			}
			totalDelay += *step.DelayMS
		default:
			return fmt.Errorf("macro step %d must specify exactly one action or delay", i+1)
		}
	}
	if totalDelay > maxMacroDelayMS {
		return fmt.Errorf("macro delays must total at most %d milliseconds", maxMacroDelayMS)
	}
	return nil
}

// Windows virtual-key codes for the supported media and volume controls.
func windowsMediaVirtualKey(command string) uint16 {
	switch command {
	case "play_pause":
		return 0xB3 // VK_MEDIA_PLAY_PAUSE
	case "next":
		return 0xB0 // VK_MEDIA_NEXT_TRACK
	case "previous":
		return 0xB1 // VK_MEDIA_PREV_TRACK
	case "stop":
		return 0xB2 // VK_MEDIA_STOP
	case "volume_up":
		return 0xAF // VK_VOLUME_UP
	case "volume_down":
		return 0xAE // VK_VOLUME_DOWN
	case "mute":
		return 0xAD // VK_VOLUME_MUTE
	default:
		return 0
	}
}

func executeWindowsAction(actions map[string]windowsActionConfig, id string, runLeaf func(context.Context, windowsActionConfig) (ActionResult, error)) (ActionResult, error) {
	action, ok := actions[id]
	if !ok {
		return ActionResult{}, errors.New("action is unavailable")
	}
	if action.Kind != "macro" {
		return runLeaf(context.Background(), action)
	}

	ctx, cancel := context.WithTimeout(context.Background(), windowsActionTimeout)
	defer cancel()
	for i, step := range action.Steps {
		if err := ctx.Err(); err != nil {
			return ActionResult{}, err
		}
		if step.DelayMS != nil {
			if err := waitMacroDelay(ctx, *step.DelayMS); err != nil {
				return ActionResult{}, err
			}
			continue
		}
		leaf, ok := actions[*step.Action]
		if !ok || leaf.Kind == "macro" {
			return ActionResult{}, fmt.Errorf("macro step %d action is unavailable", i+1)
		}
		if _, err := runLeaf(ctx, leaf); err != nil {
			return ActionResult{}, fmt.Errorf("macro step %d: %w", i+1, err)
		}
	}
	if err := ctx.Err(); err != nil {
		return ActionResult{}, err
	}
	return ActionResult{id, language.T("Макрос выполнен")}, nil
}

func validActionText(value string, limit int) bool {
	return utf8.RuneCountInString(value) <= limit && strings.IndexFunc(value, func(r rune) bool {
		return !unicode.IsPrint(r) || r == unicode.ReplacementChar
	}) == -1
}

func validActionTarget(path, kind string) bool {
	if len(path) < 4 || !validWindowsActionPath(path) {
		return false
	}
	name := strings.ToLower(path[strings.LastIndexByte(path, '\\')+1:])
	switch kind {
	case "application":
		switch name {
		case "cmd.exe", "powershell.exe", "powershell_ise.exe", "pwsh.exe", "cscript.exe", "wscript.exe", "mshta.exe":
			return false
		}
		return strings.HasSuffix(name, ".exe") && len(name) > len(".exe")
	case "script":
		dot := strings.LastIndexByte(name, '.')
		if dot <= 0 {
			return false
		}
		switch name[dot:] {
		case ".ps1", ".py", ".bat", ".cmd":
			return true
		}
		return false
	case "link":
		return strings.HasSuffix(name, ".lnk") && len(name) > len(".lnk")
	default:
		return false
	}
}

func validWindowsActionPath(path string) bool {
	// A drive-rooted path excludes UNC names, device namespaces and drive-relative paths.
	if len(path) < 3 || path[1:3] != `:\` || !isASCIILetter(path[0]) || !validActionText(path, maxActionPathUnits) || len(utf16.Encode([]rune(path))) > maxActionPathUnits {
		return false
	}
	if len(path) == 3 {
		return true
	}
	for _, part := range strings.Split(path[3:], `\`) {
		if part == "" || strings.ContainsAny(part, `<>:"/|?*`) ||
			strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") || reservedWindowsName(part) {
			return false
		}
	}
	return true
}

func isASCIILetter(value byte) bool {
	return value >= 'A' && value <= 'Z' || value >= 'a' && value <= 'z'
}

func reservedWindowsName(part string) bool {
	base, _, _ := strings.Cut(strings.ToUpper(part), ".")
	base = strings.TrimRight(base, " ")
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	if number, ok := strings.CutPrefix(base, "COM"); ok {
		return number != "" && strings.Contains("123456789¹²³", number) && utf8.RuneCountInString(number) == 1
	}
	if number, ok := strings.CutPrefix(base, "LPT"); ok {
		return number != "" && strings.Contains("123456789¹²³", number) && utf8.RuneCountInString(number) == 1
	}
	return false
}
