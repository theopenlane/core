package vulnintel

import "errors"

var (
	// ErrOSVRequest indicates an OSV lookup failed or returned an unexpected response
	ErrOSVRequest = errors.New("vulnintel: osv lookup failed")
	// ErrOSVBucketRequest indicates a request to the OSV bucket failed or returned an unexpected status
	ErrOSVBucketRequest = errors.New("vulnintel: osv bucket request failed")
	// ErrOSVObjectNotFound indicates the OSV bucket has no object at the requested path
	ErrOSVObjectNotFound = errors.New("vulnintel: osv bucket object not found")
	// ErrOSVRecordInvalid indicates a mirrored or fetched OSV record could not be decoded
	ErrOSVRecordInvalid = errors.New("vulnintel: osv record invalid")
	// ErrOSVArchive indicates an ecosystem archive could not be downloaded and buffered
	ErrOSVArchive = errors.New("vulnintel: osv archive download failed")
	// ErrMirrorRead indicates a document could not be read from the mirror bucket
	ErrMirrorRead = errors.New("vulnintel: mirror read failed")
	// ErrMirrorWrite indicates a document could not be written to the mirror bucket
	ErrMirrorWrite = errors.New("vulnintel: mirror write failed")
	// ErrResultEncode indicates an operation result could not be serialized
	ErrResultEncode = errors.New("vulnintel: result encode failed")
)
