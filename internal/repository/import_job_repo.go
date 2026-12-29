package repository

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/Ryusaaa/ieum-backend/internal/domain"
	"github.com/jackc/pgx/v5"
)

const importJobSelectColumns = `id, owner_id::text, book_slug, source_checksum, title, kind, level, rights_basis, status, stage_progress, COALESCE(error_code, ''), draft_items, created_at, updated_at`

func (s *PostgresStore) CreateOrGetImportJob(
	ctx context.Context,
	job domain.ImportJob,
) (domain.ImportJob, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.ImportJob{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	row := tx.QueryRow(
		ctx,
		`SELECT `+importJobSelectColumns+` FROM import_jobs WHERE owner_id = $1::uuid AND source_checksum = $2 FOR UPDATE`,
		job.OwnerID,
		job.SourceChecksum,
	)
	existing, err := scanImportJob(row)
	if err == nil {
		if existing.Status != domain.ImportStatusFailed && existing.Status != domain.ImportStatusCancelled {
			if err := tx.Commit(ctx); err != nil {
				return domain.ImportJob{}, false, err
			}
			return existing, false, nil
		}
		resetRow := tx.QueryRow(
			ctx,
			`UPDATE import_jobs
			 SET book_slug = $2,
			     title = $3,
			     kind = $4,
			     level = $5,
			     rights_basis = $6,
			     status = $7,
			     stage_progress = 0,
			     error_code = NULL,
			     draft_items = '[]'::jsonb,
			     updated_at = NOW()
			 WHERE id = $1::uuid
			 RETURNING `+importJobSelectColumns,
			existing.ID,
			job.BookSlug,
			job.Title,
			job.Kind,
			job.Level,
			job.RightsBasis,
			domain.ImportStatusQueued,
		)
		resetJob, err := scanImportJob(resetRow)
		if err != nil {
			return domain.ImportJob{}, false, err
		}
		if err := tx.Commit(ctx); err != nil {
			return domain.ImportJob{}, false, err
		}
		return resetJob, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return domain.ImportJob{}, false, err
	}

	insertedRow := tx.QueryRow(
		ctx,
		`INSERT INTO import_jobs (
			id, owner_id, book_slug, source_checksum, title, kind, level, rights_basis, status, stage_progress, error_code, draft_items
		) VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7, $8, $9, 0, NULL, '[]'::jsonb)
		RETURNING `+importJobSelectColumns,
		job.ID,
		job.OwnerID,
		job.BookSlug,
		job.SourceChecksum,
		job.Title,
		job.Kind,
		job.Level,
		job.RightsBasis,
		domain.ImportStatusQueued,
	)
	created, err := scanImportJob(insertedRow)
	if err != nil {
		return domain.ImportJob{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.ImportJob{}, false, err
	}
	return created, true, nil
}

func (s *PostgresStore) GetImportJobByID(
	ctx context.Context,
	jobID string,
) (domain.ImportJob, error) {
	row := s.pool.QueryRow(
		ctx,
		`SELECT `+importJobSelectColumns+` FROM import_jobs WHERE id = $1::uuid`,
		jobID,
	)
	job, err := scanImportJob(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ImportJob{}, ErrNotFound
		}
		return domain.ImportJob{}, err
	}
	return job, nil
}

func (s *PostgresStore) ListImportJobsByOwner(
	ctx context.Context,
	ownerID string,
) ([]domain.ImportJob, error) {
	rows, err := s.pool.Query(
		ctx,
		`SELECT `+importJobSelectColumns+` FROM import_jobs WHERE owner_id = $1::uuid ORDER BY created_at DESC LIMIT 30`,
		ownerID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	jobs := make([]domain.ImportJob, 0)
	for rows.Next() {
		job, err := scanImportJob(rows)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

func (s *PostgresStore) UpdateImportJobState(
	ctx context.Context,
	jobID string,
	status string,
	stageProgress int,
	errorCode string,
	draftItems []domain.ContentItem,
) (domain.ImportJob, error) {
	var itemsJSON []byte
	var err error
	if draftItems == nil {
		itemsJSON = nil
	} else {
		itemsJSON, err = json.Marshal(draftItems)
		if err != nil {
			return domain.ImportJob{}, err
		}
	}

	row := s.pool.QueryRow(
		ctx,
		`UPDATE import_jobs
		 SET status = $2,
		     stage_progress = $3,
		     error_code = NULLIF($4, ''),
		     draft_items = COALESCE($5::jsonb, draft_items),
		     updated_at = NOW()
		 WHERE id = $1::uuid
		 RETURNING `+importJobSelectColumns,
		jobID,
		status,
		stageProgress,
		errorCode,
		itemsJSON,
	)
	job, err := scanImportJob(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ImportJob{}, ErrNotFound
		}
		return domain.ImportJob{}, err
	}
	return job, nil
}

func (s *PostgresStore) CancelImportJob(
	ctx context.Context,
	jobID string,
) (domain.ImportJob, error) {
	return s.UpdateImportJobState(
		ctx,
		jobID,
		domain.ImportStatusCancelled,
		0,
		"",
		[]domain.ContentItem{},
	)
}

func scanImportJob(row contentBookScanner) (domain.ImportJob, error) {
	var job domain.ImportJob
	var rawDraft []byte
	err := row.Scan(
		&job.ID,
		&job.OwnerID,
		&job.BookSlug,
		&job.SourceChecksum,
		&job.Title,
		&job.Kind,
		&job.Level,
		&job.RightsBasis,
		&job.Status,
		&job.StageProgress,
		&job.ErrorCode,
		&rawDraft,
		&job.CreatedAt,
		&job.UpdatedAt,
	)
	if err != nil {
		return domain.ImportJob{}, err
	}
	if len(rawDraft) > 0 {
		if err := json.Unmarshal(rawDraft, &job.DraftItems); err != nil {
			return domain.ImportJob{}, err
		}
	}
	job.Counts = domain.ComputeImportJobCounts(job.DraftItems)
	return job, nil
}
