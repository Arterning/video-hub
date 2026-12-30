package api

import (
	"crypto/rand"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"go-quick/internal/media"
	"go-quick/internal/model"
	"gorm.io/gorm"
)

const (
	videoPageSize = 24
	maxVideoBytes = 4 << 30
)

type videoHandler struct {
	db      *gorm.DB
	library *media.Library
}

type videoMetadata struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

type adminVideo struct {
	model.Video
	ProcessError string                    `json:"processError,omitempty"`
	Progress     *media.ProcessingProgress `json:"progress,omitempty"`
}

func (h *videoHandler) adminView(video model.Video) adminVideo {
	result := adminVideo{Video: video, ProcessError: video.Error}
	if video.Status == model.VideoProcessing {
		result.Progress = h.library.Progress(video.ID)
	}
	return result
}

func (m *videoMetadata) valid() bool {
	m.Title = strings.TrimSpace(m.Title)
	m.Description = strings.TrimSpace(m.Description)
	return m.Title != "" && len([]rune(m.Title)) <= 200 && len([]rune(m.Description)) <= 4000
}

func registerVideos(mux *http.ServeMux, admin *adminAuth, h *videoHandler) {
	mux.HandleFunc("GET /api/videos", h.list)
	mux.HandleFunc("GET /api/videos/{id}", h.detail)
	mux.HandleFunc("GET /api/videos/{id}/playback", h.serveMedia)
	mux.HandleFunc("GET /api/videos/{id}/cover", h.serveMedia)
	mux.HandleFunc("GET /api/videos/{id}/frames/{second}", h.serveMedia)
	mux.HandleFunc("GET /api/videos/{id}/keyframes", h.serveMedia)
	mux.HandleFunc("GET /api/videos/{id}/keyframes/{index}", h.serveMedia)
	mux.HandleFunc("GET /api/admin/videos", admin.require(h.list))
	mux.HandleFunc("POST /api/admin/videos", admin.require(h.upload))
	mux.HandleFunc("GET /api/admin/videos/{id}", admin.require(h.adminDetail))
	mux.HandleFunc("GET /api/admin/videos/{id}/projects", admin.require(h.references))
	mux.HandleFunc("PATCH /api/admin/videos/{id}", admin.require(h.update))
	mux.HandleFunc("DELETE /api/admin/videos/{id}", admin.require(h.remove))
	mux.HandleFunc("POST /api/admin/videos/{id}/retry", admin.require(h.retry))
}

func (h *videoHandler) list(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	page = max(1, page)
	query := h.db.WithContext(r.Context()).Model(&model.Video{})
	admin := r.Pattern == "GET /api/admin/videos"
	if admin {
		query = query.Where("status <> ?", model.VideoDeleted)
	} else {
		query = query.Where("status = ?", model.VideoReady)
		w.Header().Set("Cache-Control", "no-cache")
	}
	if keyword := strings.TrimSpace(r.URL.Query().Get("q")); keyword != "" {
		pattern := "%" + strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(keyword) + "%"
		query = query.Where("(title LIKE ? ESCAPE '!' OR original_name LIKE ? ESCAPE '!')", pattern, pattern)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "无法读取视频列表")
		return
	}
	pages := int((total + videoPageSize - 1) / videoPageSize)
	page = min(page, max(1, pages))
	items := []model.Video{}
	if err := query.Order("created_at DESC, id DESC").Offset((page - 1) * videoPageSize).
		Limit(videoPageSize).Find(&items).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "无法读取视频列表")
		return
	}
	payload := map[string]any{"items": items, "page": page, "pages": pages, "total": total}
	if admin {
		videos := make([]adminVideo, 0, len(items))
		for _, video := range items {
			videos = append(videos, h.adminView(video))
		}
		payload["items"] = videos
	}
	writeJSON(w, http.StatusOK, payload)
}

func (h *videoHandler) find(w http.ResponseWriter, r *http.Request, public bool) (model.Video, bool) {
	var video model.Video
	query := h.db.WithContext(r.Context()).Where("id = ? AND status <> ?", r.PathValue("id"), model.VideoDeleted)
	if public {
		query = query.Where("status = ?", model.VideoReady)
		w.Header().Set("Cache-Control", "no-cache")
	}
	err := query.Take(&video).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		writeError(w, http.StatusNotFound, "找不到这个视频")
	case err != nil:
		writeError(w, http.StatusInternalServerError, "无法读取视频")
	}
	return video, err == nil
}

