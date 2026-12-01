package hooks

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	storagetypes "github.com/theopenlane/core/common/storagetypes"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/interceptors"
	"github.com/theopenlane/core/v2/pkg/pdftext/pdftest"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

var (
	conf = model.NewDefaultConfiguration()
)

func TestCreateAttestationCertificate(t *testing.T) {
	data := &signedNDADocumentData{
		SignatoryInfo: signatoryInformation{
			FirstName:   "Jane",
			LastName:    "Doe",
			Email:       "jane@example.com",
			CompanyName: "Acme Corp",
		},
		SignatureMetadata: signatureMetadata{
			Timestamp: "2025-06-15T14:30:00Z",
			IPAddress: "192.168.1.1",
			UserAgent: "Mozilla/5.0",
		},
	}

	pdfBytes, err := createAttestationCertificate(t.Context(), data)
	assert.NilError(t, err)
	assert.Assert(t, len(pdfBytes) > 0)

	assert.Check(t, is.Equal("%PDF", string(pdfBytes[:4])))

	pageCount, err := api.PageCount(t.Context(), bytes.NewReader(pdfBytes), conf)
	assert.NilError(t, err)
	assert.Check(t, is.Equal(1, pageCount))

	err = api.Validate(t.Context(), bytes.NewReader(pdfBytes), nil, nil)
	assert.Check(t, err)
}

func TestCreateAttestationCertificate_EmptyFields(t *testing.T) {
	data := &signedNDADocumentData{}

	pdfBytes, err := createAttestationCertificate(t.Context(), data)
	assert.NilError(t, err)
	assert.Assert(t, len(pdfBytes) > 0)

	err = api.Validate(t.Context(), bytes.NewReader(pdfBytes), conf, nil)
	assert.Check(t, err)
}

func TestAppendAttestationPage(t *testing.T) {
	originalPDF := pdftest.MinimalPDF(t)

	data := &signedNDADocumentData{
		SignatoryInfo: signatoryInformation{
			FirstName:   "John",
			LastName:    "Smith",
			Email:       "john@example.com",
			CompanyName: "Test Inc",
		},
		SignatureMetadata: signatureMetadata{
			Timestamp: "2025-06-15T10:00:00Z",
			IPAddress: "10.0.0.1",
			UserAgent: "TestAgent/1.0",
		},
	}

	merged, err := appendAttestationPage(t.Context(), bytes.NewReader(originalPDF), data)
	assert.NilError(t, err)
	assert.Assert(t, len(merged) > 0)

	assert.Check(t, is.Equal("%PDF", string(merged[:4])))

	pageCount, err := api.PageCount(t.Context(), bytes.NewReader(merged), conf)
	assert.NilError(t, err)
	assert.Check(t, is.Equal(2, pageCount))

	err = api.Validate(t.Context(), bytes.NewReader(merged), conf, nil)
	assert.Check(t, err)
}

func TestAppendAttestationPage_OwnerLockedSource(t *testing.T) {
	encryptedPDF := pdftest.EncryptPDF(t, pdftest.MinimalPDF(t), "")

	info, err := api.PDFInfo(t.Context(), bytes.NewReader(encryptedPDF), "", nil, false, model.NewDefaultConfiguration())
	assert.NilError(t, err)
	assert.Assert(t, info.Encrypted)

	attested, err := appendAttestationPage(t.Context(), bytes.NewReader(encryptedPDF), testSignedNDAData())
	assert.NilError(t, err)

	pageCount, err := api.PageCount(t.Context(), bytes.NewReader(attested), conf)
	assert.NilError(t, err)
	assert.Check(t, is.Equal(info.PageCount+1, pageCount))

	assert.NilError(t, api.Validate(t.Context(), bytes.NewReader(attested), conf, nil))
}

func TestAppendAttestationPage_PasswordProtectedSource(t *testing.T) {
	encryptedPDF := pdftest.EncryptPDF(t, pdftest.MinimalPDF(t), "user-secret")

	_, err := appendAttestationPage(t.Context(), bytes.NewReader(encryptedPDF), testSignedNDAData())
	assert.ErrorIs(t, err, ErrFailedToDecryptNDAPDF)
}

func testSignedNDAData() *signedNDADocumentData {
	return &signedNDADocumentData{
		SignatoryInfo:     signatoryInformation{FirstName: "Jane", LastName: "Doe", Email: "jane@example.com", CompanyName: "Acme Corp"},
		SignatureMetadata: signatureMetadata{Timestamp: "2025-06-15T14:30:00Z", IPAddress: "192.168.1.1", UserAgent: "Mozilla/5.0"},
	}
}

func TestFormatAttestTimestamp(t *testing.T) {
	tests := []struct {
		name   string
		input  string
		expect string
	}{
		{
			name:   "valid RFC3339",
			input:  "2025-06-15T14:30:00Z",
			expect: "June 15, 2025 2:30 PM UTC",
		},
		{
			name:   "valid with offset",
			input:  "2025-01-02T03:04:05+00:00",
			expect: "January 2, 2025 3:04 AM UTC",
		},
		{
			name:   "invalid falls back to raw string",
			input:  "not-a-date",
			expect: "not-a-date",
		},
		{
			name:   "empty string",
			input:  "",
			expect: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Check(t, is.Equal(tc.expect, formatAttestTimestamp(tc.input)))
		})
	}
}

