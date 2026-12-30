package model

import "time"

// All timeline positions are integer milliseconds.
type Clip struct {
	ID      string  `json:"id"`
	AssetID string  `json:"assetId"`
	In      int64   `json:"in"`
	Out     int64   `json:"out"`
	Start   int64   `json:"start"`
	Volume  float64 `json:"volume"`
}

type Timeline struct {
	Video []Clip `json:"video"`
	Audio []Clip `json:"audio"`
}

type Project struct {
	ID        string    `gorm:"primaryKey" json:"id"`
	Name      string    `json:"name"`
	Revision  int       `json:"revision"`
	Timeline  Timeline  `gorm:"serializer:json" json:"timeline"`
	Deleted   bool      `gorm:"index" json:"-"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type Asset struct {
	Removed     bool      `gorm:"not null;default:false;index" json:"-"`
	ID          string    `gorm:"primaryKey" json:"id"`
	ProjectID   string    `gorm:"index" json:"projectId"`
	VideoID     string    `gorm:"index" json:"videoId,omitempty"`
	Name        string    `json:"name"`
	Duration    int64     `json:"duration"`
	Width       int       `json:"width"`
	Height      int       `json:"height"`
	HasAudio    bool      `json:"hasAudio"`
	ContentType string    `json:"-"`
	CreatedAt   time.Time `json:"createdAt"`
}

const (
	TaskPrepare = "prepare"
	TaskPreview = "preview"
	TaskExport  = "export"
)

type EditTask struct {
	ID        string    `gorm:"primaryKey" json:"id"`
	ProjectID string    `gorm:"index" json:"projectId"`
	AssetID   string    `json:"assetId,omitempty"`
	Kind      string    `json:"kind"`
	Revision  int       `json:"revision"`
	Timeline  Timeline  `gorm:"serializer:json" json:"-"`
	Status    string    `gorm:"index" json:"status"`
	Error     string    `json:"error,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

func (t Timeline) Duration() int64 {
	var total int64
	for _, clip := range t.Video {
		total += clip.Out - clip.In
	}
	return total
}

func (t Timeline) UsesAsset(id string) bool {
	for _, track := range [][]Clip{t.Video, t.Audio} {
		for _, clip := range track {
			if clip.AssetID == id {
				return true
			}
		}
	}
	return false
}
