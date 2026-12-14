package model

import "time"

const (
	VideoQueued     = "queued"
	VideoProcessing = "processing"
	VideoReady      = "ready"
	VideoFailed     = "failed"
	VideoDeleted    = "deleted"
)

type Video struct {
	ID           string  `gorm:"primaryKey" json:"id"`
	Title        string  `json:"title"`
	Description  string  `json:"description"`
	OriginalName string  `json:"originalName"`
	Size         int64   `json:"size"`
	Duration     float64 `json:"duration"`
	Width        int     `json:"width"`
	Height       int     `json:"height"`
	Status       string  `gorm:"index:video_status_created,priority:1" json:"status"`
	FrameCount   int     `json:"frameCount"`
	// Nil preserves the processing policy for uploads created before the option existed.
	Transcode         *bool     `json:"-"`
	SourceContentType string    `json:"-"`
	Error             string    `json:"-"`
	CreatedAt         time.Time `gorm:"index:video_status_created,priority:2" json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}
