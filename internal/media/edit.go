package media

import (
	"context"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"time"

	"go-quick/internal/model"
	"gorm.io/gorm"
)

func (l *Library) ProjectDir(id string) string {
	return l.Directory("edit-" + id)
}

func (l *Library) AssetSource(asset model.Asset) string {
	if asset.VideoID != "" {
		return filepath.Join(l.Directory(asset.VideoID), SourceFile)
	}
	return filepath.Join(l.ProjectDir(asset.ProjectID), asset.ID, SourceFile)
}

func (l *Library) AssetFile(asset model.Asset, name string) string {
	return filepath.Join(l.ProjectDir(asset.ProjectID), asset.ID, name)
}

func (l *Library) OutputFile(task model.EditTask) string {
	return filepath.Join(l.ProjectDir(task.ProjectID), task.ID+".mp4")
}

func (l *Library) InspectAsset(ctx context.Context, asset *model.Asset) error {
	info, err := probe(ctx, l.AssetSource(*asset))
	if err != nil {
		return err
	}
	duration := parseDuration(info.Format.Duration)
	for _, stream := range info.Streams {
		if stream.Type == "audio" {
			asset.HasAudio = true
			if duration == 0 {
				duration = parseDuration(stream.Duration)
			}
		}
		if stream.Type != "video" || stream.Disposition.AttachedPicture != 0 ||
			stream.Disposition.TimedThumbnails != 0 || asset.Width > 0 {
			continue
		}
		asset.Width, asset.Height = stream.Width, stream.Height
		for _, data := range stream.SideData {
			if math.Abs(math.Mod(data.Rotation, 180)) == 90 {
				asset.Width, asset.Height = asset.Height, asset.Width
			}
		}
		if length := parseDuration(stream.Duration); length > 0 {
			duration = length
		}
	}
	if duration <= 0 || duration > 1e9 || (asset.Width == 0 && !asset.HasAudio) {
		return fmt.Errorf("invalid media streams or duration")
	}
	asset.Duration = max(1, int64(math.Round(duration*1000)))
	asset.ContentType = info.sourceContentType(asset.Name)
	if asset.Width == 0 {
		switch info.Format.Name {
		case "mp3":
			asset.ContentType = "audio/mpeg"
		case "wav":
			asset.ContentType = "audio/wav"
		case "flac":
			asset.ContentType = "audio/flac"
		case "ogg":
			asset.ContentType = "audio/ogg"
		case "aac":
			asset.ContentType = "audio/aac"
		default:
			asset.ContentType = "audio/mp4"
		}
	}
	return nil
}

func (l *Library) prepareAsset(ctx context.Context, asset model.Asset) error {
	source := l.AssetSource(asset)
	if asset.Width > 0 {
		if err := capture(ctx, source, l.AssetFile(asset, CoverFile), float64(asset.Duration)/10000, 320); err != nil {
			return err
		}
	}
	if asset.HasAudio {
		return ffmpeg(ctx, "-i", source, "-filter_complex", "[0:a:0]aformat=channel_layouts=mono,showwavespic=s=1200x80:colors=0x65d9cb[wave]",
			"-map", "[wave]", "-frames:v", "1", "-update", "1", l.AssetFile(asset, "wave.png"))
	}
	return nil
}

