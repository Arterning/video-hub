package api

import (
	"crypto/rand"
	"errors"
	"net/http"
	"os"
	"sort"
	"strings"

	"go-quick/internal/model"
	"gorm.io/gorm"
)

func registerProjects(mux *http.ServeMux, admin *adminAuth, h *videoHandler) {
	const root = "/api/admin/projects"
	routes := map[string]http.HandlerFunc{
		"GET " + root:                                        h.projects,
		"POST " + root:                                       h.createProject,
		"GET " + root + "/{project}":                         h.project,
		"PUT " + root + "/{project}":                         h.saveProject,
		"DELETE " + root + "/{project}":                      h.removeProject,
		"POST " + root + "/{project}/assets":                 h.uploadAsset,
		"DELETE " + root + "/{project}/assets/{asset}":       h.removeAsset,
		"POST " + root + "/{project}/library":                h.importVideo,
		"GET " + root + "/{project}/assets/{asset}/{file}":   h.assetFile,
		"POST " + root + "/{project}/assets/{asset}/preview": h.previewAsset,
		"POST " + root + "/{project}/export":                 h.exportProject,
		"POST " + root + "/{project}/tasks/{task}/retry":     h.retryTask,
		"GET " + root + "/{project}/tasks/{task}/download":   h.downloadExport,
		"POST " + root + "/{project}/tasks/{task}/publish":   h.publishExport,
	}
	for pattern, handler := range routes {
		mux.HandleFunc(pattern, admin.require(handler))
	}
}

type taskView struct {
	model.EditTask
	Percent int `json:"percent"`
}

func (h *videoHandler) taskView(task model.EditTask) taskView {
	result := taskView{EditTask: task}
	if task.Status == model.VideoReady {
		result.Percent = 100
	}
	if task.Status == model.VideoProcessing {
		if progress := h.library.Progress(task.ID); progress != nil {
			result.Percent = progress.Completed
		}
	}
	return result
}

func (h *videoHandler) projects(w http.ResponseWriter, r *http.Request) {
	db := h.db.WithContext(r.Context())
	var projects []model.Project
	if err := db.Where("deleted = ?", false).Order("updated_at desc").Find(&projects).Error; err != nil {
		writeError(w, 500, "无法读取剪辑项目")
		return
	}
	var exports []model.EditTask
	if err := db.Omit("timeline").Where("kind = ?", model.TaskExport).Order("created_at desc").Find(&exports).Error; err != nil {
		writeError(w, 500, "无法读取导出状态")
		return
	}
	latest := map[string]taskView{}
	for _, task := range exports {
		if _, ok := latest[task.ProjectID]; !ok {
			latest[task.ProjectID] = h.taskView(task)
		}
	}
	items := make([]map[string]any, 0, len(projects))
	for _, project := range projects {
		item := map[string]any{"id": project.ID, "name": project.Name, "updatedAt": project.UpdatedAt, "duration": project.Timeline.Duration()}
		if task, ok := latest[project.ID]; ok {
			item["export"] = task
		}
		items = append(items, item)
	}
	writeJSON(w, 200, items)
}

func (h *videoHandler) findProject(w http.ResponseWriter, r *http.Request) (model.Project, bool) {
	var project model.Project
	err := h.db.WithContext(r.Context()).Take(&project, "id = ? AND deleted = ?", r.PathValue("project"), false).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		writeError(w, 404, "找不到剪辑项目")
	} else if err != nil {
		writeError(w, 500, "无法读取剪辑项目")
	}
	return project, err == nil
}

func (h *videoHandler) project(w http.ResponseWriter, r *http.Request) {
	project, ok := h.findProject(w, r)
	if !ok {
		return
	}
	db := h.db.WithContext(r.Context())
	var assets []model.Asset
	var tasks []model.EditTask
	if db.Where("project_id = ? AND removed = ?", project.ID, false).Order("created_at").Find(&assets).Error != nil ||
		db.Omit("timeline").Where("project_id = ? AND (kind = ? OR asset_id IN (SELECT id FROM assets WHERE removed = ?))", project.ID, model.TaskExport, false).Order("created_at desc").Find(&tasks).Error != nil {
		writeError(w, 500, "无法读取素材和导出任务")
		return
	}
	views := make([]taskView, 0, len(tasks))
	for _, task := range tasks {
		views = append(views, h.taskView(task))
	}
	writeJSON(w, 200, map[string]any{"project": project, "assets": assets, "tasks": views})
}

