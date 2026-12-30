package bridge

import (
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	maxScriptEnvVariables  = 32
	maxScriptEnvNameRunes  = 128
	maxScriptEnvValueBytes = 4096
	maxWindowsBatchLine    = 8191
)

func validateWindowsScriptOptions(action windowsActionConfig) error {
	if err := validateWindowsScriptInterpreter(action.Kind, action.Path, action.Interpreter); err != nil {
		return err
	}
	if action.Kind != "script" {
		if action.CWD != nil || action.Env != nil || action.TimeoutMS != nil {
			return errors.New("cwd, env and timeoutMs are supported only for scripts")
		}
		return nil
	}
	if action.Path != nil && isWindowsBatchScript(*action.Path) {
		if err := validateWindowsBatchArguments(*action.Path, action.Args); err != nil {
			return err
		}
	}
	if action.CWD != nil && !validWindowsOpenPath(*action.CWD) {
		return errors.New("script working directory must be an absolute local path")
	}
	if action.TimeoutMS != nil && (*action.TimeoutMS == 0 || time.Duration(*action.TimeoutMS)*time.Millisecond > windowsActionTimeout) {
		return errors.New("script timeoutMs must be between 1 and 30000")
	}
	if len(action.Env) > maxScriptEnvVariables {
		return errors.New("script environment exceeds the variable limit")
	}
	seen := make(map[string]struct{}, len(action.Env))
	for name, value := range action.Env {
		key := strings.ToLower(name)
		if name == "" || strings.TrimSpace(name) != name || strings.ContainsRune(name, '=') ||
			!validActionText(name, maxScriptEnvNameRunes) || key == "psexecutionpolicypreference" {
			return errors.New("invalid script environment variable name")
		}
		if _, duplicate := seen[key]; duplicate {
			return errors.New("duplicate script environment variable name")
		}
		seen[key] = struct{}{}
		if len(value) > maxScriptEnvValueBytes || !utf8.ValidString(value) || strings.ContainsRune(value, '\x00') {
			return errors.New("invalid script environment variable value")
		}
	}
	return nil
}

func isPythonScript(path string) bool {
	return strings.HasSuffix(strings.ToLower(path), ".py")
}

func isWindowsBatchScript(path string) bool {
	lower := strings.ToLower(path)
	return strings.HasSuffix(lower, ".bat") || strings.HasSuffix(lower, ".cmd")
}

func validateWindowsBatchArguments(target string, args []string) error {
	values := append([]string{target}, args...)
	length := 3*len(values) - 1
	for _, value := range values {
		if strings.ContainsAny(value, "\"\r\n") {
			return errors.New("batch paths and arguments cannot contain quotes or line breaks")
		}
		length += len(utf16.Encode([]rune(value)))
	}
	if length > maxWindowsBatchLine {
		return errors.New("batch invocation exceeds the Windows command line limit")
	}
	return nil
}

func windowsBatchInvocation(program, target string, args []string) (commandLine string, env []string, err error) {
	if err := validateWindowsBatchArguments(target, args); err != nil {
		return "", nil, err
	}
	values := append([]string{target}, args...)
	parts := make([]string, len(values))
	for i, value := range values {
		if value == "" {
			parts[i] = `""`
			continue
		}
		name := "POCKET32_BATCH_" + strconv.Itoa(i)
		parts[i] = `"%` + name + `%"`
		env = append(env, name+"="+value)
	}
	// Each variable is expanded once inside quotes, preserving embedded percent signs.
	return `"` + program + `" /D /Q /S /V:OFF /C "` + strings.Join(parts, " ") + `"`, env, nil
}

func validWindowsPythonInterpreter(path string) bool {
	if !validActionTarget(path, "application") {
		return false
	}
	name := path[strings.LastIndexByte(path, '\\')+1:]
	return strings.EqualFold(name, "python.exe") || strings.EqualFold(name, "python3.exe")
}

func validateWindowsScriptInterpreter(kind string, path, interpreter *string) error {
	if kind == "script" && path != nil && isPythonScript(*path) {
		if interpreter == nil || !validWindowsPythonInterpreter(*interpreter) {
			return errors.New("Python scripts require an absolute local path to python.exe or python3.exe")
		}
	} else if interpreter != nil {
		return errors.New("interpreter is supported only for .py scripts")
	}
	return nil
}

func windowsScriptTimeout(action windowsActionConfig) time.Duration {
	if action.TimeoutMS != nil {
		return time.Duration(*action.TimeoutMS) * time.Millisecond
	}
	return windowsActionTimeout
}

func windowsScriptArguments(target string, args []string) []string {
	if isPythonScript(target) {
		return append([]string{"-X", "utf8", "-u", target}, args...)
	}
	return append([]string{"-NoLogo", "-NoProfile", "-NonInteractive", "-File", target}, args...)
}
