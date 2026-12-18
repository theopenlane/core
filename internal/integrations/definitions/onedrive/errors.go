package onedrive

import (
	"errors"
	"fmt"

	"github.com/microsoftgraph/msgraph-sdk-go/models/odataerrors"
	"github.com/samber/lo"
)

var (
	// ErrOAuthTokenMissing indicates the OAuth access token is missing
	ErrOAuthTokenMissing = errors.New("onedrive: oauth token missing")
	// ErrClientBuildFailed indicates the Graph SDK client could not be constructed
	ErrClientBuildFailed = errors.New("onedrive: client build failed")
	// ErrHealthCheckFailed indicates the health check request failed
	ErrHealthCheckFailed = errors.New("onedrive: health check failed")
	// ErrCredentialEncode indicates the credential could not be serialized
	ErrCredentialEncode = errors.New("onedrive: credential encode failed")
	// ErrExportFailed indicates the file download request failed
	ErrExportFailed = errors.New("onedrive: file export failed")
	// ErrFolderIDMissing indicates the folder is not configured
	ErrFolderIDMissing = errors.New("onedrive: folder missing from user input")
	// ErrFolderListFailed indicates the folder children listing request failed
	ErrFolderListFailed = errors.New("onedrive: folder list failed")
	// ErrPayloadEncode indicates a provider payload could not be serialized
	ErrPayloadEncode = errors.New("onedrive: payload encode failed")
	// ErrUserInputDecode indicates the installation user input could not be decoded
	ErrUserInputDecode = errors.New("onedrive: user input decode failed")
	// ErrPreviewURLMissing indicates the Graph preview response carried no getUrl
	ErrPreviewURLMissing = errors.New("onedrive: preview response missing getUrl")
	// ErrDriveResolveFailed indicates the SharePoint link could not be resolved to a drive
	ErrDriveResolveFailed = errors.New("onedrive: sharepoint link could not be resolved to a drive")
)

// graphError wraps sentinel with the Graph status, code and message when err is a Graph error
func graphError(sentinel error, err error) error {
	var odataErr *odataerrors.ODataError
	if !errors.As(err, &odataErr) || odataErr.GetErrorEscaped() == nil {
		return fmt.Errorf("%w: %w", sentinel, err)
	}

	mainErr := odataErr.GetErrorEscaped()

	return fmt.Errorf("%w: graph returned %d %s: %s", sentinel, odataErr.ResponseStatusCode, lo.FromPtr(mainErr.GetCode()), lo.FromPtr(mainErr.GetMessage()))
}
