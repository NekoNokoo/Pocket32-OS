package protocol

import (
	"os"
	"strings"
	"testing"
)

func TestDictello(t *testing.T) {
	b, err := os.ReadFile("testdata/dictello.json")
	if err != nil {
		t.Fatal(err)
	}
	for i, s := range []string{string(b), strings.Replace(string(b), "110", "0", 1), strings.Replace(string(b), "black", "other", 1), strings.Replace(string(b), ":3,", ":2,", 1)} {
		p, e := Decode[Profile]([]byte(s))
		if e == nil {
			e = Validate(p)
		}
		if (e == nil) != (i == 0) {
			t.Fatalf("case %d: %v", i, e)
		}
	}
}
