package s3

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/feature/s3/manager"
	"github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/rs/zerolog/log"
	"github.com/samber/lo"
	"github.com/samber/mo"

	"github.com/theopenlane/core/common/storagetypes"
	"github.com/theopenlane/core/v2/pkg/metrics"
	"github.com/theopenlane/core/v2/pkg/objects"
	"github.com/theopenlane/core/v2/pkg/objects/storage"
	"github.com/theopenlane/core/v2/pkg/objects/storage/proxy"
)

const (
	// DefaultPresignedURLExpiry defines the default expiry time for presigned URLs
	DefaultPresignedURLExpiry = 15 * time.Minute
	// DefaultPartSize defines the default part size for multipart uploads (64MB)
	DefaultPartSize = 64 * 1024 * 1024
	// DefaultConcurrency defines the default concurrency for uploads
	DefaultConcurrency = 5
)

// Provider implements the storagetypes.Provider interface for Amazon S3
type Provider struct {
	client              *s3.Client
	options             *storage.ProviderOptions
	presignClient       *s3.PresignClient
	downloader          *transfermanager.Client
	objExistsWaiter     *s3.ObjectExistsWaiter
	objNotExistsWaiter  *s3.ObjectNotExistsWaiter
	acl                 types.ObjectCannedACL
	region              string
	proxyPresignEnabled bool
	proxyConfig         *storage.ProxyPresignConfig
}

// providerConfig holds configuration for the S3 provider
type providerConfig struct {
	options      *storage.ProviderOptions
	usePathStyle bool
	debugMode    bool
	awsConfig    *aws.Config
	acl          types.ObjectCannedACL
}

// Option configures the S3 provider during construction
type Option func(*providerConfig)

// WithUsePathStyle configures the S3 client to use path-style addressing
func WithUsePathStyle(use bool) Option {
	return func(cfg *providerConfig) {
		cfg.usePathStyle = use
	}
}

// WithDebugMode enables AWS client debug logging
func WithDebugMode(enabled bool) Option {
	return func(cfg *providerConfig) {
		cfg.debugMode = enabled
	}
}

// WithAWSConfig provides a pre-configured AWS config
func WithAWSConfig(c aws.Config) Option {
	return func(cfg *providerConfig) {
		cfg.awsConfig = &c
	}
}

// WithACL sets the canned ACL applied during uploads
func WithACL(acl types.ObjectCannedACL) Option {
	return func(cfg *providerConfig) {
		cfg.acl = acl
	}
}

// NewS3Provider creates a new S3 provider instance
func NewS3Provider(options *storage.ProviderOptions, opts ...Option) (*Provider, error) {
	return NewS3ProviderResult(options, opts...).Get()
}

// NewS3ProviderResult creates a new S3 provider instance with mo.Result error handling
func NewS3ProviderResult(options *storage.ProviderOptions, opts ...Option) mo.Result[*Provider] {
	config := defaultProviderConfig(options)
	for _, opt := range opts {
		if opt != nil {
			opt(&config)
		}
	}

	validated := validateS3Config(config)
	if validated.IsError() {
		return mo.Err[*Provider](validated.Error())
	}

	return createS3Provider(validated.MustGet())
}

func defaultProviderConfig(options *storage.ProviderOptions) providerConfig {
	return providerConfig{
		options: options.Clone(),
	}
}

func validateS3Config(cfg providerConfig) mo.Result[providerConfig] {
	if cfg.options == nil || cfg.options.Bucket == "" {
		return mo.Err[providerConfig](ErrS3BucketRequired)
	}
	if cfg.options.Region == "" {
		return mo.Err[providerConfig](ErrS3CredentialsRequired)
	}

	return mo.Ok(cfg)
}

