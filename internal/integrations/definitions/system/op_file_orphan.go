package system

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/samber/lo"
	"github.com/theopenlane/entx"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/logx"

	"github.com/theopenlane/core/common/enums"
	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/file"
	slackdef "github.com/theopenlane/core/v2/internal/integrations/definitions/slack"
	"github.com/theopenlane/core/v2/internal/integrations/types"
	"github.com/theopenlane/core/v2/internal/objects/filerefs"
)

// fileBucket identifies the storage provider and bucket holding a file
type fileBucket struct {
	// provider is the storage provider holding the file
	provider string
	// bucket is the bucket within the provider holding the file
	bucket string
}

// Run hard deletes unreferenced file records older than FileOrphanMinAge, soft deleted ones
// included, or logs them under dry run, reports the per provider and bucket summary to Slack
// when any file was processed, and returns the count
func (s FileOrphanSweep) Run(ctx context.Context, req types.OperationRequest) (int, error) {
	if s.MaxPerRun <= 0 {
		s.MaxPerRun = defaultFileOrphanMaxPerRun
	}

	sweepCtx := auth.WithSystemSweepContext(ctx)
	systemCtx := entx.SkipSoftDelete(sweepCtx)
	cutoff := time.Now().Add(-FileOrphanMinAge)

	var (
		processed int
		last      string
	)

	deleted := map[fileBucket]int{}

	for processed < s.MaxPerRun {
		files, err := req.DB.File.Query().
			Where(file.CreatedAtLTE(cutoff), file.IDGT(last)).
			Order(ent.Asc(file.FieldID)).
			Limit(fileOrphanPageSize).
			Select(file.FieldID, file.FieldStorageProvider, file.FieldStorageVolume).
			All(systemCtx)
		if err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("failed querying files for orphan sweep")

			return processed, err
		}

		if len(files) == 0 {
			break
		}

		ids := lo.Map(files, func(f *ent.File, _ int) string { return f.ID })
		last = ids[len(ids)-1]

		// soft deleted parents still own their files
		referenced, err := filerefs.Referenced(systemCtx, req.DB, ids)
		if err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("failed classifying files for orphan sweep")

			return processed, err
		}

		for _, f := range files {
			id := f.ID
			bucket := fileBucket{provider: f.StorageProvider, bucket: f.StorageVolume}

			if _, ok := referenced[id]; ok {
				continue
			}

			if processed >= s.MaxPerRun {
				break
			}

			if s.DryRun {
				logx.FromContext(ctx).Info().Str("file_id", id).Msg("dry run: would delete orphaned file")
				deleted[bucket]++
				processed++

				continue
			}

			if err := req.DB.File.DeleteOneID(id).Exec(systemCtx); err != nil {
				logx.FromContext(ctx).Error().Err(err).Str("file_id", id).Msg("failed to delete orphaned file")

				continue
			}

			logx.FromContext(ctx).Info().Str("file_id", id).Msg("deleted orphaned file")
			deleted[bucket]++
			processed++
		}
	}

	logx.FromContext(ctx).Info().Int("count", processed).Bool("dry_run", s.DryRun).Msg("file orphan sweep summary")

	if processed > 0 {
		s.notify(sweepCtx, req, deleted)
	}

	return processed, nil
}

// notify dispatches the Slack summary of the files deleted in the cycle and the files still active,
// both broken down by provider and bucket; a failure is logged and never fails the sweep
func (s FileOrphanSweep) notify(ctx context.Context, req types.OperationRequest, deleted map[fileBucket]int) {
	active, err := activeFileCounts(ctx, req.DB)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed counting active files for orphan sweep slack notification")

		return
	}

	config, err := json.Marshal(slackdef.FileOrphanSweepMessage{
		Deleted: sortedBucketCounts(lo.MapToSlice(deleted, func(b fileBucket, count int) slackdef.FileBucketCount {
			return slackdef.FileBucketCount{Provider: b.provider, Bucket: b.bucket, Count: count}
		})),
		Active: active,
		DryRun: s.DryRun,
	})
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to marshal file orphan sweep slack notification")

		return
	}

	if _, err := req.Dispatch(ctx, types.DispatchRequest{
		DefinitionID: slackdef.DefinitionID.ID(),
		Operation:    slackdef.FileOrphanSweepOp.Name(),
		Config:       config,
		RunType:      enums.IntegrationRunTypeEvent,
		Runtime:      true,
	}); err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to dispatch file orphan sweep slack notification")
	}
}

// activeFileCounts counts the file records that are not soft deleted per provider and bucket
func activeFileCounts(ctx context.Context, db *ent.Client) ([]slackdef.FileBucketCount, error) {
	var rows []struct {
		// StorageProvider is the storage provider column of the group
		StorageProvider string `json:"storage_provider"`
		// StorageVolume is the bucket column of the group
		StorageVolume string `json:"storage_volume"`
		// Count is the number of file records in the group
		Count int `json:"count"`
	}

	if err := db.File.Query().
		GroupBy(file.FieldStorageProvider, file.FieldStorageVolume).
		Aggregate(ent.Count()).
		Scan(ctx, &rows); err != nil {
		return nil, err
	}

	counts := make([]slackdef.FileBucketCount, 0, len(rows))
	for _, row := range rows {
		counts = append(counts, slackdef.FileBucketCount{Provider: row.StorageProvider, Bucket: row.StorageVolume, Count: row.Count})
	}

	return sortedBucketCounts(counts), nil
}

// sortedBucketCounts orders the counts by provider then bucket so the summary is stable between runs
func sortedBucketCounts(counts []slackdef.FileBucketCount) []slackdef.FileBucketCount {
	slices.SortFunc(counts, func(a, b slackdef.FileBucketCount) int {
		return cmp.Or(cmp.Compare(a.Provider, b.Provider), cmp.Compare(a.Bucket, b.Bucket))
	})

	return counts
}
