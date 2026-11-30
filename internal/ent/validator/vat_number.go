package validator

import (
	"regexp"
	"strings"

	"github.com/theopenlane/utils/rout"
)

var vatPatterns = map[string]*regexp.Regexp{
	"AT": regexp.MustCompile(`U[A-Z0-9]{8}`),
	"BE": regexp.MustCompile(`(0[0-9]{9}|[0-9]{10})`),
	"BG": regexp.MustCompile(`[0-9]{9,10}`),
	"CH": regexp.MustCompile(`(?:E(?:-| )[0-9]{3}(?:\.| )[0-9]{3}(?:\.| )[0-9]{3}( MWST)?|E[0-9]{9}(?:MWST)?)`),
	"CY": regexp.MustCompile(`[0-9]{8}[A-Z]`),
	"CZ": regexp.MustCompile(`[0-9]{8,10}`),
	"DE": regexp.MustCompile(`[0-9]{9}`),
	"DK": regexp.MustCompile(`[0-9]{8}`),
	"EE": regexp.MustCompile(`[0-9]{9}`),
	"EL": regexp.MustCompile(`[0-9]{9}`),
	"ES": regexp.MustCompile(`[A-Z][0-9]{7}[A-Z]|[0-9]{8}[A-Z]|[A-Z][0-9]{8}`),
	"FI": regexp.MustCompile(`[0-9]{8}`),
	"FR": regexp.MustCompile(`([A-Z]{2}|[0-9]{2})[0-9]{9}`),
	"GB": regexp.MustCompile(`[0-9]{9}|[0-9]{12}|(GD|HA)[0-9]{3}`),
	"HR": regexp.MustCompile(`[0-9]{11}`),
	"HU": regexp.MustCompile(`[0-9]{8}`),
	"IE": regexp.MustCompile(`[A-Z0-9]{7}[A-Z]|[A-Z0-9]{7}[A-W][A-I]`),
	"IT": regexp.MustCompile(`[0-9]{11}`),
	"LT": regexp.MustCompile(`([0-9]{9}|[0-9]{12})`),
	"LU": regexp.MustCompile(`[0-9]{8}`),
	"LV": regexp.MustCompile(`[0-9]{11}`),
	"MT": regexp.MustCompile(`[0-9]{8}`),
	"NL": regexp.MustCompile(`[0-9]{9}B[0-9]{2}`),
	"PL": regexp.MustCompile(`[0-9]{10}`),
	"PT": regexp.MustCompile(`[0-9]{9}`),
	"RO": regexp.MustCompile(`[0-9]{2,10}`),
	"SE": regexp.MustCompile(`[0-9]{12}`),
	"SI": regexp.MustCompile(`[0-9]{8}`),
	"SK": regexp.MustCompile(`[0-9]{10}`),
}

// ValidateVAT validates the provided vat number.
// adapted from https://github.com/dannyvankooten/vat/blob/2a35151b7968c2cd3bf2cc2314e6ad4684d19591/numbers.go#L45-L90
// to compile regexp only once
func ValidateVAT() func(n string) error {
	return func(n string) error {
		if n == "" {
			return nil
		}

		if len(n) < 3 { //nolint:mnd
			return rout.InvalidField("vat_number")
		}

		n = strings.ToUpper(n)
		pattern, ok := vatPatterns[n[0:2]]
		if !ok {
			return rout.InvalidField("vat_number")
		}

		if !pattern.MatchString(n[2:]) {
			return rout.InvalidField("vat_number")
		}

		return nil
	}
}
