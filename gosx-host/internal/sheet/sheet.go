// Package sheet handles spreadsheet-bound text for local CSV exports.
package sheet

import (
	"strings"
	"unicode"
)

// Text escapes user-supplied text that a spreadsheet might interpret as a formula.
func Text(s string) string {
	value := strings.TrimLeftFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || r == '\ufeff' })
	if value != "" && strings.ContainsAny(value[:1], "=+-@") {
		return "'" + s
	}
	return s
}
