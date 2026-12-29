package domain

import "time"

const (
	ImportStatusQueued         = "queued"
	ImportStatusExtracting     = "extracting"
	ImportStatusClassifying    = "classifying"
	ImportStatusEnriching      = "enriching"
	ImportStatusAwaitingReview = "awaiting_review"
	ImportStatusPublished      = "published"
	ImportStatusFailed         = "failed"
	ImportStatusCancelled      = "cancelled"
)

type ImportJobCounts struct {
	OK          int `json:"ok"`
	NeedsReview int `json:"needs_review"`
	Total       int `json:"total"`
}

type ImportJob struct {
	ID             string          `json:"job_id"`
	OwnerID        string          `json:"owner_id"`
	BookSlug       string          `json:"book_slug"`
	SourceChecksum string          `json:"source_checksum"`
	Title          string          `json:"title"`
	Kind           string          `json:"kind"`
	Level          string          `json:"level"`
	RightsBasis    string          `json:"rights_basis"`
	Status         string          `json:"status"`
	StageProgress  int             `json:"stage_progress"`
	ErrorCode      string          `json:"error_code,omitempty"`
	Counts         ImportJobCounts `json:"counts"`
	DraftItems     []ContentItem   `json:"-"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

func ComputeImportJobCounts(items []ContentItem) ImportJobCounts {
	var counts ImportJobCounts
	counts.Total = len(items)
	for _, item := range items {
		if item.Status == ItemStatusNeedsReview {
			counts.NeedsReview++
		} else {
			counts.OK++
		}
	}
	return counts
}
