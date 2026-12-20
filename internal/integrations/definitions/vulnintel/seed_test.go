package vulnintel

import (
	"archive/zip"
	"slices"
	"testing"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

func TestCompareSeedOrder(t *testing.T) {
	ecosystems := []string{"Wolfi", "npm", "AlmaLinux", "Go", "Debian", "PyPI"}

	slices.SortFunc(ecosystems, compareSeedOrder)

	assert.Check(t, is.DeepEqual(ecosystems, []string{"Go", "PyPI", "npm", "AlmaLinux", "Debian", "Wolfi"}))
}

func TestCompareSeedOrderPairs(t *testing.T) {
	testCases := []struct {
		name string
		a, b string
		less bool
		same bool
	}{
		{name: "both prioritized in list order", a: "Go", b: "PyPI", less: true},
		{name: "both prioritized reversed", a: "PyPI", b: "Go"},
		{name: "prioritized before the rest", a: "SwiftURL", b: "AlmaLinux", less: true},
		{name: "rest after prioritized", a: "AlmaLinux", b: "SwiftURL"},
		{name: "rest alphabetical", a: "AlmaLinux", b: "Debian", less: true},
		{name: "same ecosystem", a: "Go", b: "Go", same: true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := compareSeedOrder(tc.a, tc.b)

			switch {
			case tc.same:
				assert.Check(t, is.Equal(got, 0))
			case tc.less:
				assert.Check(t, got < 0)
			default:
				assert.Check(t, got > 0)
			}
		})
	}
}

func TestCompareArchiveFiles(t *testing.T) {
	files := []*zip.File{archiveFile("PYSEC-2.json"), archiveFile("GHSA-1.json"), archiveFile("CVE-3.json")}

	slices.SortFunc(files, compareArchiveFiles)

	names := make([]string, 0, len(files))
	for _, file := range files {
		names = append(names, file.Name)
	}

	assert.Check(t, is.DeepEqual(names, []string{"CVE-3.json", "GHSA-1.json", "PYSEC-2.json"}))
	assert.Check(t, is.Equal(compareArchiveFiles(archiveFile("a.json"), archiveFile("a.json")), 0))
}

func archiveFile(name string) *zip.File {
	return &zip.File{FileHeader: zip.FileHeader{Name: name}}
}