func TestResolveOrgName(t *testing.T) {
	t.Run("from setting", func(t *testing.T) {
		tc := &generated.TrustCenter{}
		tc.Edges.Setting = &generated.TrustCenterSetting{CompanyName: "Acme"}

		assert.Check(t, is.Equal("Acme", resolveOrgName(tc)))
	})

	t.Run("empty when no setting", func(t *testing.T) {
		tc := &generated.TrustCenter{}

		assert.Check(t, is.Equal("", resolveOrgName(tc)))
	})

	t.Run("empty when company name blank", func(t *testing.T) {
		tc := &generated.TrustCenter{}
		tc.Edges.Setting = &generated.TrustCenterSetting{}

		assert.Check(t, is.Equal("", resolveOrgName(tc)))
	})
}

func TestStorageFileFromEnt(t *testing.T) {
	entFile := &generated.File{
		ID:                  "file-123",
		ProvidedFileName:    "nda_template.pdf",
		StoragePath:         "org/files/nda_template.pdf",
		StorageVolume:       "documents",
		StorageRegion:       "us-east-1",
		DetectedContentType: "application/pdf",
		PersistedFileSize:   42000,
		StorageProvider:     "s3",
		URI:                 "s3://documents/org/files/nda_template.pdf",
	}

	result := interceptors.StorageFileFromEnt(entFile)

	assert.Check(t, is.Equal(entFile.ID, result.ID))
	assert.Check(t, is.Equal(entFile.ProvidedFileName, result.OriginalName))
	assert.Check(t, is.Equal(entFile.StoragePath, result.FileMetadata.Key))
	assert.Check(t, is.Equal(entFile.StorageVolume, result.FileMetadata.Bucket))
	assert.Check(t, is.Equal(entFile.StorageRegion, result.FileMetadata.Region))
	assert.Check(t, is.Equal(entFile.DetectedContentType, result.FileMetadata.ContentType))
	assert.Check(t, is.Equal(entFile.PersistedFileSize, result.FileMetadata.Size))
	assert.Check(t, is.Equal(entFile.URI, result.FileMetadata.FullURI))
	assert.Check(t, is.Equal(storagetypes.ProviderType(entFile.StorageProvider), result.FileMetadata.ProviderType))
}

func TestValidateTrustCenterNDAJSON(t *testing.T) {
	templateFile := &generated.File{
		ID:      "file-abc",
		Md5Hash: "abc123hash",
	}

	validDoc := map[string]any{
		"pdf_file_id": "file-abc",
		"acknowledgment": map[string]any{
			"acknowledged": true,
			"fullName":     "Jane Doe",
			"signature":    "data:image/svg+xml;charset=utf-8",
			"signedAt":     "2026-11-16T14:30:00Z",
		},
		"trust_center_id": "tc-123",
		"signatory_info": map[string]any{
			"email":        "jane@example.com",
			"first_name":   "Jane",
			"last_name":    "Doe",
			"company_name": "Acme Corp",
		},
		"signature_metadata": map[string]any{
			"user_id":    "user-456",
			"pdf_hash":   "abc123hash",
			"timestamp":  "2025-06-15T14:30:00Z",
			"ip_address": "192.168.1.1",
			"user_agent": "Mozilla/5.0",
		},
	}

	t.Run("valid document passes", func(t *testing.T) {
		err := validateTrustCenterNDAJSON(context.Background(), validDoc, "tc-123", "jane@example.com", "user-456", templateFile)
		assert.Check(t, err)
	})

	t.Run("acknowlegdement is backwards compatible", func(t *testing.T) {
		doc := maps.Clone(validDoc)
		doc["acknowledgment"] = true

		err := validateTrustCenterNDAJSON(context.Background(), doc, "tc-123", "jane@example.com", "user-456", templateFile)
		assert.Check(t, err)
	})

	t.Run("submission not acknowledged yet", func(t *testing.T) {
		doc := map[string]any{
			"pdf_file_id": "file-abc",
			"acknowledgment": map[string]any{
				"acknowledged": false,
				"fullName":     "Jane Doe",
				"signature":    "data:image/svg+xml;charset=utf-8",
				"signedAt":     "2026-11-16T14:30:00Z",
			},
			"trust_center_id":    "tc-123",
			"signatory_info":     validDoc["signatory_info"],
			"signature_metadata": validDoc["signature_metadata"],
		}

		err := validateTrustCenterNDAJSON(context.Background(), doc, "tc-123", "jane@example.com", "user-456", templateFile)
		assert.Check(t, is.ErrorIs(err, errValidationFailed))
	})

	t.Run("mismatched trust center id", func(t *testing.T) {
		err := validateTrustCenterNDAJSON(context.Background(), validDoc, "tc-wrong", "jane@example.com", "user-456", templateFile)
		assert.Check(t, is.ErrorIs(err, errDocInfoDoesNotMatchCaller))
	})

	t.Run("mismatched email", func(t *testing.T) {
		err := validateTrustCenterNDAJSON(context.Background(), validDoc, "tc-123", "wrong@example.com", "user-456", templateFile)
		assert.Check(t, is.ErrorIs(err, errDocInfoDoesNotMatchCaller))
	})

	t.Run("mismatched user id", func(t *testing.T) {
		err := validateTrustCenterNDAJSON(context.Background(), validDoc, "tc-123", "jane@example.com", "user-wrong", templateFile)
		assert.Check(t, is.ErrorIs(err, errDocInfoDoesNotMatchCaller))
	})

	t.Run("missing required field", func(t *testing.T) {
		incomplete := map[string]any{
			"pdf_file_id": "file-abc",
			"acknowledgment": map[string]any{
				"acknowledged": true,
				"fullName":     "Jane Doe",
				"signature":    "data:image/svg+xml;charset=utf-8",
				"signedAt":     "2026-11-16T14:30:00Z",
			},
			"trust_center_id": "tc-123",
		}

		err := validateTrustCenterNDAJSON(context.Background(), incomplete, "tc-123", "jane@example.com", "user-456", templateFile)
		assert.Check(t, is.ErrorIs(err, errValidationFailed))
	})

	t.Run("empty signatory name fails schema", func(t *testing.T) {
		doc := map[string]any{
			"pdf_file_id": "file-abc",
			"acknowledgment": map[string]any{
				"acknowledged": true,
				"fullName":     "Jane Doe",
				"signature":    "data:image/svg+xml;charset=utf-8",
				"signedAt":     "2026-11-16T14:30:00Z",
			},
			"trust_center_id": "tc-123",
			"signatory_info": map[string]any{
				"email":        "jane@example.com",
				"first_name":   "",
				"last_name":    "Doe",
				"company_name": "Acme Corp",
			},
			"signature_metadata": map[string]any{
				"user_id":    "user-456",
				"pdf_hash":   "abc123hash",
				"timestamp":  "2025-06-15T14:30:00Z",
				"ip_address": "192.168.1.1",
			},
		}

		err := validateTrustCenterNDAJSON(context.Background(), doc, "tc-123", "jane@example.com", "user-456", templateFile)
		assert.Check(t, is.ErrorIs(err, errValidationFailed))
	})

	t.Run("nil document", func(t *testing.T) {
		err := validateTrustCenterNDAJSON(context.Background(), nil, "tc-123", "jane@example.com", "user-456", templateFile)
		assert.Check(t, err != nil)
	})
}

