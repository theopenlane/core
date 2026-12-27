package interceptors

import (
	"context"
	"encoding/base64"
	"errors"
	"maps"
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/sql"

	"github.com/samber/lo"
	"github.com/theopenlane/gqlgen-plugins/graphutils"
	"github.com/theopenlane/iam/auth"

	"github.com/theopenlane/core/common/storagetypes"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/file"
	"github.com/theopenlane/core/v2/internal/ent/generated/intercept"
	"github.com/theopenlane/core/v2/internal/ent/generated/organization"
	"github.com/theopenlane/core/v2/internal/ent/generated/orgmembership"
	"github.com/theopenlane/core/v2/internal/ent/privacy/utils"
	"github.com/theopenlane/core/v2/pkg/objects/storage"
	dbprovider "github.com/theopenlane/core/v2/pkg/objects/storage/providers/database"
	"github.com/theopenlane/core/v2/pkg/objects/storage/proxy"
	"github.com/theopenlane/logx"
)

// InterceptorFile is an ent interceptor that filters the file query on the organization id
// this is slightly different from the organization interceptor because this is formatted differently
// then other schemas and is not always required so keeping it separate
func InterceptorFile() ent.Interceptor {
	return intercept.TraverseFunc(func(ctx context.Context, q intercept.Query) error {
		logx.FromContext(ctx).Debug().Msg("InterceptorFile")

		caller, ok := auth.CallerFromContext(ctx)
		if !ok {
			return auth.ErrNoAuthUser
		}

		if caller.Has(auth.CapSystemAdmin) {
			logx.FromContext(ctx).Debug().Msg("user is system admin, skipping organization filter")

			return nil
		}

		// sweeps and backfills have no organizations, so the filter would hide every file
		if auth.HasFullSystemCapabilities(ctx) {
			return nil
		}

		orgs := caller.OrgIDs()

		// if this is a request for avatar file, add all org ids the user is a part of
		// to the filter; allow the request to process since the JWT Will only have the current
		// organization
		allOrgIDs, shouldUse := getAllOrgsForFileInterceptor(ctx)
		if shouldUse && len(allOrgIDs) > 0 {
			orgs = allOrgIDs
		}

		// filter on the organization id or empty organization id
		// which would happen on something like a user file
		// also include system owned files in the results
		q.WhereP(
			file.Or(
				file.HasOrganizationWith(organization.IDIn(orgs...)),
				file.Not(file.HasOrganization()),
				file.SystemOwned(true),
			),
		)

		return nil
	})
}

// fileHistoryOwnedByOrgsP limits file history to system owned files and files linked to the given organizations,
// includeUnlinked also allows files with no organization, such as user files
func fileHistoryOwnedByOrgsP(orgIDs []string, includeUnlinked bool) func(*sql.Selector) {
	return func(s *sql.Selector) {
		t := sql.Table(file.OrganizationTable)
		orgColumn, fileColumn := t.C(file.OrganizationPrimaryKey[0]), t.C(file.OrganizationPrimaryKey[1])

		allowed := []*sql.Predicate{
			sql.EQ(s.C(file.FieldSystemOwned), true),
			sql.In(s.C("ref"), sql.Select(fileColumn).From(t).Where(sql.In(orgColumn, lo.ToAnySlice(orgIDs)...))),
		}

		if includeUnlinked {
			allowed = append(allowed, sql.NotIn(s.C("ref"), sql.Select(fileColumn).From(t)))
		}

		s.Where(sql.Or(allowed...))
	}
}

// AnonScopeFile limits anonymous trust center callers to the files displayed by rows they can see
func AnonScopeFile(trustCenterID string) func(*sql.Selector) {
	inTrustCenter := AnonScopeTrustCenterID(trustCenterID)

	return file.Or(
		file.HasTemplateWith(inTrustCenter),
		file.HasTrustCenterDocWith(inTrustCenter),
		file.HasOriginalTrustCenterDocWith(inTrustCenter),
		file.HasTrustCenterSettingLogoWith(inTrustCenter),
		file.HasTrustCenterSettingFaviconWith(inTrustCenter),
		file.HasTrustCenterSettingHeroImageWith(inTrustCenter),
		file.HasTrustCenterEntityLogoWith(inTrustCenter),
		file.HasSubprocessorLogoWith(AnonScopeSubprocessor(trustCenterID)),
		file.HasStandardLogoWith(AnonScopeStandard(trustCenterID)),
	)
}

