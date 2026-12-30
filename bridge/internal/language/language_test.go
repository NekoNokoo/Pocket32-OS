package language

import (
	"os"
	"strings"
	"testing"
)

func TestPack(t *testing.T) {
	f, err := os.Open("../../../languages/en/Pocket32.en.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	c := parse(f)
	if c.Strings["Панели"] != "Dashboards" {
		t.Fatal("English pack rejected")
	}
	if parse(strings.NewReader(`{"version":1,"locale":"en","strings":{"%d":"%s"}}`)).Version != 0 {
		t.Fatal("changed format accepted")
	}
}
