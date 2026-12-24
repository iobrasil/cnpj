// Package identifier validates numeric and alphanumeric CNPJ identifiers.
package identifier

import (
	"errors"
	"strings"
)

var errInvalid = errors.New("CNPJ inválido")

// Normalize accepts a compact CNPJ or the Receita mask, with optional DV hyphen.
// ASCII case is normalized before validating the two numeric check digits.
func Normalize(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if len(s) == 17 || len(s) == 18 {
		if s[2] != '.' || s[6] != '.' || s[10] != '/' || (len(s) == 18 && s[15] != '-') {
			return "", errInvalid
		}
		s = s[:2] + s[3:6] + s[7:10] + s[11:15] + s[len(s)-2:]
	}
	if len(s) != 14 || s == "00000000000000" || !alphanumeric(s[:12]) {
		return "", errInvalid
	}
	s = strings.ToUpper(s[:12]) + s[12:]
	if s[12] != digit(s[:12]) || s[13] != digit(s[:13]) {
		return "", errInvalid
	}
	return s, nil
}

// Root validates the eight-character key available in company files without DV.
func Root(raw string) (string, error) {
	if len(raw) != 8 || !alphanumeric(raw) {
		return "", errInvalid
	}
	return strings.ToUpper(raw), nil
}

func alphanumeric(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z') {
			return false
		}
	}
	return true
}

// Receita Federal, Manual de Cálculo do DV: ASCII - 48, weights 2..9 from the right.
func digit(s string) byte {
	sum := 0
	for i := range len(s) {
		sum += int(s[len(s)-1-i]-'0') * (2 + i%8)
	}
	if sum%11 < 2 {
		return '0'
	}
	return '0' + byte(11-sum%11)
}