// createS3Provider creates the S3 provider after configuration is validated
func createS3Provider(cfg providerConfig) mo.Result[*Provider] {
	awsConfig := aws.Config{}
	if cfg.awsConfig != nil {
		awsConfig = *cfg.awsConfig
	}

	// a supplied config carrying credentials (assume-role, default chain) is used as-is
	if awsConfig.Credentials == nil {
		// Check credentials similar to original implementation
		if lo.IsEmpty(cfg.options.Credentials.AccessKeyID) || lo.IsEmpty(cfg.options.Credentials.SecretAccessKey) {
			log.Info().Msg("AWS credentials not provided, attempting to use environment variables")

			awsEnvConfig, err := config.NewEnvConfig()
			if err != nil {
				return mo.Err[*Provider](err)
			}

			if lo.IsEmpty(awsEnvConfig.Credentials.AccessKeyID) || lo.IsEmpty(awsEnvConfig.Credentials.SecretAccessKey) {
				log.Error().Err(err).Msg("AWS credentials not found in environment variables")
				return mo.Err[*Provider](ErrS3LoadCredentials)
			}
		}

		// Create credentials with cache as in original
		awsConfig.Credentials = aws.NewCredentialsCache(credentials.NewStaticCredentialsProvider(cfg.options.Credentials.AccessKeyID, cfg.options.Credentials.SecretAccessKey, ""))
	}

	creds := awsConfig.Credentials

	if awsConfig.Region == "" {
		awsConfig.Region = cfg.options.Region
	}

	if cfg.options.Endpoint != "" {
		awsConfig.BaseEndpoint = aws.String(cfg.options.Endpoint)
		if !cfg.usePathStyle {
			cfg.usePathStyle = true
		}
	}

	// Create S3 client with same configuration as original
	client := s3.NewFromConfig(awsConfig, func(o *s3.Options) {
		o.UsePathStyle = cfg.usePathStyle
		o.Region = cfg.options.Region
		o.Credentials = creds

		if cfg.debugMode {
			o.ClientLogMode = aws.LogSigning | aws.LogRequest | aws.LogResponseWithBody
		}
	})

	provider := &Provider{
		client:             client,
		options:            cfg.options.Clone(),
		downloader:         transfermanager.New(client),
		presignClient:      s3.NewPresignClient(client),
		objExistsWaiter:    s3.NewObjectExistsWaiter(client),
		objNotExistsWaiter: s3.NewObjectNotExistsWaiter(client),
		acl:                cfg.acl,
		region:             awsConfig.Region,
	}

	provider.proxyPresignEnabled = cfg.options.ProxyPresignEnabled
	provider.proxyConfig = cfg.options.ProxyPresignConfig

	return mo.Ok(provider)
}

func (p *Provider) ProviderType() storagetypes.ProviderType {
	return storagetypes.S3Provider
}

// Upload implements storagetypes.Provider
func (p *Provider) Upload(ctx context.Context, reader io.Reader, opts *storagetypes.UploadFileOptions) (*storagetypes.UploadedFileMetadata, error) {
	// Try to infer size from reader if available
	size, sizeKnown := objects.InferReaderSize(reader)

	// Convert reader to ReadSeeker using BufferedReader for small files or temp file for large files
	seeker, err := objects.ReaderToSeeker(reader)
	if err != nil {
		return nil, err
	}

	defer objects.ReleaseSeeker(seeker)

	// If size wasn't known upfront, get it from the seeker
	if !sizeKnown {
		if sized, ok := seeker.(objects.SizedReader); ok {
			size = sized.Size()
		} else {
			// Fall back to seeking to end to get size
			endPos, seekErr := seeker.Seek(0, io.SeekEnd)
			if seekErr != nil {
				return nil, seekErr
			}
			size = endPos
			// Reset to beginning
			_, seekErr = seeker.Seek(0, io.SeekStart)
			if seekErr != nil {
				return nil, seekErr
			}
		}
	}

	objectKey := opts.FileName
	if opts.FolderDestination != "" {
		objectKey = path.Join(opts.FolderDestination, opts.FileName)
	}

	_, err = p.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(p.options.Bucket),
		Key:         aws.String(objectKey),
		Body:        seeker,
		ContentType: aws.String(opts.ContentType),
		ACL:         p.acl,
	})
	if err != nil {
		return nil, err
	}

	metrics.RecordStorageUpload(string(storagetypes.S3Provider), size)

	return &storagetypes.UploadedFileMetadata{
		Key:          objectKey,
		Size:         size,
		Folder:       opts.FolderDestination,
		Bucket:       p.options.Bucket,
		Region:       p.options.Region,
		ContentType:  opts.ContentType,
		ProviderType: storagetypes.S3Provider,
		FullURI:      storage.Scheme(storagetypes.S3Provider) + p.options.Bucket + "/" + objectKey,
	}, nil
}