func (h *videoHandler) detail(w http.ResponseWriter, r *http.Request) {
	if video, ok := h.find(w, r, true); ok {
		writeJSON(w, http.StatusOK, video)
	}
}

func (h *videoHandler) adminDetail(w http.ResponseWriter, r *http.Request) {
	if video, ok := h.find(w, r, false); ok {
		writeJSON(w, http.StatusOK, h.adminView(video))
	}
}

func (h *videoHandler) serveMedia(w http.ResponseWriter, r *http.Request) {
	video, ok := h.find(w, r, true)
	if !ok {
		return
	}
	name, contentType := media.CoverFile, "image/jpeg"
	switch r.Pattern {
	case "GET /api/videos/{id}/playback":
		name, contentType = media.PlaybackFile, "video/mp4"
		if video.SourceContentType != "" {
			name, contentType = media.SourceFile, video.SourceContentType
		}
	case "GET /api/videos/{id}/frames/{second}":
		second, err := strconv.Atoi(r.PathValue("second"))
		interval := video.ScreenshotInterval()
		if video.FrameMode == model.FrameModeKeyframes || err != nil || second < 0 ||
			second%interval != 0 || second/interval >= video.FrameCount {
			writeError(w, http.StatusNotFound, "找不到这张截图")
			return
		}
		name = media.FrameFile(second)
	case "GET /api/videos/{id}/keyframes":
		if video.FrameMode != model.FrameModeKeyframes {
			writeError(w, http.StatusNotFound, "找不到关键帧截图")
			return
		}
		name, contentType = media.KeyframeManifest, "application/json"
	case "GET /api/videos/{id}/keyframes/{index}":
		index, err := strconv.Atoi(r.PathValue("index"))
		if video.FrameMode != model.FrameModeKeyframes || err != nil || index < 0 || index >= video.FrameCount {
			writeError(w, http.StatusNotFound, "找不到这张截图")
			return
		}
		name = media.KeyframeFile(index)
	}
	file, err := os.Open(filepath.Join(h.library.Directory(video.ID), name))
	if err != nil {
		writeError(w, http.StatusNotFound, "找不到媒体文件")
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "无法读取媒体文件")
		return
	}
	w.Header().Set("Content-Type", contentType)
	http.ServeContent(w, r, name, info.ModTime(), file)
}

func (h *videoHandler) upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxVideoBytes+(1<<20))
	reader, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "请选择要上传的视频")
		return
	}
	video := model.Video{
		ID: rand.Text(), Status: model.VideoQueued, Transcode: new(bool),
		FrameMode: model.FrameModeInterval, FrameIntervalSeconds: model.DefaultFrameIntervalSeconds,
	}
	dir := h.library.Directory(video.ID)
	if err := os.Mkdir(dir, 0o700); err != nil {
		writeError(w, http.StatusInternalServerError, "无法创建上传目录")
		return
	}
	saved := false
	defer func() {
		if !saved {
			_ = os.RemoveAll(dir)
		}
	}()
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			writeUploadReadError(w, err)
			return
		}
		if !readUploadPart(w, part, dir, &video) {
			return
		}
	}
	if video.Size == 0 {
		writeError(w, http.StatusBadRequest, "请选择非空的视频文件")
		return
	}
	if strings.TrimSpace(video.Title) == "" {
		name := strings.TrimSuffix(video.OriginalName, filepath.Ext(video.OriginalName))
		if strings.TrimSpace(name) == "" {
			name = video.OriginalName
		}
		runes := []rune(name)
		video.Title = string(runes[:min(200, len(runes))])
	}
	metadata := videoMetadata{video.Title, video.Description}
	if !metadata.valid() {
		writeError(w, http.StatusBadRequest, "标题须为 1 至 200 字符，简介最多 4000 字符")
		return
	}
	video.Title, video.Description = metadata.Title, metadata.Description
	if err := h.db.WithContext(r.Context()).Create(&video).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "无法保存视频记录")
		return
	}
	saved = true
	h.library.Wake()
	writeJSON(w, http.StatusAccepted, video)
}

