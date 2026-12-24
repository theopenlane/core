package vulnintel

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
	"osv.dev/bindings/go/osvdev"
)

const osvAdvisory = `{
	"id": "GHSA-253c-mchw-3w2r",
	"summary": "Regular expression denial of service in zod",
	"details": "The emoji validator backtracks exponentially.",
	"published": "2026-10-21T17:59:27Z",
	"severity": [
		{"type": "CVSS_V4", "score": "CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:N/VC:N/VI:N/VA:L/SC:N/SI:N/SA:N"},
		{"type": "CVSS_V3", "score": "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:N/I:N/A:L"}
	],
	"references": [{"type": "ADVISORY", "url": "https://github.com/advisories/GHSA-253c-mchw-3w2r"}],
	"affected": [{"ranges": [{"type": "SEMVER", "events": [{"introduced": "0"}, {"fixed": "3.25.2"}]}]}]
}`

func newTestOSVClient(t *testing.T, handler http.Handler) *osvClient {
	t.Helper()

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	client, err := newOSVClient()
	assert.NilError(t, err)

	client.client.BaseHostURL = server.URL
	client.client.HTTPClient = server.Client()
	client.client.Config.MaxRetryAttempts = 1

	return client
}

func serveOSVAdvisory(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != osvdev.GetEndpoint+"/GHSA-253c-mchw-3w2r" {
		w.WriteHeader(http.StatusNotFound)

		return
	}

	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(osvAdvisory))
}

func serveOSVFailure(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusInternalServerError)
}

type osvPathRecorder struct {
	paths []string
}

func (r *osvPathRecorder) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.paths = append(r.paths, req.URL.Path)
	w.WriteHeader(http.StatusNotFound)
}

func TestOSVFetch(t *testing.T) {
	client := newTestOSVClient(t, http.HandlerFunc(serveOSVAdvisory))

	vuln, found, err := client.fetch(context.Background(), "GHSA-253c-mchw-3w2r")
	assert.NilError(t, err)
	assert.Check(t, found)

	record := recordFromOSV(vuln)
	assert.Check(t, is.Equal("Regular expression denial of service in zod", record.Summary))
	assert.Check(t, is.Equal("CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:N/VC:N/VI:N/VA:L/SC:N/SI:N/SA:N", record.vector(0)))
	assert.Check(t, is.Equal(time.Date(2026, 10, 21, 17, 59, 27, 0, time.UTC), record.publishedAt()))
	assert.Check(t, is.DeepEqual([]string{"https://osv.dev/vulnerability/GHSA-253c-mchw-3w2r", "https://github.com/advisories/GHSA-253c-mchw-3w2r"}, record.referenceURLs()))

	_, found, err = client.fetch(context.Background(), "AIKIDO-2026-161437")
	assert.NilError(t, err)
	assert.Check(t, !found)
}

func TestOSVFetchFailure(t *testing.T) {
	client := newTestOSVClient(t, http.HandlerFunc(serveOSVFailure))

	_, _, err := client.fetch(context.Background(), "CVE-2026-1")
	assert.Check(t, is.ErrorIs(err, ErrOSVRequest))
}

func TestOSVFetchSendsID(t *testing.T) {
	recorder := &osvPathRecorder{}
	client := newTestOSVClient(t, recorder)

	_, found, err := client.fetch(context.Background(), " CVE-2026-23864 ")
	assert.NilError(t, err)
	assert.Check(t, !found)
	assert.Check(t, is.DeepEqual([]string{osvdev.GetEndpoint + "/CVE-2026-23864"}, recorder.paths))
}

func TestOSVVectorFallsBackToV3(t *testing.T) {
	record := osvRecord{Severity: []osvSeverity{{Type: severityCVSSV3, Score: "CVSS:3.1/AV:N"}}}

	assert.Check(t, is.Equal("CVSS:3.1/AV:N", record.vector(0)))
}

func TestBaseScore(t *testing.T) {
	testCases := []struct {
		name   string
		vector string
		score  float64
		ok     bool
	}{
		{name: "cvss 3.1 critical", vector: "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H", score: 9.8, ok: true},
		{name: "cvss 3.1 medium", vector: "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:N/I:N/A:L", score: 5.3, ok: true},
		{name: "cvss 3.0", vector: "CVSS:3.0/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H", score: 9.8, ok: true},
		{name: "cvss 4.0", vector: "CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:N/VC:H/VI:H/VA:H/SC:N/SI:N/SA:N", score: 9.3, ok: true},
		{name: "cvss 3.1 invalid metric", vector: "CVSS:3.1/AV:X/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H"},
		{name: "cvss 4.0 missing metrics", vector: "CVSS:4.0/AV:N"},
		{name: "cvss 2 unsupported", vector: "AV:N/AC:L/Au:N/C:P/I:P/A:P"},
		{name: "non cvss severity", vector: "low"},
		{name: "empty", vector: ""},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			score, ok := baseScore(tc.vector)
			assert.Check(t, is.Equal(tc.ok, ok))
			assert.Check(t, is.Equal(tc.score, score))
		})
	}
}

func TestOSVVectorMatchesScore(t *testing.T) {
	v3 := "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:N/I:N/A:L"
	v4 := "CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:N/VC:N/VI:N/VA:L/SC:N/SI:N/SA:N"
	record := osvRecord{Severity: []osvSeverity{{Type: severityCVSSV4, Score: v4}, {Type: severityCVSSV3, Score: v3}}}

	v4Score, ok := baseScore(v4)
	assert.Check(t, ok)

	assert.Check(t, is.Equal(v3, record.vector(5.3)))
	assert.Check(t, is.Equal(v4, record.vector(v4Score)))
	assert.Check(t, is.Equal(v4, record.vector(0)))
	assert.Check(t, is.Equal(v4, record.vector(1.1)))
}
