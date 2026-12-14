//go:build cli

package sharelink

import (
	"bytes"
	"context"
	_ "embed"
	"image"
	"image/color"
	"image/png"
	"math"

	"github.com/99designs/gqlgen/graphql"
	"github.com/samber/lo"

	"github.com/theopenlane/core/v2/pkg/objects/storage"
	"github.com/theopenlane/go-client/graphclient"
)

// policyDocument is the pdf test file
//
//go:embed testdata/hiring-policy.pdf
var policyDocument []byte

const (
	// textFixture is the small plain text test file
	textFixture = "text"
	// imageFixture is the png test file, a type the worker may render inline
	imageFixture = "image"
	// pdfFixture is the pdf test file, a document the worker may render inline
	pdfFixture = "pdf"
	// largeFixture is the multi megabyte test file used for ranged downloads
	largeFixture = "large"

	// fixturePrefix starts the name of every generated test file
	fixturePrefix = "sharelink-"
	// largeFixtureLine is the line repeated to fill the large test file
	largeFixtureLine = "openlane share link scenario large file line\n"
	// largeFixtureSize is the approximate size of the large test file
	largeFixtureSize = 5 << 20
	// imageFixtureSide is the width and height of the png test file in pixels
	imageFixtureSide = 32
	// imageFixtureStep spreads the pixel index across the color range
	imageFixtureStep = 8
	// imageFixtureBlue is the constant blue channel of the png test file
	imageFixtureBlue = 128
)

// fixture is a generated test file and the file record its upload produced
type fixture struct {
	// name is the file name the fixture is uploaded with
	name string
	// content is the bytes uploaded
	content []byte
	// id is the id of the file record
	id string
	// contentType is the content type the api detected, which is the one the worker serves
	contentType string
}

// newFixtures generates the test files for a run, named after it so repeated runs stay distinguishable
func newFixtures(runID string) (map[string]*fixture, error) {
	picture := image.NewRGBA(image.Rect(0, 0, imageFixtureSide, imageFixtureSide))

	for x := range imageFixtureSide {
		for y := range imageFixtureSide {
			picture.Set(x, y, color.RGBA{R: uint8(x * imageFixtureStep), G: uint8(y * imageFixtureStep), B: imageFixtureBlue, A: math.MaxUint8}) //nolint:gosec
		}
	}

	var encoded bytes.Buffer
	if err := png.Encode(&encoded, picture); err != nil {
		return nil, err
	}

	return map[string]*fixture{
		textFixture:  {name: fixturePrefix + runID + "-text.txt", content: []byte("openlane share link scenario " + runID + "\n")},
		imageFixture: {name: fixturePrefix + runID + "-image.png", content: encoded.Bytes()},
		pdfFixture:   {name: fixturePrefix + runID + "-policy.pdf", content: policyDocument},
		largeFixture: {name: fixturePrefix + runID + "-large.txt", content: bytes.Repeat([]byte(largeFixtureLine), largeFixtureSize/len(largeFixtureLine))},
	}, nil
}

// upload stores the test files as the attachments of one evidence and records the file each one became
func (r *runner) upload(ctx context.Context) error {
	fixtures := lo.Values(r.files)
	uploads := make([]*graphql.Upload, 0, len(fixtures))

	for _, f := range fixtures {
		contentType, err := storage.DetectContentType(bytes.NewReader(f.content))
		if err != nil {
			return err
		}

		uploads = append(uploads, &graphql.Upload{
			File:        bytes.NewReader(f.content),
			Filename:    f.name,
			Size:        int64(len(f.content)),
			ContentType: contentType,
		})
	}

	created, err := r.client.CreateEvidence(ctx, graphclient.CreateEvidenceInput{Name: "share link scenarios " + r.runID}, uploads)
	if err != nil {
		return err
	}

	r.evidenceID = created.CreateEvidence.Evidence.ID

	byName := lo.KeyBy(fixtures, func(f *fixture) string { return f.name })

	for _, edge := range created.CreateEvidence.Evidence.Files.Edges {
		stored, err := r.client.GetFileByID(ctx, edge.Node.ID)
		if err != nil {
			return err
		}

		f, ok := byName[stored.File.ProvidedFileName]
		if !ok {
			return ErrFixtureNotUploaded
		}

		f.id = stored.File.ID
		f.contentType = stored.File.DetectedContentType
	}

	if lo.SomeBy(fixtures, func(f *fixture) bool { return f.id == "" }) {
		return ErrFixtureNotUploaded
	}

	return nil
}
