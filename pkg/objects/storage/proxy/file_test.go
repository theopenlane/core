package proxy

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"gotest.tools/v3/assert"

	"github.com/theopenlane/iam/tokens"
)

const (
	testFileID  = "01HZZFILE0000000000000000"
	testSubject = "01HZZTESTUSER00000000000000"
)

// testFileAccess is the file and caller the file access token tests mint tokens for
var testFileAccess = FileAccess{
	FileID:      testFileID,
	SubjectID:   testSubject,
	ObjectKey:   "01HZZTESTORG000000000000000/01HZZFILE0000000000000000/report final.pdf",
	ContentType: "application/pdf",
	FileName:    "report final.pdf",
}

func TestComposeFileURL(t *testing.T) {
	t.Parallel()

	url := ComposeFileURL("https://files.example.com/v1/storage", testFileID, "a.b/c+d")
	assert.Equal(t, "https://files.example.com/v1/storage/files/01HZZFILE0000000000000000?token=a.b%2Fc%2Bd", url)
}

func TestNewFileAccessToken(t *testing.T) {
	t.Parallel()

	tm := newTestTokenManager(t)
	before := time.Now()

	tokenString, err := NewFileAccessToken(tm, testFileAccess)
	assert.NilError(t, err)

	claims := jwt.MapClaims{}

	_, _, err = jwt.NewParser().ParseUnverified(tokenString, claims)
	assert.NilError(t, err)

	assert.Equal(t, FileAccessTokenType, claims[ClaimType])
	assert.Equal(t, testFileAccess.FileID, claims[ClaimFileID])
	assert.Equal(t, testFileAccess.ObjectKey, claims[ClaimObjectKey])
	assert.Equal(t, testFileAccess.ContentType, claims[ClaimContentType])
	assert.Equal(t, testFileAccess.FileName, claims[ClaimFileName])

	subject, err := claims.GetSubject()
	assert.NilError(t, err)
	assert.Equal(t, testSubject, subject)

	audience, err := claims.GetAudience()
	assert.NilError(t, err)
	assert.DeepEqual(t, jwt.ClaimStrings{DownloadAudience}, audience)

	expiresAt, err := claims.GetExpirationTime()
	assert.NilError(t, err)
	assert.Assert(t, expiresAt.Time.Sub(before.Add(FileAccessDuration)).Abs() <= 5*time.Second)
}

func TestNewFileAccessToken_RequiresTokenManager(t *testing.T) {
	t.Parallel()

	_, err := NewFileAccessToken(nil, testFileAccess)
	assert.ErrorIs(t, err, ErrTokenManagerRequired)
}

func TestVerifyFileAccessToken(t *testing.T) {
	t.Parallel()

	tm := newTestTokenManager(t)

	tokenString, err := NewFileAccessToken(tm, testFileAccess)
	assert.NilError(t, err)

	access, err := VerifyFileAccessToken(tm, tokenString)
	assert.NilError(t, err)
	assert.DeepEqual(t, testFileAccess, access)
}

func TestVerifyFileAccessToken_Rejections(t *testing.T) {
	t.Parallel()

	tm := newTestTokenManager(t)
	other := newTestTokenManager(t)

	// mint signs a token with the file access claims, letting each case override one of them
	mint := func(signer *tokens.TokenManager, overrides ...tokens.ConfigOpt) string {
		opts := append([]tokens.ConfigOpt{
			tokens.WithSignedTokenUse(),
			tokens.WithAudience(DownloadAudience),
			tokens.WithAccessDuration(FileAccessDuration),
			tokens.WithSubject(testSubject),
			tokens.WithClaim(ClaimType, FileAccessTokenType),
			tokens.WithClaim(ClaimFileID, testFileID),
		}, overrides...)

		tokenString, err := signer.CreateSignedToken(opts...)
		assert.NilError(t, err)

		return tokenString
	}

	session, _, err := tm.CreateTokenPair(&tokens.Claims{UserID: testSubject, OrgID: "01HZZTESTORG000000000000000"})
	assert.NilError(t, err)

	shareVerified, err := NewShareVerifiedToken(tm, testIssuer, testShareID, RecipientHash(testRecipient))
	assert.NilError(t, err)

	testCases := []struct {
		name        string
		token       string
		expectedErr error
	}{
		{name: "signed by another key", token: mint(other), expectedErr: ErrFileAccessTokenInvalid},
		{name: "expired", token: mint(tm, tokens.WithAccessDuration(testExpiredOffset)), expectedErr: ErrFileAccessTokenInvalid},
		{name: "wrong audience", token: mint(tm, tokens.WithAudience("http://localhost:17608")), expectedErr: ErrFileAccessTokenInvalid},
		{name: "wrong issuer", token: mint(tm, tokens.WithIssuer("https://issuer.example.com")), expectedErr: ErrFileAccessTokenInvalid},
		{name: "share verified token", token: shareVerified, expectedErr: ErrFileAccessTokenType},
		{name: "session token", token: session, expectedErr: ErrFileAccessTokenInvalid},
		{name: "not a token", token: "not-a-token", expectedErr: ErrFileAccessTokenInvalid},
		{name: "empty", token: "", expectedErr: ErrFileAccessTokenInvalid},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := VerifyFileAccessToken(tm, tc.token)
			assert.ErrorIs(t, err, tc.expectedErr)
		})
	}
}