func TestAttestationFieldsFrom_IncludesHash(t *testing.T) {
	data := &signedNDADocumentData{
		SignatoryInfo: signatoryInformation{
			FirstName:   "Jane",
			LastName:    "Doe",
			Email:       "jane@example.com",
			CompanyName: "Acme Corp",
		},
		SignatureMetadata: signatureMetadata{
			Timestamp: "2025-06-15T14:30:00Z",
			IPAddress: "192.168.1.1",
			UserAgent: "Mozilla/5.0",
			PDFHash:   "deadbeef1234",
		},
	}

	fields := attestationFieldsFrom(data)

	var hashField attestationField
	for _, f := range fields {
		if f.Label == "Document Hash" {
			hashField = f
			break
		}
	}

	assert.Check(t, is.Equal("deadbeef1234", hashField.Value))
}

func TestAppendAttestationPage_TwoPassHash(t *testing.T) {
	originalPDF := pdftest.MinimalPDF(t)

	data := &signedNDADocumentData{
		SignatoryInfo: signatoryInformation{
			FirstName:   "Jane",
			LastName:    "Doe",
			Email:       "jane@example.com",
			CompanyName: "Acme Corp",
		},
		SignatureMetadata: signatureMetadata{
			Timestamp: "2025-06-15T14:30:00Z",
			IPAddress: "192.168.1.1",
			UserAgent: "Mozilla/5.0",
		},
	}

	// first pass: generate combined document to compute hash
	combined, err := appendAttestationPage(t.Context(), bytes.NewReader(originalPDF), data)
	assert.NilError(t, err)

	pdfHash := sha256.Sum256(combined)
	computedHash := hex.EncodeToString(pdfHash[:])
	assert.Assert(t, computedHash != "")

	// second pass: assign hash and regenerate
	data.SignatureMetadata.PDFHash = computedHash

	attestedPDF, err := appendAttestationPage(t.Context(), bytes.NewReader(originalPDF), data)
	assert.NilError(t, err)
	assert.Assert(t, len(attestedPDF) > 0)

	pageCount, err := api.PageCount(t.Context(), bytes.NewReader(attestedPDF), conf)
	assert.NilError(t, err)
	assert.Check(t, is.Equal(2, pageCount))

	err = api.Validate(t.Context(), bytes.NewReader(attestedPDF), conf, nil)
	assert.Check(t, err)

	// attestation fields should reflect the computed hash
	fields := attestationFieldsFrom(data)
	var hashField attestationField
	for _, f := range fields {
		if f.Label == "Document Hash" {
			hashField = f
			break
		}
	}

	assert.Check(t, is.Equal(computedHash, hashField.Value))
}
