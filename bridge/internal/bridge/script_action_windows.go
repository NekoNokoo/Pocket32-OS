//go:build windows

package bridge

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"pocket32.local/pocket32/bridge/internal/language"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

func resolveWindowsScriptDirectory(path string) (string, error) {
	directory, info, err := resolveWindowsLocalPath(path)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("script working directory must be a folder")
	}
	return directory, nil
}

func executeWindowsScript(parent context.Context, program, target string, action windowsActionConfig, report *scriptReport) (ActionResult, error) {
	ctx, cancel := context.WithTimeout(parent, windowsScriptTimeout(action))
	defer cancel()
	directory := filepath.Dir(target)
	if action.CWD != nil {
		resolved, err := resolveWindowsScriptDirectory(*action.CWD)
		if err != nil {
			return ActionResult{}, err
		}
		if !strings.EqualFold(resolved, *action.CWD) {
			return ActionResult{}, errors.New("script working directory has changed since startup")
		}
		directory = resolved
	}
	cmd := exec.CommandContext(ctx, program)
	cmd.Dir = directory
	if len(action.Env) != 0 {
		cmd.Env = cmd.Environ()
		for name, value := range action.Env {
			cmd.Env = append(cmd.Env, name+"="+value)
		}
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if isWindowsBatchScript(target) {
		line, env, err := windowsBatchInvocation(program, target, action.Args)
		if err != nil {
			return ActionResult{}, err
		}
		cmd.SysProcAttr.CmdLine = line
		cmd.Env = append(cmd.Environ(), env...)
	} else {
		cmd.Args = append(cmd.Args, windowsScriptArguments(target, action.Args)...)
	}
	var stdout, stderr scriptOutputBuffer
	if report != nil {
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		// A descendant may keep inherited pipe handles open after the script exits.
		cmd.WaitDelay = 500 * time.Millisecond
	}
	err := cmd.Run()
	if report != nil {
		report.Stdout = scriptOutputText(stdout.data.Bytes(), decodeWindowsScriptOutput)
		report.Stderr = scriptOutputText(stderr.data.Bytes(), decodeWindowsScriptOutput)
		report.Truncated = stdout.truncated || stderr.truncated || errors.Is(err, exec.ErrWaitDelay)
		if cmd.ProcessState != nil && ctx.Err() == nil {
			if code := cmd.ProcessState.ExitCode(); code >= 0 {
				report.ExitCode = &code
			}
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			return ActionResult{}, ctx.Err()
		}
		if !errors.Is(err, exec.ErrWaitDelay) {
			return ActionResult{}, err
		}
	}
	return ActionResult{action.ID, language.T("Сценарий завершён")}, nil
}

func decodeWindowsScriptOutput(data []byte) string {
	codePage, _ := windows.GetConsoleOutputCP()
	if codePage == 0 {
		const cpOEM = 1
		codePage = cpOEM
	}
	units := make([]uint16, len(data))
	written, err := windows.MultiByteToWideChar(codePage, 0, &data[0], int32(len(data)), &units[0], int32(len(units)))
	if err != nil {
		return strings.ToValidUTF8(string(data), "\uFFFD")
	}
	return string(utf16.Decode(units[:written]))
}
