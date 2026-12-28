package vulnintel

import (
	"regexp"
	"strings"
)

// maxAdvisoryIDLength bounds the advisory ids looked up
const maxAdvisoryIDLength = 128

// advisoryIDPattern matches OSV identifiers such as CVE-2026-1, GHSA-xxxx-xxxx-xxxx, PYSEC-2026-1 or ALSA-2022:0001
var advisoryIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]*$`)

// advisoryID trims the provider's advisory id, false when it is not a well-formed OSV identifier
func advisoryID(rawID string) (string, bool) {
	id := strings.TrimSpace(rawID)

	return id, len(id) <= maxAdvisoryIDLength && advisoryIDPattern.MatchString(id)
}
