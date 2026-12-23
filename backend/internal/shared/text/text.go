// Package text limpia y valida los textos cortos que escribe una persona.
package text

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Line quita los espacios sobrantes de un nombre. Devuelve false si queda vacío, pasa de limit caracteres, no es UTF-8 o
// lleva caracteres de control: PostgreSQL puede rechazarlos.
func Line(s string, limit int) (string, bool) {
	s = strings.Join(strings.Fields(s), " ")
	return s, s != "" && utf8.ValidString(s) && utf8.RuneCountInString(s) <= limit && !strings.ContainsFunc(s, unicode.IsControl)
}