// InterceptorPresignedURL is an ent interceptor that sets the presignedURL, base64, and downloadURL fields on the
// file query when they are requested
func InterceptorPresignedURL() ent.Interceptor {
	return ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return intercept.FileFunc(func(ctx context.Context, q *generated.FileQuery) (generated.Value, error) {
			logx.FromContext(ctx).Debug().Msg("InterceptorPresignedURL")

			bypassPresign := proxy.ShouldBypassPresignInterceptor(ctx)

			v, err := next.Query(ctx, q)
			if err != nil {
				return nil, err
			}

			if q.ObjectManager == nil {
				logx.FromContext(ctx).Warn().Msg("object manager is nil, skipping file enrichment")

				return v, nil
			}

			// get the fields that were queried and check for the presignedURL/base64/downloadURL fields
			presignedRequested := !bypassPresign && graphutils.CheckForRequestedField(ctx, "presignedURL")
			base64Requested := graphutils.CheckForRequestedField(ctx, "base64")
			downloadRequested := graphutils.CheckForRequestedField(ctx, "downloadURL")

			// if none of the fields were queried, return the result as is
			if !presignedRequested && !base64Requested && !downloadRequested {
				return v, nil
			}

			// cast to the expected output format
			res, ok := v.([]*generated.File)
			if ok {
				for _, f := range res {
					if presignedRequested {
						if err := setPresignedURL(ctx, f, q); err != nil && !isFileNotFound(err) {
							logx.FromContext(ctx).Warn().Err(err).Msg("failed to set presignedURL")
						}
					}

					if base64Requested {
						if err := setBase64(ctx, f, q); err != nil && !isFileNotFound(err) {
							logx.FromContext(ctx).Warn().Err(err).Msg("failed to set base64")
						}
					}

					if downloadRequested {
						if err := setDownloadURL(ctx, f, q); err != nil {
							logx.FromContext(ctx).Warn().Err(err).Msg("failed to set downloadURL")
						}
					}
				}

				return v, nil
			}

			// if its not a list, check the single entry
			f, ok := v.(*generated.File)
			if ok {
				if presignedRequested {
					if err := setPresignedURL(ctx, f, q); err != nil && !isFileNotFound(err) {
						logx.FromContext(ctx).Warn().Err(err).Msg("failed to set presignedURLs")
					}
				}
				if base64Requested {
					if err := setBase64(ctx, f, q); err != nil && !isFileNotFound(err) {
						logx.FromContext(ctx).Warn().Err(err).Msg("failed to set base64")
					}
				}

				if downloadRequested {
					if err := setDownloadURL(ctx, f, q); err != nil {
						logx.FromContext(ctx).Warn().Err(err).Msg("failed to set downloadURL")
					}
				}

				return v, nil
			}

			return v, nil
		})
	})
}

// presignedURLDuration is the duration for the presigned URL to be valid
const presignedURLDuration = 60 * time.Minute * 24 // 24 hours

// StorageFileFromEnt converts an ent File entity to a storage types File
func StorageFileFromEnt(file *generated.File) *storagetypes.File {
	if file == nil {
		return nil
	}

	storageFile := &storagetypes.File{
		ID:           file.ID,
		OriginalName: file.ProvidedFileName,
		ProviderType: storagetypes.ProviderType(file.StorageProvider),
		FileMetadata: storagetypes.FileMetadata{
			Key:          file.StoragePath,
			Bucket:       file.StorageVolume,
			Region:       file.StorageRegion,
			ContentType:  file.DetectedContentType,
			Size:         file.PersistedFileSize,
			ProviderType: storagetypes.ProviderType(file.StorageProvider),
			FullURI:      file.URI,
			ProviderHints: &storagetypes.ProviderHints{
				KnownProvider: storagetypes.ProviderType(file.StorageProvider),
			},
		},
	}

	if file.Metadata != nil {
		metadata := make(map[string]any)
		maps.Copy(metadata, file.Metadata)

		storageFile.Metadata = metadata
	}

	storageFile.BackupLocation = file.BackupState.Location()

	return storageFile
}

