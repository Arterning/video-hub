package media

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"go-quick/internal/model"
	"gorm.io/gorm"
)

type ProcessingProgress struct {
	Stage     string `json:"stage"`
	Completed int    `json:"completed"`
	Total     int    `json:"total"`
}

type Library struct {
	db       *gorm.DB
	root     string
	wake     chan struct{}
	stop     context.CancelFunc
	done     chan struct{}
	mu       sync.Mutex
	active   string
	cancel   context.CancelFunc
	progress ProcessingProgress
}

func Start(db *gorm.DB, databasePath string) (*Library, error) {
	root := os.Getenv("VIDEO_HUB_MEDIA_DIR")
	if root == "" {
		root = filepath.Join(filepath.Dir(databasePath), "video-hub-media")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, fmt.Errorf("create media directory: %w", err)
	}
	if err := db.Model(&model.Video{}).Where("status = ?", model.VideoProcessing).
		Update("status", model.VideoQueued).Error; err != nil {
		return nil, err
	}
	ctx, stop := context.WithCancel(context.Background())
	if err := db.Model(&model.EditTask{}).Where("status = ?", model.VideoProcessing).
		Update("status", model.VideoQueued).Error; err != nil {
		stop()
		return nil, err
	}
	library := &Library{db: db, root: root, wake: make(chan struct{}, 1), stop: stop, done: make(chan struct{})}
	go library.run(ctx)
	return library, nil
}

func (l *Library) Close() {
	l.stop()
	<-l.done
}

func (l *Library) Directory(id string) string {
	return filepath.Join(l.root, id)
}

func (l *Library) Wake() {
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

func (l *Library) Progress(id string) *ProcessingProgress {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.active != id || l.progress.Stage == "" {
		return nil
	}
	progress := l.progress
	return &progress
}

func (l *Library) report(id string, progress ProcessingProgress) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.active == id && l.progress.Stage != "" {
		l.progress = progress
	}
}

func (l *Library) Delete(id string) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	result := l.db.Model(&model.Video{}).Where("id = ? AND status <> ?", id, model.VideoDeleted).
		Updates(map[string]any{"status": model.VideoDeleted, "error": ""})
	if result.Error != nil || result.RowsAffected == 0 {
		return false, result.Error
	}
	if l.active == id {
		l.cancel()
		l.progress = ProcessingProgress{}
	}
	l.Wake()
	return true, nil
}

func (l *Library) run(ctx context.Context) {
	defer close(l.done)
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		l.cleanupProjects(ctx)
		l.cleanupAssets(ctx)
		l.cleanup(ctx)
		if l.runEditTask(ctx) {
			continue
		}
		video, jobCtx, err := l.claim(ctx)
		if err == nil {
			jobErr := l.process(jobCtx, &video, func(progress ProcessingProgress) {
				l.report(video.ID, progress)
			})
			l.finish(ctx, video, jobErr)
			continue
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) && ctx.Err() == nil {
			log.Printf("read video queue: %v", err)
		}
		select {
		case <-ctx.Done():
		case <-l.wake:
		case <-ticker.C:
		}
	}
}

func (l *Library) claim(ctx context.Context) (model.Video, context.Context, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var video model.Video
	db := l.db.WithContext(ctx)
	result := db.Where("status = ?", model.VideoQueued).Order("created_at, id").Limit(1).Find(&video)
	if result.Error != nil {
		return video, nil, result.Error
	}
	if result.RowsAffected == 0 {
		return video, nil, gorm.ErrRecordNotFound
	}
	if err := db.Model(&video).Update("status", model.VideoProcessing).Error; err != nil {
		return video, nil, err
	}
	jobCtx, cancel := context.WithTimeout(ctx, 6*time.Hour)
	l.active, l.cancel = video.ID, cancel
	l.progress = ProcessingProgress{Stage: "probe"}
	return video, jobCtx, nil
}

func (l *Library) finish(ctx context.Context, video model.Video, jobErr error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cancel()
	l.active, l.cancel = "", nil
	l.progress = ProcessingProgress{}
	updates := map[string]any{"status": model.VideoReady, "duration": video.Duration,
		"width": video.Width, "height": video.Height, "frame_count": video.FrameCount,
		"source_content_type": video.SourceContentType, "error": ""}
	if ctx.Err() != nil {
		updates = map[string]any{"status": model.VideoQueued}
	} else if jobErr != nil {
		log.Printf("process video %s: %v", video.ID, jobErr)
		updates = map[string]any{"status": model.VideoFailed, "error": "视频处理失败，请检查文件和 FFmpeg 配置后重试。"}
	}
	// A concurrent deletion must take precedence over the worker's result.
	if err := l.db.Model(&model.Video{}).Where("id = ? AND status = ?", video.ID, model.VideoProcessing).
		Updates(updates).Error; err != nil {
		log.Printf("save video %s processing result: %v", video.ID, err)
	}
}

func (l *Library) cleanup(ctx context.Context) {
	db := l.db.WithContext(ctx)
	var ids []string
	if err := db.Model(&model.Video{}).Where("status = ?", model.VideoDeleted).
		Where("NOT EXISTS (SELECT 1 FROM assets WHERE assets.video_id = videos.id)").Pluck("id", &ids).Error; err != nil {
		return
	}
	for _, id := range ids {
		if err := os.RemoveAll(l.Directory(id)); err != nil {
			log.Printf("clean up video %s: %v", id, err)
			continue
		}
		if err := db.Delete(&model.Video{}, "id = ? AND status = ?", id, model.VideoDeleted).Error; err != nil {
			log.Printf("remove video %s record: %v", id, err)
		}
	}
}
