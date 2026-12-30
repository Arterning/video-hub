package api

import (
	"crypto/rand"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"go-quick/internal/media"
	"go-quick/internal/model"
	"gorm.io/gorm"
)

func (h *videoHandler) exportProject(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Revision int `json:"revision"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	h.queueTask(w, r, model.TaskExport, "", input.Revision)
}

func (h *videoHandler) previewAsset(w http.ResponseWriter, r *http.Request) {
	asset, ok := h.findAsset(w, r)
	if ok {
		h.queueTask(w, r, model.TaskPreview, asset.ID, 0)
	}
}

func (h *videoHandler) queueTask(w http.ResponseWriter, r *http.Request, kind, assetID string, revision int) {
	var task model.EditTask
	var problem string
	err := h.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		var project model.Project
		if err := tx.Take(&project, "id = ? AND deleted = ?", r.PathValue("project"), false).Error; err != nil {
			return err
		}
		if kind == model.TaskPreview {
			var asset model.Asset
			if err := tx.Take(&asset, "id = ? AND project_id = ? AND removed = ?", assetID, project.ID, false).Error; err != nil {
				return err
			}
		}
		if kind == model.TaskExport {
			if revision != project.Revision {
				problem = "项目版本已更新，请先保存"
				return nil
			}
			if len(project.Timeline.Video) == 0 {
				problem = "请先添加视频片段"
				return nil
			}
		}
		query := tx.Where("project_id = ? AND kind = ? AND asset_id = ? AND revision = ?", project.ID, kind, assetID, revision)
		if err := query.Limit(1).Find(&task).Error; err != nil || task.ID != "" {
			return err
		}
		task = model.EditTask{ID: rand.Text(), ProjectID: project.ID, Kind: kind, AssetID: assetID, Revision: revision, Status: model.VideoQueued}
		if kind == model.TaskExport {
			task.Timeline = project.Timeline
		}
		return tx.Create(&task).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		writeError(w, 404, "找不到项目")
		return
	}
	if err != nil {
		writeError(w, 500, "无法提交任务")
		return
	}
	if problem != "" {
		writeError(w, 409, problem)
		return
	}
	h.library.Wake()
	writeJSON(w, 202, h.taskView(task))
}

func (h *videoHandler) retryTask(w http.ResponseWriter, r *http.Request) {
	project, ok := h.findProject(w, r)
	if !ok {
		return
	}
	result := h.db.WithContext(r.Context()).Model(&model.EditTask{}).
		Where("project_id = ? AND id = ? AND status = ?", project.ID, r.PathValue("task"), model.VideoFailed).
		Where("EXISTS (SELECT 1 FROM projects WHERE id = ? AND deleted = ?)", project.ID, false).
		Where("kind = ? OR asset_id IN (SELECT id FROM assets WHERE removed = ?)", model.TaskExport, false).
		Updates(map[string]any{"status": model.VideoQueued, "error": ""})
	if result.Error != nil {
		writeError(w, 500, "无法重试任务")
		return
	}
	if result.RowsAffected == 0 {
		writeError(w, 409, "任务不可重试")
		return
	}
	h.library.Wake()
	w.WriteHeader(204)
}

func (h *videoHandler) readyExport(w http.ResponseWriter, r *http.Request) (model.Project, model.EditTask, bool) {
	var task model.EditTask
	project, ok := h.findProject(w, r)
	if !ok {
		return project, task, false
	}
	err := h.db.WithContext(r.Context()).Take(&task, "project_id = ? AND id = ? AND kind = ? AND status = ?", project.ID, r.PathValue("task"), model.TaskExport, model.VideoReady).Error
	if err != nil {
		writeError(w, 404, "成片不可用")
	}
	return project, task, err == nil
}

func (h *videoHandler) downloadExport(w http.ResponseWriter, r *http.Request) {
	project, task, ok := h.readyExport(w, r)
	if !ok {
		return
	}
	name := strings.NewReplacer("/", "_", "\\", "_", ":", "_").Replace(project.Name) + ".mp4"
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	serveEditFile(w, r, h.library.OutputFile(task), "video/mp4")
}

func (h *videoHandler) publishExport(w http.ResponseWriter, r *http.Request) {
	_, task, ok := h.readyExport(w, r)
	if !ok {
		return
	}
	var input struct {
		videoMetadata
		FrameMode            string `json:"frameMode"`
		FrameIntervalSeconds int    `json:"frameIntervalSeconds"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if !input.valid() || (input.FrameMode != model.FrameModeInterval && input.FrameMode != model.FrameModeKeyframes) ||
		input.FrameIntervalSeconds < 1 || input.FrameIntervalSeconds > 2147483647 {
		writeError(w, 400, "请检查标题、简介和截图设置")
		return
	}
	video := model.Video{ID: rand.Text(), Title: input.Title, Description: input.Description, OriginalName: input.Title + ".mp4",
		Status: model.VideoQueued, Transcode: new(bool), FrameMode: input.FrameMode, FrameIntervalSeconds: input.FrameIntervalSeconds}
	dir := h.library.Directory(video.ID)
	if err := os.Mkdir(dir, 0700); err != nil {
		writeError(w, 500, "无法创建视频目录")
		return
	}
	size, err := copyExport(h.library.OutputFile(task), filepath.Join(dir, media.SourceFile))
	if err == nil {
		video.Size = size
		err = h.db.WithContext(r.Context()).Create(&video).Error
	}
	if err != nil {
		_ = os.RemoveAll(dir)
		writeError(w, 500, "成片入库失败")
		return
	}
	h.library.Wake()
	writeJSON(w, 202, video)
}

func copyExport(source, destination string) (int64, error) {
	input, err := os.Open(source)
	if err != nil {
		return 0, err
	}
	defer input.Close()
	info, err := input.Stat()
	if err != nil {
		return 0, err
	}
	if err := os.Link(source, destination); err == nil {
		return info.Size(), nil
	}
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return 0, err
	}
	size, err := io.Copy(output, input)
	closeErr := output.Close()
	if err != nil {
		return 0, err
	}
	return size, closeErr
}
