package protocol

import "testing"

func TestOptionalNestedObjectStrictDecode(t *testing.T) {
	type envelope struct {
		Icon *ImageAsset `json:"icon,omitempty"`
	}
	for _, s := range []string{`{}`, `{"icon":{"name":"x","width":1,"height":1,"bits":"AA=="}}`} {
		if _, err := Decode[envelope]([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []string{`{"icon":null}`, `{"icon":{"name":"x"}}`, `{"icon":{"name":"x","width":1,"height":1,"bits":"AA==","path":"C:"}}`} {
		if _, err := Decode[envelope]([]byte(s)); err == nil {
			t.Error(s)
		}
	}
}
