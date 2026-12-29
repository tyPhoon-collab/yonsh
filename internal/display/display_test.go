package display

import (
	"testing"
)

func TestNormalizeAcrossWrites(t *testing.T) {
	var d Buffer
	for _, s := range []string{"\x1b", "[31", "mA\r", "\nB\r", "C\x1b]title\x1b", "\\D"} {
		d.Write([]byte(s))
	}
	if d.body.String() != "A\nB\nCD" {
		t.Fatal(d.body.String())
	}
}