// Download implements storagetypes.Provider
func (p *Provider) Download(ctx context.Context, file *storagetypes.File, _ *storagetypes.DownloadFileOptions) (*storagetypes.DownloadedFileMetadata, error) {
	bucket := p.options.BucketFor(file.StoredBucket())

	head, err := p.HeadObj(ctx, bucket, file.Key)
	if err != nil {
		return nil, err
	}

	buf := make([]byte, int(*head.ContentLength))
	w := manager.NewWriteAtBuffer(buf)

	_, err = p.downloader.DownloadObject(ctx, &transfermanager.DownloadObjectInput{
		Bucket:   aws.String(bucket),
		Key:      aws.String(file.Key),
		WriterAt: w,
	})
	if err != nil {
		return nil, err
	}

	downloadedSize := int64(len(w.Bytes()))
	metrics.RecordStorageDownload(string(storagetypes.S3Provider), downloadedSize)

	return &storagetypes.DownloadedFileMetadata{
		File: w.Bytes(),
		Size: downloadedSize,
	}, nil
}

// Delete implements storagetypes.Provider
func (p *Provider) Delete(ctx context.Context, file *storagetypes.File, _ *storagetypes.DeleteFileOptions) error {
	bucket := p.options.BucketFor(file.StoredBucket())

	_, err := p.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(file.Key),
	})
	if err != nil {
		return err
	}

	metrics.RecordStorageDelete("s3")

	return nil
}

// Copy implements storage.Copier through a server-side object copy
func (p *Provider) Copy(ctx context.Context, file *storagetypes.File, opts *storage.CopyOptions) error {
	_, err := p.client.CopyObject(ctx, &s3.CopyObjectInput{
		Bucket:     aws.String(p.options.BucketFor(opts.Bucket)),
		Key:        aws.String(opts.Key),
		CopySource: aws.String(CopySource(p.options.BucketFor(file.StoredBucket()), file.Key)),
	})

	return err
}

// CopySource renders the bucket and key as the escaped source reference the S3 copy API expects
func CopySource(bucket, key string) string {
	segments := lo.Map(strings.Split(key, "/"), func(segment string, _ int) string {
		return url.PathEscape(segment)
	})

	return bucket + "/" + strings.Join(segments, "/")
}

// TouchRange is the range header that requests only the first byte of an object
const TouchRange = "bytes=0-0"

// Open implements storage.Opener by streaming the object body, reporting a missing object as storage.ErrObjectNotFound
func (p *Provider) Open(ctx context.Context, file *storagetypes.File) (io.ReadCloser, error) {
	out, err := p.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(p.options.BucketFor(file.StoredBucket())),
		Key:    aws.String(file.Key),
	})
	if err != nil {
		if _, ok := errors.AsType[*types.NoSuchKey](err); ok {
			return nil, fmt.Errorf("%w: %w", storage.ErrObjectNotFound, err)
		}

		return nil, err
	}

	return out.Body, nil
}

// Touch implements storage.Toucher by requesting the first byte of the object and discarding it
func (p *Provider) Touch(ctx context.Context, file *storagetypes.File) error {
	out, err := p.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(p.options.BucketFor(file.StoredBucket())),
		Key:    aws.String(file.Key),
		Range:  aws.String(TouchRange),
	})
	if err != nil {
		return err
	}

	defer out.Body.Close()

	_, err = io.Copy(io.Discard, out.Body)

	return err
}

// Stat implements storage.Statter through a head request
func (p *Provider) Stat(ctx context.Context, file *storagetypes.File) (*storagetypes.ObjectInfo, error) {
	return ObjectInfoFromHead(p.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(p.options.BucketFor(file.StoredBucket())),
		Key:    aws.String(file.Key),
	}))
}

// ObjectInfoFromHead converts the result of a head request into object info, mapping a missing
// object to storage.ErrObjectNotFound
func ObjectInfoFromHead(head *s3.HeadObjectOutput, err error) (*storagetypes.ObjectInfo, error) {
	if err != nil {
		if _, ok := errors.AsType[*types.NotFound](err); ok {
			return nil, storage.ErrObjectNotFound
		}

		return nil, err
	}

	return &storagetypes.ObjectInfo{
		Size:         lo.FromPtr(head.ContentLength),
		ETag:         strings.Trim(lo.FromPtr(head.ETag), `"`),
		ContentType:  lo.FromPtr(head.ContentType),
		LastModified: lo.FromPtr(head.LastModified),
	}, nil
}

