package bridge

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestWindowsScriptOptionsAreOptionalAndFollowTheFileArgument(t *testing.T) {
	data, err := os.ReadFile("../../../protocol/testdata/windows-script-options.json")
	if err != nil {
		t.Fatal(err)
	}
	items, err := parseWindowsActions(data)
	if err != nil || len(items) != 4 {
		t.Fatalf("expected legacy and configured scripts, got %+v (%v)", items, err)
	}
	if timeout := windowsScriptTimeout(items[0]); timeout != 30*time.Second {
		t.Fatalf("legacy timeout changed to %s", timeout)
	}
	script := items[1]
	if windowsScriptTimeout(script) != 8*time.Second || script.CWD == nil || *script.CWD != `C:\Pocket32\Отчёты` || script.Env["POCKET32_LOCALE"] != "ru-RU" {
		t.Fatalf("script options missing: %+v", script)
	}
	want := []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-File", `C:\Pocket32\report.ps1`, "-Title", "A & B", "-Output", "отчёт.txt"}
	if args := windowsScriptArguments(*script.Path, script.Args); !slices.Equal(args, want) {
		t.Fatalf("PowerShell arguments mismatch: %q", args)
	}
}

func TestWindowsScriptOptionsRejectInvalidPathsEnvironmentAndTimeouts(t *testing.T) {
	for name, attrs := range map[string]string{
		"relative working directory": `"cwd":"reports"`,
		"network working directory":  `"cwd":"\\\\host\\share"`,
		"nul argument":               `"args":["A\u0000B"]`,
		"process execution policy":   `"env":{"psExecutionPolicyPreference":"Bypass"}`,
		"environment case collision": `"env":{"TEMP":"a","temp":"b"}`,
		"invalid environment name":   `"env":{"A=B":"value"}`,
		"nul environment value":      `"env":{"TEST":"a\u0000b"}`,
		"zero timeout":               `"timeoutMs":0`,
		"too long timeout":           `"timeoutMs":30001`,
		"fractional timeout":         `"timeoutMs":1.5`,
	} {
		t.Run(name, func(t *testing.T) {
			catalog := `{"actions":[{"id":"script.test","label":"Test","kind":"script","path":"C:\\test.ps1",` + attrs + `}]}`
			if _, err := parseWindowsActions([]byte(catalog)); err == nil {
				t.Fatal("accepted invalid script options")
			}
		})
	}
	if _, err := parseWindowsActions([]byte(`{"actions":[{"id":"open.test","label":"Test","kind":"open","url":"https://example.com","timeoutMs":1000}]}`)); err == nil {
		t.Fatal("accepted script options on an open action")
	}
}

func TestWindowsPythonScriptsUseTheRegisteredInterpreterAndPreserveArguments(t *testing.T) {
	catalog, err := os.ReadFile("../../../protocol/testdata/windows-script-options.json")
	if err != nil {
		t.Fatal(err)
	}
	items, err := parseWindowsActions(catalog)
	if err != nil || len(items) != 4 {
		t.Fatalf("load Python script: %+v (%v)", items, err)
	}
	script := items[2]
	if script.Interpreter == nil || *script.Interpreter != `C:\Tools\Python\python.exe` {
		t.Fatalf("missing Python interpreter: %+v", script)
	}
	want := []string{"-X", "utf8", "-u", `C:\Pocket32\report.py`, "-Title", "A & B", "отчёт.txt"}
	if args := windowsScriptArguments(*script.Path, script.Args); !slices.Equal(args, want) {
		t.Fatalf("Python arguments mismatch: %q", args)
	}
	for _, invalid := range []string{
		`{"kind":"script","path":"C:\\report.py"}`,
		`{"kind":"script","path":"C:\\report.py","interpreter":"python.exe"}`,
		`{"kind":"script","path":"C:\\report.py","interpreter":"C:\\Windows\\cmd.exe"}`,
		`{"kind":"script","path":"C:\\report.py","interpreter":"\\\\server\\share\\python.exe"}`,
		`{"kind":"script","path":"C:\\report.ps1","interpreter":"C:\\Python\\python.exe"}`,
		`{"kind":"application","path":"C:\\app.exe","interpreter":"C:\\Python\\python.exe"}`,
	} {
		entry := `{"actions":[{"id":"test","label":"Test",` + invalid[1:] + `]}`
		if _, err := parseWindowsActions([]byte(entry)); err == nil {
			t.Errorf("accepted invalid Python configuration: %s", invalid)
		}
	}
}

func TestWindowsBatchScriptsUseFixedShellArguments(t *testing.T) {
	catalog, err := os.ReadFile("../../../protocol/testdata/windows-script-options.json")
	if err != nil {
		t.Fatal(err)
	}
	items, err := parseWindowsActions(catalog)
	if err != nil || len(items) != 4 {
		t.Fatalf("load batch script: %+v (%v)", items, err)
	}
	script := items[3]
	command, env, err := windowsBatchInvocation(`C:\Windows\System32\cmd.exe`, *script.Path, script.Args)
	const want = `"C:\Windows\System32\cmd.exe" /D /Q /S /V:OFF /C ""%POCKET32_BATCH_0%" "%POCKET32_BATCH_1%" "%POCKET32_BATCH_2%" "%POCKET32_BATCH_3%" """`
	wantEnv := []string{`POCKET32_BATCH_0=C:\Pocket32\report & notes.CMD`, "POCKET32_BATCH_1=A & B",
		"POCKET32_BATCH_2=%TITLE%", "POCKET32_BATCH_3=!"}
	if err != nil || command != want || !slices.Equal(env, wantEnv) {
		t.Fatalf("unexpected batch invocation: %q, %q (%v)", command, env, err)
	}
	largeArgs := make([]string, maxActionArguments)
	for i := range largeArgs {
		largeArgs[i] = strings.Repeat("😀", maxArgumentChars)
	}
	if _, _, err := windowsBatchInvocation(`C:\Windows\System32\cmd.exe`, *script.Path, largeArgs); err == nil {
		t.Fatal("accepted a batch command exceeding the Windows UTF-16 limit")
	}
	for _, invalid := range []string{
		`{"actions":[{"id":"script.batch","label":"Batch","kind":"script","path":"C:\\report.bat","args":["a\"b"]}]}`,
		`{"actions":[{"id":"script.batch","label":"Batch","kind":"script","path":"C:\\report.cmd","interpreter":"C:\\Python\\python.exe"}]}`,
		`{"actions":[{"id":"app.batch","label":"Batch","kind":"application","path":"C:\\Windows\\cmd.exe","args":["/C"]}]}`,
	} {
		if _, err := parseWindowsActions([]byte(invalid)); err == nil {
			t.Errorf("accepted invalid batch configuration: %s", invalid)
		}
	}
}
