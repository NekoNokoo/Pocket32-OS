package protocol

import (
	"encoding/json"
	"testing"
)

func TestDesktopPanel(t *testing.T) {
	for _, s := range []string{`{"panel":"shell"}`, `{"panel":"setup","path":"D:"}`, `{}`} {
		if _, err := ParseDesktopPanel(json.RawMessage(s)); err == nil {
			t.Fatal(s)
		}
	}
	if _, err := ParseDesktopPanel(json.RawMessage(`{"panel":"setup"}`)); err != nil {
		t.Fatal(err)
	}
}
