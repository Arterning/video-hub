package api

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"os"
	"sync"
	"time"
)

const (
	adminCookie = "video_hub_admin"
	sessionLife = 24 * time.Hour
)

type adminAuth struct {
	enabled  bool
	username [32]byte
	password [32]byte
	secure   bool
	mu       sync.Mutex
	sessions map[string]time.Time
	failures int
	resetAt  time.Time
}

func newAdminAuth() *adminAuth {
	username := os.Getenv("VIDEO_HUB_ADMIN_USERNAME")
	if username == "" {
		username = "admin"
	}
	password := os.Getenv("VIDEO_HUB_ADMIN_PASSWORD")
	return &adminAuth{
		enabled:  password != "",
		username: sha256.Sum256([]byte(username)),
		password: sha256.Sum256([]byte(password)),
		secure:   os.Getenv("VIDEO_HUB_SECURE_COOKIE") == "1",
		sessions: make(map[string]time.Time),
	}
}

func (a *adminAuth) login(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !a.enabled {
		writeError(w, http.StatusServiceUnavailable, "服务器尚未配置管理员密码")
		return
	}
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	username := sha256.Sum256([]byte(input.Username))
	password := sha256.Sum256([]byte(input.Password))
	match := subtle.ConstantTimeCompare(username[:], a.username[:]) &
		subtle.ConstantTimeCompare(password[:], a.password[:])
	now := time.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	if !now.Before(a.resetAt) {
		a.failures = 0
		a.resetAt = now.Add(time.Minute)
	}
	if a.failures >= 10 {
		w.Header().Set("Retry-After", "60")
		writeError(w, http.StatusTooManyRequests, "尝试次数过多，请一分钟后再试")
		return
	}
	if match != 1 {
		a.failures++
		writeError(w, http.StatusUnauthorized, "管理员账号或密码错误")
		return
	}
	a.failures = 0
	for token, expires := range a.sessions {
		if !now.Before(expires) {
			delete(a.sessions, token)
		}
	}
	if previous, err := r.Cookie(adminCookie); err == nil {
		delete(a.sessions, previous.Value)
	}
	token := rand.Text()
	a.sessions[token] = now.Add(sessionLife)
	a.setCookie(w, r, token, int(sessionLife.Seconds()))
	w.WriteHeader(http.StatusNoContent)
}

func (a *adminAuth) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(adminCookie); err == nil {
		a.mu.Lock()
		delete(a.sessions, cookie.Value)
		a.mu.Unlock()
	}
	a.setCookie(w, r, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func (a *adminAuth) setCookie(w http.ResponseWriter, r *http.Request, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: adminCookie, Value: token, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: a.secure || r.TLS != nil, SameSite: http.SameSiteStrictMode})
}

func (a *adminAuth) authenticated(r *http.Request) bool {
	cookie, err := r.Cookie(adminCookie)
	if err != nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return time.Now().Before(a.sessions[cookie.Value])
}

func (a *adminAuth) session(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]bool{"authenticated": a.authenticated(r)})
}

func (a *adminAuth) require(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !a.authenticated(r) {
			writeError(w, http.StatusUnauthorized, "请先登录管理员账号")
			return
		}
		next(w, r)
	}
}