// setPresignedURL sets the presigned URL for the file response that is valid for 24 hours
func setPresignedURL(ctx context.Context, file *generated.File, q *generated.FileQuery) error {
	// if the storage path or file is empty, skip
	if file == nil || file.StoragePath == "" {
		return nil
	}

	storageFile := StorageFileFromEnt(file)
	if storageFile == nil {
		return nil
	}

	url, err := q.ObjectManager.GetPresignedURL(ctx, storageFile, presignedURLDuration)
	if err != nil {
		logx.FromContext(ctx).Err(err).Msg("failed to get presigned URL")
		return err
	}

	file.PresignedURL = url

	return nil
}

// setDownloadURL sets the storage worker URL for the file, carrying a token that names the file and the caller
func setDownloadURL(ctx context.Context, file *generated.File, q *generated.FileQuery) error {
	links := q.ObjectManager.Links()

	// a file with no stored object has nothing to serve
	if !links.Enabled || file == nil || file.StoragePath == "" {
		return nil
	}

	// the URL is only usable by the session of the caller it names, so one is not minted without a subject
	subjectID, err := auth.GetSubjectIDFromContext(ctx)
	if err != nil {
		return nil
	}

	token, err := proxy.NewFileAccessToken(q.TokenManager, proxy.FileAccess{
		FileID:      file.ID,
		SubjectID:   subjectID,
		ObjectKey:   file.StoragePath,
		ContentType: file.DetectedContentType,
		FileName:    file.ProvidedFileName,
	})
	if err != nil {
		return err
	}

	file.DownloadURL = proxy.ComposeFileURL(links.BaseURL, file.ID, token)

	return nil
}

// setBase64 sets the base64-encoded contents of the file for the response payload
func setBase64(ctx context.Context, file *generated.File, q *generated.FileQuery) error {
	if file == nil {
		return nil
	}

	if storagetypes.ProviderType(file.StorageProvider) == storagetypes.DatabaseProvider && len(file.FileContents) > 0 {
		file.Base64 = base64.StdEncoding.EncodeToString(file.FileContents)
		return nil
	}

	if file.StoragePath == "" {
		return nil
	}

	storageFile := StorageFileFromEnt(file)
	if storageFile == nil {
		return nil
	}

	downloadOpts := &storage.DownloadOptions{
		FileName:     file.ProvidedFileName,
		ContentType:  file.DetectedContentType,
		FileMetadata: storageFile.FileMetadata,
	}

	downloaded, err := q.ObjectManager.Download(ctx, nil, storageFile, downloadOpts)
	if err != nil {
		return err
	}

	if downloaded == nil {
		return nil
	}

	file.Base64 = base64.StdEncoding.EncodeToString(downloaded.File)

	return nil
}

func isFileNotFound(err error) bool {
	return errors.Is(err, dbprovider.ErrFileNotFound)
}

// getAllOrgsForFileInterceptor returns all orgs the user is a member of when
// requesting avatarFile using JWT authentication. This allows the UI to show
// org avatars across the current authentication organization
// it returns the list of org ids and well if that list should be used
func getAllOrgsForFileInterceptor(ctx context.Context) ([]string, bool) {
	internalCtx := auth.WithInternalOperationContext(ctx)

	if !graphutils.CheckForRequestedField(ctx, "avatarFile") {
		return nil, false
	}

	caller, ok := auth.CallerFromContext(ctx)
	if !ok {
		return nil, false
	}

	if caller.AuthenticationType != auth.JWTAuthentication {
		return nil, false
	}

	client := utils.EntClientFromContext(ctx)
	if client == nil {
		return nil, false
	}

	orgIDs, err := client.OrgMembership.Query().Where(
		orgmembership.UserID(caller.SubjectID),
	).Select(orgmembership.FieldOrganizationID).Strings(internalCtx)
	if err != nil {
		return nil, false
	}

	return lo.Uniq(orgIDs), true
}
