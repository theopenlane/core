package vulnintel

import (
	"testing"
	"time"

	"github.com/ossf/osv-schema/bindings/go/osvschema"
	"google.golang.org/protobuf/encoding/protojson"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/generated"
)

func testAdvisory(t *testing.T) osvRecord {
	t.Helper()

	var vuln osvschema.Vulnerability
	assert.NilError(t, protojson.Unmarshal([]byte(osvAdvisory), &vuln))

	return recordFromOSV(&vuln)
}

func TestAdvisoryUpdateFillsEmptyFields(t *testing.T) {
	update := generated.NewClient().Vulnerability.UpdateOneID("vuln-1")
	vuln := &generated.Vulnerability{ID: "vuln-1"}

	update, changed := advisoryUpdate(update, vuln, testAdvisory(t))
	assert.Check(t, changed)

	mutation := update.Mutation()

	summary, _ := mutation.Summary()
	description, _ := mutation.Description()
	vector, _ := mutation.Vector()
	published, _ := mutation.PublishedAt()
	references, _ := mutation.References()

	assert.Check(t, is.Equal("Regular expression denial of service in zod", summary))
	assert.Check(t, is.Equal("The emoji validator backtracks exponentially.", description))
	assert.Check(t, is.Equal("CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:N/VC:N/VI:N/VA:L/SC:N/SI:N/SA:N", vector))
	assert.Check(t, is.Equal(models.DateTime(time.Date(2026, 10, 21, 17, 59, 27, 0, time.UTC)), published))
	assert.Check(t, is.DeepEqual([]string{
		"https://osv.dev/vulnerability/GHSA-253c-mchw-3w2r",
		"https://github.com/advisories/GHSA-253c-mchw-3w2r",
	}, references))
}

func TestAdvisoryUpdateKeepsProviderFields(t *testing.T) {
	published := models.DateTime(time.Date(2026, 1, 27, 0, 0, 0, 0, time.UTC))
	vuln := &generated.Vulnerability{
		ID:                  "vuln-1",
		Summary:             "Attacker can trigger DOS-attack via regex",
		Description:         "Aikido tldr",
		Vector:              "CVSS:3.1/AV:L",
		FirstPatchedVersion: "3.25.1",
		PublishedAt:         &published,
		References:          []string{"https://intel.aikido.dev/cve/GHSA-253c-mchw-3w2r"},
	}

	_, changed := advisoryUpdate(generated.NewClient().Vulnerability.UpdateOneID("vuln-1"), vuln, testAdvisory(t))
	assert.Check(t, !changed)
	assert.Check(t, enriched(vuln))

	vuln.Vector = ""
	assert.Check(t, !enriched(vuln))
}

func TestOSVEnricherKey(t *testing.T) {
	e := &osvEnricher{}

	key, ok := e.Key(&generated.Vulnerability{ID: "vuln-1", CveID: "GHSA-253c-mchw-3w2r"})
	assert.Check(t, ok)
	assert.Check(t, is.Equal("GHSA-253c-mchw-3w2r", key))

	_, ok = e.Key(&generated.Vulnerability{ID: "vuln-1"})
	assert.Check(t, !ok)

	published := models.DateTime(time.Date(2026, 1, 27, 0, 0, 0, 0, time.UTC))
	_, ok = e.Key(&generated.Vulnerability{
		ID:          "vuln-1",
		CveID:       "GHSA-253c-mchw-3w2r",
		Summary:     "summary",
		Description: "description",
		Vector:      "CVSS:3.1/AV:L",
		PublishedAt: &published,
		References:  []string{"https://example.com"},
	})
	assert.Check(t, !ok, "an enriched vulnerability needs no lookup")
}

func TestAdvisoryID(t *testing.T) {
	id, ok := advisoryID(" GHSA-253c-mchw-3w2r ")
	assert.Check(t, ok)
	assert.Check(t, is.Equal("GHSA-253c-mchw-3w2r", id))

	_, ok = advisoryID("ALSA-2022:0001")
	assert.Check(t, ok)

	for _, rawID := range []string{"", "a/b", ".hidden", "CVE 2026", "CVE-2026-1?x"} {
		_, ok := advisoryID(rawID)
		assert.Check(t, !ok, rawID)
	}
}
