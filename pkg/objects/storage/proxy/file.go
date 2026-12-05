package proxy

import (
	"fmt"
	"net/url"
	"time"

	"github.com/theopenlane/iam/tokens"
)

const (
	// FileAccessTokenType is the typ claim carried by the token a file URL is issued with
	FileAccessTokenType = "file-access"
	// FileAccessDuration is the lifetime of a file access token
	FileAccessDuration = 15 * time.Minute
	// filePathSegment is the path segment under the storage links base URL that serves files
	filePathSegment = "files"
	// ClaimSubject is the claim naming the caller a file access token was issued to
	ClaimSubject = "sub"
	// ClaimFileID is the claim naming the file a file access token grants
	ClaimFileID = "fid"
	// ClaimObjectKey is the claim carrying the object key the file is stored under
	ClaimObjectKey = "key"
	// ClaimContentType is the claim carrying the detected content type of the file
	ClaimContentType = "cty"
	// ClaimFileName is the claim carrying the file name provided at upload
	ClaimFileName = "fnm"
)

// FileAccess is the file a file URL serves and the caller it was issued to
type FileAccess struct {
	// FileID is the id of the file
	FileID string
	// SubjectID is the id of the caller the file URL was issued to
	SubjectID string
	// ObjectKey is the object key the file is stored under
	ObjectKey string
	// ContentType is the detected content type of the file
	ContentType string
	// FileName is the file name provided at upload
	FileName string
}

// ComposeFileURL builds the file URL under the storage links base URL carrying the file access token
func ComposeFileURL(baseURL, fileID, tokenString string) string {
	return fmt.Sprintf("%s/%s/%s?token=%s", baseURL, filePathSegment, url.PathEscape(fileID), url.QueryEscape(tokenString))
}

// NewFileAccessToken mints the token a file URL carries, naming the file and the caller it was issued to
func NewFileAccessToken(tm *tokens.TokenManager, access FileAccess) (string, error) {
	if tm == nil {
		return "", ErrTokenManagerRequired
	}

	return tm.CreateSignedToken(
		tokens.WithSignedTokenUse(),
		tokens.WithAudience(DownloadAudience),
		tokens.WithAccessDuration(FileAccessDuration),
		tokens.WithSubject(access.SubjectID),
		tokens.WithClaim(ClaimType, FileAccessTokenType),
		tokens.WithClaim(ClaimFileID, access.FileID),
		tokens.WithClaim(ClaimObjectKey, access.ObjectKey),
		tokens.WithClaim(ClaimContentType, access.ContentType),
		tokens.WithClaim(ClaimFileName, access.FileName),
	)
}

// VerifyFileAccessToken checks the signature, issuer, audience, expiry, and type of a file access token and returns
// the file and caller it names
func VerifyFileAccessToken(tm *tokens.TokenManager, tokenString string) (FileAccess, error) {
	claims, err := tm.VerifySignedToken(tokenString, tokens.WithAudience(DownloadAudience))
	if err != nil {
		return FileAccess{}, fmt.Errorf("%w: %w", ErrFileAccessTokenInvalid, err)
	}

	if claims[ClaimType] != FileAccessTokenType {
		return FileAccess{}, ErrFileAccessTokenType
	}

	access := FileAccess{}
	access.FileID, _ = claims[ClaimFileID].(string)
	access.SubjectID, _ = claims[ClaimSubject].(string)
	access.ObjectKey, _ = claims[ClaimObjectKey].(string)
	access.ContentType, _ = claims[ClaimContentType].(string)
	access.FileName, _ = claims[ClaimFileName].(string)

	return access, nil
}