func (h *videoHandler) createProject(w http.ResponseWriter, r *http.Request) {
	var input struct {
		VideoID string `json:"videoId"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	project := model.Project{ID: rand.Text(), Name: "未命名剪辑", Revision: 1, Timeline: model.Timeline{Video: []model.Clip{}, Audio: []model.Clip{}}}
	dir := h.library.ProjectDir(project.ID)
	if err := os.Mkdir(dir, 0700); err != nil {
		writeError(w, 500, "无法创建项目目录")
		return
	}
	err := h.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if input.VideoID != "" {
			asset, err := h.addLibraryAsset(tx, project.ID, input.VideoID)
			if err != nil {
				return err
			}
			project.Name = asset.Name
			project.Timeline.Video = append(project.Timeline.Video, model.Clip{ID: rand.Text(), AssetID: asset.ID, Out: asset.Duration, Volume: 1})
		}
		return tx.Create(&project).Error
	})
	if err != nil {
		_ = os.RemoveAll(dir)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, 404, "视频不可用")
		} else {
			writeError(w, 500, "无法创建剪辑项目")
		}
		return
	}
	h.library.Wake()
	writeJSON(w, 201, project)
}

func validTimeline(t model.Timeline, assets []model.Asset) bool {
	sources := map[string]model.Asset{}
	for _, asset := range assets {
		sources[asset.ID] = asset
	}
	ids := map[string]bool{}
	for track, clips := range [][]model.Clip{t.Video, t.Audio} {
		var lastEnd int64
		for _, clip := range clips {
			asset, ok := sources[clip.AssetID]
			if !ok || clip.ID == "" || ids[clip.ID] || clip.Volume < 0 || clip.Volume > 1 ||
				clip.In < 0 || clip.Out <= clip.In || clip.Out > asset.Duration || clip.Start < 0 {
				return false
			}
			ids[clip.ID] = true
			if track == 0 && (asset.Width == 0 || clip.Start != 0) {
				return false
			}
			if track == 1 {
				if !asset.HasAudio || clip.Start < lastEnd || clip.Start > 1e12 {
					return false
				}
				lastEnd = clip.Start + clip.Out - clip.In
			}
		}
	}
	return true
}

func (h *videoHandler) saveProject(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Revision int            `json:"revision"`
		Name     string         `json:"name"`
		Timeline model.Timeline `json:"timeline"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	project, ok := h.findProject(w, r)
	if !ok {
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	db := h.db.WithContext(r.Context())
	if input.Name == "" || len([]rune(input.Name)) > 200 {
		writeError(w, 400, "请检查项目名称、素材、剪辑范围和音频轨道的位置")
		return
	}
	if input.Timeline.Video == nil {
		input.Timeline.Video = []model.Clip{}
	}
	if input.Timeline.Audio == nil {
		input.Timeline.Audio = []model.Clip{}
	}
	project.Name, project.Timeline, project.Revision = input.Name, input.Timeline, input.Revision+1
	var changed int64
	err := db.Transaction(func(tx *gorm.DB) error {
		var assets []model.Asset
		if err := tx.Where("project_id = ? AND removed = ?", project.ID, false).Find(&assets).Error; err != nil {
			return err
		}
		if !validTimeline(input.Timeline, assets) {
			return errInvalidTimeline
		}
		result := tx.Model(&project).Where("revision = ? AND deleted = ?", input.Revision, false).Select("name", "timeline", "revision", "updated_at").Updates(&project)
		changed = result.RowsAffected
		return result.Error
	})
	if errors.Is(err, errInvalidTimeline) {
		writeError(w, 400, "请检查项目素材、剪辑范围和音频轨道的位置")
		return
	}
	if err != nil {
		writeError(w, 500, "保存项目失败")
		return
	}
	if changed == 0 {
		writeError(w, 409, "项目已在其他页面修改，请刷新后继续")
		return
	}
	writeJSON(w, 200, project)
}

func (h *videoHandler) removeProject(w http.ResponseWriter, r *http.Request) {
	project, ok := h.findProject(w, r)
	if !ok {
		return
	}
	result := h.db.WithContext(r.Context()).Model(&project).
		Where("NOT EXISTS (SELECT 1 FROM edit_tasks WHERE project_id = ? AND status IN ?)", project.ID, []string{model.VideoQueued, model.VideoProcessing}).
		Update("deleted", true)
	if result.Error != nil {
		writeError(w, 500, "删除项目失败")
		return
	}
	if result.RowsAffected == 0 {
		writeError(w, 409, "请等待项目中的任务完成后再删除")
		return
	}
	h.library.Wake()
	w.WriteHeader(204)
}

func (h *videoHandler) references(w http.ResponseWriter, r *http.Request) {
	var names []string
	err := h.db.WithContext(r.Context()).Model(&model.Project{}).Where("deleted = ? AND id IN (SELECT project_id FROM assets WHERE video_id = ?)", false, r.PathValue("id")).Pluck("name", &names).Error
	if err != nil {
		writeError(w, 500, "无法检查关联项目")
		return
	}
	sort.Strings(names)
	writeJSON(w, 200, names)
}
