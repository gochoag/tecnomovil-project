package text

import (
	"strings"
	"testing"
)

func TestLine(t *testing.T) {
	for _, tt := range []struct {
		in, want string
		ok       bool
	}{
		{"Ñandú", "Ñandú", true},
		{" María \t José\n", "María José", true},
		{strings.Repeat("ñ", 10), strings.Repeat("ñ", 10), true},
		{strings.Repeat("ñ", 11), strings.Repeat("ñ", 11), false},
		// Los espacios sobrantes no cuentan para el límite.
		{"  ñññññ     ññññ  ", "ñññññ ññññ", true},
		{"", "", false},
		{" \t\n ", "", false},
		{"Ma\x00ría", "Ma\x00ría", false},
		{"Mar\xffa", "Mar\xffa", false},
	} {
		if got, ok := Line(tt.in, 10); got != tt.want || ok != tt.ok {
			t.Errorf("Line(%q) = %q, %v; se esperaba %q, %v", tt.in, got, ok, tt.want, tt.ok)
		}
	}
}