func (l *Library) runEditTask(ctx context.Context) bool {
	var task model.EditTask
	db := l.db.WithContext(ctx)
	result := db.Where("status = ?", model.VideoQueued).Order("created_at, id").Limit(1).Find(&task)
	if result.Error != nil || result.RowsAffected == 0 {
		return false
	}
	result = db.Model(&task).Where("status = ?", model.VideoQueued).Update("status", model.VideoProcessing)
	if result.Error != nil || result.RowsAffected == 0 {
		return false
	}
	jobCtx, cancel := context.WithTimeout(ctx, 6*time.Hour)
	defer cancel()
	l.mu.Lock()
	l.active, l.cancel = task.ID, cancel
	l.progress = ProcessingProgress{Stage: task.Kind}
	l.mu.Unlock()
	err := l.processEditTask(jobCtx, task)
	l.mu.Lock()
	l.active, l.cancel, l.progress = "", nil, ProcessingProgress{}
	l.mu.Unlock()
	status, message := model.VideoReady, ""
	if ctx.Err() != nil {
		status = model.VideoQueued
	} else if err != nil {
		log.Printf("edit task %s: %v", task.ID, err)
		status, message = model.VideoFailed, "处理失败，请检查素材或 FFmpeg 配置后重试。"
	}
	if err := l.db.Model(&task).Updates(map[string]any{"status": status, "error": message}).Error; err != nil {
		log.Printf("save edit task %s: %v", task.ID, err)
	}
	return true
}

func (l *Library) processEditTask(ctx context.Context, task model.EditTask) error {
	report := func(progress ProcessingProgress) { l.report(task.ID, progress) }
	if task.Kind == model.TaskExport {
		return l.render(ctx, task, report)
	}
	var asset model.Asset
	if err := l.db.WithContext(ctx).Take(&asset, "id = ? AND project_id = ?", task.AssetID, task.ProjectID).Error; err != nil {
		return err
	}
	if task.Kind == model.TaskPrepare {
		return l.prepareAsset(ctx, asset)
	}
	args := []string{"-i", l.AssetSource(asset), "-map", "0:a:0?", "-c:a", "aac"}
	if asset.Width > 0 {
		args = append(args, "-map", "0:V:0", "-vf", "scale=640:640:force_original_aspect_ratio=decrease:force_divisible_by=2,setsar=1",
			"-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p", "-crf", "27")
	}
	return preparePlayback(ctx, "preview", float64(asset.Duration)/1000, report,
		append(args, "-movflags", "+faststart", l.AssetFile(asset, "preview.mp4"))...)
}

// Only the worker removes files, between jobs. Failed exports may still be retried.
func (l *Library) cleanupAssets(ctx context.Context) {
	db := l.db.WithContext(ctx)
	var removed []model.Asset
	if err := db.Where("removed = ?", true).Find(&removed).Error; err != nil || len(removed) == 0 {
		return
	}
	var exports []model.EditTask
	if err := db.Where("kind = ? AND status <> ?", model.TaskExport, model.VideoReady).Find(&exports).Error; err != nil {
		return
	}
	for _, asset := range removed {
		pinned := false
		for _, task := range exports {
			if task.ProjectID == asset.ProjectID && task.Timeline.UsesAsset(asset.ID) {
				pinned = true
				break
			}
		}
		if pinned {
			continue
		}
		if err := os.RemoveAll(filepath.Dir(l.AssetFile(asset, SourceFile))); err != nil {
			continue
		}
		err := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Delete(&model.EditTask{}, "asset_id = ?", asset.ID).Error; err != nil {
				return err
			}
			return tx.Delete(&asset).Error
		})
		if err != nil {
			log.Printf("clean asset %s: %v", asset.ID, err)
		}
	}
}

func (l *Library) cleanupProjects(ctx context.Context) {
	db := l.db.WithContext(ctx)
	var ids []string
	if db.Model(&model.Project{}).Where("deleted = ?", true).Pluck("id", &ids).Error != nil {
		return
	}
	for _, id := range ids {
		if err := os.RemoveAll(l.ProjectDir(id)); err != nil {
			continue
		}
		err := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Delete(&model.EditTask{}, "project_id = ?", id).Error; err != nil {
				return err
			}
			if err := tx.Delete(&model.Asset{}, "project_id = ?", id).Error; err != nil {
				return err
			}
			return tx.Delete(&model.Project{}, "id = ?", id).Error
		})
		if err != nil {
			log.Printf("clean project %s: %v", id, err)
		}
	}
}
