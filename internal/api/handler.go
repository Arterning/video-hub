package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"go-quick/internal/media"
	"go-quick/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Health struct {
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	Database  string    `json:"database"`
	Timestamp time.Time `json:"timestamp"`
}

func NewHandler(db *gorm.DB, library *media.Library) http.Handler {
	mux := http.NewServeMux()
	admin := newAdminAuth(db)
	mux.HandleFunc("GET /api/admin/setup", admin.setupStatus)
	mux.HandleFunc("POST /api/admin/setup", admin.setup)
	mux.HandleFunc("POST /api/admin/login", admin.login)
	mux.HandleFunc("POST /api/admin/logout", admin.logout)
	mux.HandleFunc("GET /api/admin/session", admin.session)
	videos := &videoHandler{db: db, library: library}
	registerVideos(mux, admin, videos)
	registerProjects(mux, admin, videos)
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, Health{Name: "Video Hub", Status: "ok", Database: "SQLite (pure Go)", Timestamp: time.Now().UTC()})
	})
	mux.HandleFunc("GET /api/settings", admin.require(func(w http.ResponseWriter, r *http.Request) {
		var settings []model.AppSetting
		if err := db.Order("key ASC").Find(&settings).Error; err != nil {
			writeError(w, http.StatusInternalServerError, "could not load settings")
			return
		}
		if settings == nil {
			settings = []model.AppSetting{}
		}
		writeJSON(w, http.StatusOK, settings)
	}))
	mux.HandleFunc("POST /api/settings", admin.require(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		}
		if !decodeJSON(w, r, &input) {
			return
		}
		input.Key = strings.TrimSpace(input.Key)
		if input.Key == "" {
			writeError(w, http.StatusBadRequest, "setting key is required")
			return
		}
		if len([]rune(input.Key)) > 160 {
			writeError(w, http.StatusBadRequest, "setting key must be 160 characters or fewer")
			return
		}
		setting := model.AppSetting{Key: input.Key, Value: input.Value}
		err := db.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "key"}},
			DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
		}).Create(&setting).Error
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not save setting")
			return
		}
		if err := db.First(&setting, "key = ?", input.Key).Error; err != nil {
			writeError(w, http.StatusInternalServerError, "could not read saved setting")
			return
		}
		writeJSON(w, http.StatusOK, setting)
	}))
	mux.HandleFunc("DELETE /api/settings/{key}", admin.require(func(w http.ResponseWriter, r *http.Request) {
		result := db.Delete(&model.AppSetting{}, "key = ?", r.PathValue("key"))
		if result.Error != nil {
			writeError(w, http.StatusInternalServerError, "could not delete setting")
			return
		}
		if result.RowsAffected == 0 {
			writeError(w, http.StatusNotFound, "setting not found")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	return http.NewCrossOriginProtection().Handler(mux)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, value any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON request")
		return false
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "request must contain one JSON object")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		http.Error(w, "could not encode response", http.StatusInternalServerError)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