func readUploadPart(w http.ResponseWriter, part *multipart.Part, dir string, video *model.Video) bool {
	switch part.FormName() {
	case "file":
		if video.OriginalName != "" || part.FileName() == "" {
			writeError(w, http.StatusBadRequest, "每次请选择一个视频文件")
			return false
		}
		// Strip separators from either platform. The uploaded name is never used as a disk path.
		video.OriginalName = strings.TrimSpace(filepath.Base(strings.ReplaceAll(part.FileName(), "\\", "/")))
		file, err := os.OpenFile(filepath.Join(dir, media.SourceFile), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "无法写入上传文件")
			return false
		}
		video.Size, err = io.Copy(file, io.LimitReader(part, maxVideoBytes+1))
		closeErr := file.Close()
		if err != nil {
			writeUploadReadError(w, err)
			return false
		}
		if closeErr != nil {
			writeError(w, http.StatusInternalServerError, "无法保存上传文件")
			return false
		}
		if video.Size > maxVideoBytes {
			writeError(w, http.StatusRequestEntityTooLarge, "视频不能超过 4 GiB")
			return false
		}
	case "title", "description", "transcode", "frameMode", "frameIntervalSeconds":
		value, err := io.ReadAll(io.LimitReader(part, (16<<10)+1))
		if err != nil {
			writeUploadReadError(w, err)
			return false
		}
		if len(value) > 16<<10 {
			writeError(w, http.StatusBadRequest, "上传字段内容过长")
			return false
		}
		switch part.FormName() {
		case "title":
			video.Title = string(value)
		case "description":
			video.Description = string(value)
		case "transcode":
			transcode, err := strconv.ParseBool(string(value))
			if err != nil {
				writeError(w, http.StatusBadRequest, "转码选项无效")
				return false
			}
			video.Transcode = &transcode
		case "frameMode":
			mode := string(value)
			if mode != model.FrameModeInterval && mode != model.FrameModeKeyframes {
				writeError(w, http.StatusBadRequest, "截图模式无效")
				return false
			}
			video.FrameMode = mode
		case "frameIntervalSeconds":
			seconds, err := strconv.ParseInt(strings.TrimSpace(string(value)), 10, 32)
			if err != nil || seconds < 1 {
				writeError(w, http.StatusBadRequest, "截图间隔必须是正整数，单位为秒")
				return false
			}
			video.FrameIntervalSeconds = int(seconds)
		}
	default:
		writeError(w, http.StatusBadRequest, "上传表单包含未知字段")
		return false
	}
	return true
}

func writeUploadReadError(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	var fileError *os.PathError
	switch {
	case errors.As(err, &tooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "视频不能超过 4 GiB")
	case errors.As(err, &fileError):
		writeError(w, http.StatusInternalServerError, "无法写入上传文件")
	default:
		writeError(w, http.StatusBadRequest, "上传数据不完整，请重试")
	}
}

func (h *videoHandler) update(w http.ResponseWriter, r *http.Request) {
	var input videoMetadata
	if !decodeJSON(w, r, &input) {
		return
	}
	if !input.valid() {
		writeError(w, http.StatusBadRequest, "标题须为 1 至 200 字符，简介最多 4000 字符")
		return
	}
	result := h.db.WithContext(r.Context()).Model(&model.Video{}).
		Where("id = ? AND status <> ?", r.PathValue("id"), model.VideoDeleted).
		Updates(map[string]any{"title": input.Title, "description": input.Description})
	switch {
	case result.Error != nil:
		writeError(w, http.StatusInternalServerError, "无法保存视频信息")
	case result.RowsAffected == 0:
		writeError(w, http.StatusNotFound, "找不到这个视频")
	default:
		h.adminDetail(w, r)
	}
}

func (h *videoHandler) remove(w http.ResponseWriter, r *http.Request) {
	deleted, err := h.library.Delete(r.PathValue("id"))
	switch {
	case err != nil:
		writeError(w, http.StatusInternalServerError, "无法删除视频")
	case !deleted:
		writeError(w, http.StatusNotFound, "找不到这个视频")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *videoHandler) retry(w http.ResponseWriter, r *http.Request) {
	result := h.db.WithContext(r.Context()).Model(&model.Video{}).
		Where("id = ? AND status = ?", r.PathValue("id"), model.VideoFailed).
		Updates(map[string]any{"status": model.VideoQueued, "error": ""})
	switch {
	case result.Error != nil:
		writeError(w, http.StatusInternalServerError, "无法重新处理视频")
	case result.RowsAffected == 0:
		if _, ok := h.find(w, r, false); ok {
			writeError(w, http.StatusConflict, "只有处理失败的视频可以重试")
		}
	default:
		h.library.Wake()
		w.WriteHeader(http.StatusNoContent)
	}
}