// GetPresignedURL implements storagetypes.Provider
func (p *Provider) GetPresignedURL(ctx context.Context, file *storagetypes.File, opts *storagetypes.PresignedURLOptions) (string, error) {
	if opts == nil {
		opts = &storagetypes.PresignedURLOptions{}
	}

	if p.proxyPresignEnabled && p.proxyConfig != nil && p.proxyConfig.TokenManager != nil {
		dur := opts.Duration

		url, err := proxy.GenerateDownloadURL(ctx, file, dur, p.proxyConfig)
		if err == nil {
			return url, nil
		}

		if !errors.Is(err, proxy.ErrTokenManagerRequired) && !errors.Is(err, proxy.ErrEntClientRequired) {
			return "", err
		}
	}

	if opts.Duration == 0 {
		opts.Duration = DefaultPresignedURLExpiry
	}

	region := file.Region
	if region == "" {
		region = p.region
	}

	presignURL, err := p.presignClient.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket:                     aws.String(p.options.BucketFor(file.StoredBucket())),
		Key:                        aws.String(file.Key),
		ResponseContentType:        aws.String(file.ContentType),
		ResponseContentDisposition: aws.String(storage.DispositionFor(file.ContentType)),
	}, func(s3opts *s3.PresignOptions) {
		s3opts.Expires = opts.Duration
		s3opts.ClientOptions = []func(*s3.Options){
			func(o *s3.Options) {
				o.Region = region
			},
		}
	})
	if err != nil {
		return "", err
	}

	log.Debug().Str("presigned_url", presignURL.URL).Msg("S3 presigned URL created")

	return presignURL.URL, nil
}

// Exists checks if an object exists in S3
func (p *Provider) Exists(ctx context.Context, file *storagetypes.File) (bool, error) {
	_, err := p.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(p.options.BucketFor(file.StoredBucket())),
		Key:    aws.String(file.Key),
	})
	if err != nil {
		if _, ok := errors.AsType[*types.NotFound](err); ok {
			return false, nil
		}
		return false, err
	}

	return true, nil
}

// ListObjects returns the object keys under prefix, at most limit when limit is positive
func (p *Provider) ListObjects(ctx context.Context, prefix string, limit int) ([]string, error) {
	var keys []string

	paginator := s3.NewListObjectsV2Paginator(p.client, &s3.ListObjectsV2Input{
		Bucket: aws.String(p.options.Bucket),
		Prefix: aws.String(prefix),
	})

	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return nil, err
		}

		for _, obj := range page.Contents {
			keys = append(keys, *obj.Key)
		}

		if limit > 0 && len(keys) >= limit {
			return keys[:limit], nil
		}
	}

	return keys, nil
}

// GetScheme returns the URI scheme for S3
func (p *Provider) GetScheme() *string {
	scheme := storage.Scheme(storagetypes.S3Provider)

	return &scheme
}

// Close cleans up resources
func (p *Provider) Close() error {
	return nil
}

// ListBuckets lists the buckets in the current account.
func (p *Provider) ListBuckets() ([]string, error) {
	var buckets []string

	result, err := p.client.ListBuckets(context.TODO(), &s3.ListBucketsInput{})
	if err != nil {
		return nil, err
	}

	for _, bucket := range result.Buckets {
		buckets = append(buckets, *bucket.Name)
	}

	return buckets, err
}

// HeadObj checks if an object exists in the given S3 bucket and returns its metadata
func (p *Provider) HeadObj(ctx context.Context, bucket, key string) (*s3.HeadObjectOutput, error) {
	obj, err := p.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, err
	}

	return obj, nil
}

// Tag updates an existing object in a bucket with specific tags
func (p *Provider) Tag(ctx context.Context, key string, tags map[string]string) error {
	_, err := p.client.PutObjectTagging(ctx, &s3.PutObjectTaggingInput{
		Bucket: aws.String(p.options.Bucket),
		Key:    aws.String(key),
		Tagging: &types.Tagging{
			TagSet: makeTagSet(tags),
		},
	})
	if err != nil {
		return err
	}

	return nil
}

// GetTags returns the tags for an object in a bucket
func (p *Provider) GetTags(ctx context.Context, key string) (map[string]string, error) {
	output, err := p.client.GetObjectTagging(ctx, &s3.GetObjectTaggingInput{
		Bucket: aws.String(p.options.Bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, err
	}

	return makeTagMap(output.TagSet), nil
}

func makeTagSet(tags map[string]string) []types.Tag {
	var tagSet []types.Tag

	for k, v := range tags {
		tagSet = append(tagSet, types.Tag{
			Key:   aws.String(k),
			Value: aws.String(v),
		})
	}

	return tagSet
}

func makeTagMap(tags []types.Tag) map[string]string {
	tagMap := make(map[string]string, len(tags))

	for _, tag := range tags {
		tagMap[*tag.Key] = *tag.Value
	}

	return tagMap
}
