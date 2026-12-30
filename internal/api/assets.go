package api

import (
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"go-quick/internal/media"
	"go-quick/internal/model"
	"gorm.io/gorm"
)

func (h *videoHandler) addLibraryAsset(tx *gorm.DB, projectID, videoID string) (model.Asset, error) {
	var asset model.Asset
	if err := tx.Where("project_id = ? AND video_id = ? AND removed = ?", projectID, videoID, false).Limit(1).Find(&asset).Error; err != nil || asset.ID != "" {
		return asset, err
	}
	var video model.Video
	if err := tx.Take(&video, "id = ? AND status = ?", videoID, model.VideoReady).Error; err != nil {
		return asset, err
	}
	asset = model.Asset{ID: rand.Text(), ProjectID: projectID, VideoID: video.ID, Name: video.Title}
	dir := filepath.Dir(h.library.AssetFile(asset, media.SourceFile))
	if err := os.Mkdir(dir, 0700); err != nil {
		return asset, err
	}
	if err := h.library.InspectAsset(tx.Statement.Context, &asset); err != nil {
		_ = os.RemoveAll(dir)
		return asset, err
	}
	if err := storeAsset(tx, asset); err != nil {
		_ = os.RemoveAll(dir)
		return asset, err
	}
	return asset, nil
}

func storeAsset(tx *gorm.DB, asset model.Asset) error {
	if err := tx.Create(&asset).Error; err != nil {
		return err
	}
	return tx.Create(&model.EditTask{ID: rand.Text(), ProjectID: asset.ProjectID, AssetID: asset.ID, Kind: model.TaskPrepare, Status: model.VideoQueued}).Error
}

func (h *videoHandler) importVideo(w http.ResponseWriter, r *http.Request) {
	var input struct {
		VideoID string `json:"videoId"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	var asset model.Asset
	err := h.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		var project model.Project
		if err := tx.Take(&project, "id = ? AND deleted = ?", r.PathValue("project"), false).Error; err != nil {
			return err
		}
		var err error
		asset, err = h.addLibraryAsset(tx, project.ID, input.VideoID)
		return err
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		writeError(w, 404, "项目或视频不可用")
		return
	}
	if err != nil {
		writeError(w, 500, "无法导入视频")
		return
	}
	h.library.Wake()
	writeJSON(w, 200, asset)
}

func (h *videoHandler) uploadAsset(w http.ResponseWriter, r *http.Request) {
	project, ok := h.findProject(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxVideoBytes+(1<<20))
	reader, err := r.MultipartReader()
	if err != nil {
		writeError(w, 400, "请选择素材")
		return
	}
	part, err := reader.NextPart()
	if err != nil || part.FormName() != "file" {
		writeError(w, 400, "请选择素材文件")
		return
	}
	asset := model.Asset{ID: rand.Text(), ProjectID: project.ID}
	dir := filepath.Dir(h.library.AssetFile(asset, media.SourceFile))
	if err := os.Mkdir(dir, 0700); err != nil {
		writeError(w, 500, "无法创建素材目录")
		return
	}
	saved := false
	defer func() {
		if !saved {
			_ = os.RemoveAll(dir)
		}
	}()
	var upload model.Video
	if !readUploadPart(w, part, dir, &upload) {
		return
	}
	if _, err := reader.NextPart(); !errors.Is(err, io.EOF) || upload.Size == 0 {
		writeError(w, 400, "每次请上传一个非空文件")
		return
	}
	asset.Name = upload.OriginalName
	if err := h.library.InspectAsset(r.Context(), &asset); err != nil {
		writeError(w, 400, "无法读取素材，请检查视频或音频格式")
		return
	}
	err = h.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Take(&project, "id = ? AND deleted = ?", project.ID, false).Error; err != nil {
			return err
		}
		return storeAsset(tx, asset)
	})
	if err != nil {
		writeError(w, 500, "保存素材失败")
		return
	}
	saved = true
	h.library.Wake()
	writeJSON(w, 201, asset)
}

func (h *videoHandler) findAsset(w http.ResponseWriter, r *http.Request) (model.Asset, bool) {
	var asset model.Asset
	project, ok := h.findProject(w, r)
	if !ok {
		return asset, false
	}
	err := h.db.WithContext(r.Context()).Take(&asset, "project_id = ? AND id = ? AND removed = ?", project.ID, r.PathValue("asset"), false).Error
	if err != nil {
		writeError(w, 404, "素材不可用")
	}
	return asset, err == nil
}

var errInvalidTimeline = errors.New("invalid project timeline")

func (h *videoHandler) removeAsset(w http.ResponseWriter, r *http.Request) {
	err := h.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		var project model.Project
		if err := tx.Take(&project, "id = ? AND deleted = ?", r.PathValue("project"), false).Error; err != nil {
			return err
		}
		var asset model.Asset
		if err := tx.Take(&asset, "project_id = ? AND id = ? AND removed = ?", project.ID, r.PathValue("asset"), false).Error; err != nil {
			return err
		}
		if project.Timeline.UsesAsset(asset.ID) {
			return errInvalidTimeline
		}
		if err := tx.Delete(&model.EditTask{}, "asset_id = ? AND status <> ?", asset.ID, model.VideoProcessing).Error; err != nil {
			return err
		}
		return tx.Model(&asset).Update("removed", true).Error
	})
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		writeError(w, 404, "素材不可用")
	case errors.Is(err, errInvalidTimeline):
		writeError(w, 409, "请先从视频和音频轨道删除使用该素材的片段")
	case err != nil:
		writeError(w, 500, "移出素材失败")
	default:
		h.library.Wake()
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *videoHandler) assetFile(w http.ResponseWriter, r *http.Request) {
	asset, ok := h.findAsset(w, r)
	if !ok {
		return
	}
	var file, contentType string
	switch r.PathValue("file") {
	case "source":
		file, contentType = h.library.AssetSource(asset), asset.ContentType
	case "cover":
		file, contentType = h.library.AssetFile(asset, media.CoverFile), "image/jpeg"
	case "wave":
		file, contentType = h.library.AssetFile(asset, "wave.png"), "image/png"
	case "preview":
		var task model.EditTask
		if err := h.db.Take(&task, "asset_id = ? AND kind = ? AND status = ?", asset.ID, model.TaskPreview, model.VideoReady).Error; err != nil {
			writeError(w, 404, "预览文件尚未就绪")
			return
		}
		file, contentType = h.library.AssetFile(asset, "preview.mp4"), "video/mp4"
	default:
		writeError(w, 404, "找不到素材文件")
		return
	}
	serveEditFile(w, r, file, contentType)
}

func serveEditFile(w http.ResponseWriter, r *http.Request, file, contentType string) {
	source, err := os.Open(file)
	if err != nil {
		writeError(w, 404, "文件暂不可用")
		return
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil {
		writeError(w, 500, "无法读取文件")
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, info.Name(), info.ModTime(), source)
}
