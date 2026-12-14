package api

import (
	"crypto/rand"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"go-quick/internal/account"
	"gorm.io/gorm"
)

const (
	adminCookie = "video_hub_admin"
	sessionLife = 24 * time.Hour
)

type adminAuth struct {
	db       *gorm.DB
	secure   bool
	mu       sync.Mutex
	sessions map[string]time.Time
	loginMu  sync.Mutex
	failures int
	resetAt  time.Time
}

type adminCredentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func newAdminAuth(db *gorm.DB) *adminAuth {
	return &adminAuth{
		db:       db,
		secure:   os.Getenv("VIDEO_HUB_SECURE_COOKIE") == "1",
		sessions: make(map[string]time.Time),
	}
}

func (a *adminAuth) setupStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	user, err := account.Admin(a.db.WithContext(r.Context()))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "无法读取管理员状态")
		return
	}
	required := user.ID == 0
	writeJSON(w, http.StatusOK, map[string]bool{"required": required, "allowed": required && localSetup(r)})
}

func (a *adminAuth) setup(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !localSetup(r) {
		writeError(w, http.StatusForbidden, "请在运行视频库的电脑上通过本机地址完成首次设置")
		return
	}
	a.loginMu.Lock()
	defer a.loginMu.Unlock()
	db := a.db.WithContext(r.Context())
	user, err := account.Admin(db)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "无法读取管理员状态")
		return
	}
	if user.ID != 0 {
		writeError(w, http.StatusConflict, "管理员账号已创建，请直接登录")
		return
	}
	var input adminCredentials
	if !decodeJSON(w, r, &input) {
		return
	}
	input.Username = strings.TrimSpace(input.Username)
	passwordLength := utf8.RuneCountInString(input.Password)
	if input.Username == "" || utf8.RuneCountInString(input.Username) > 64 ||
		strings.TrimSpace(input.Password) == "" || passwordLength < 8 || passwordLength > 128 {
		writeError(w, http.StatusBadRequest, "账号须为 1 至 64 字符，密码须为 8 至 128 字符")
		return
	}
	created, err := account.CreateAdmin(db, input.Username, input.Password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "无法创建管理员账号")
		return
	}
	if !created {
		writeError(w, http.StatusConflict, "管理员账号已创建，请直接登录")
		return
	}
	a.startSession(w, r)
	w.WriteHeader(http.StatusNoContent)
}

func localSetup(r *http.Request) bool {
	// A loopback reverse proxy can also reach Go, so check the browser-facing host.
	host := r.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	host = strings.Trim(host, "[]")
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	return err == nil && net.ParseIP(peer).IsLoopback() &&
		(strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()) &&
		r.Header.Get("Forwarded") == "" && r.Header.Get("X-Forwarded-For") == "" && r.Header.Get("X-Real-IP") == ""
}

func (a *adminAuth) login(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var input adminCredentials
	if !decodeJSON(w, r, &input) {
		return
	}
	a.loginMu.Lock()
	defer a.loginMu.Unlock()
	now := time.Now()
	if !now.Before(a.resetAt) {
		a.failures = 0
		a.resetAt = now.Add(time.Minute)
	}
	if a.failures >= 10 {
		w.Header().Set("Retry-After", "60")
		writeError(w, http.StatusTooManyRequests, "尝试次数过多，请一分钟后再试")
		return
	}
	user, err := account.Admin(a.db.WithContext(r.Context()))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "无法读取管理员账号")
		return
	}
	if user.ID == 0 {
		writeError(w, http.StatusServiceUnavailable, "服务器尚未初始化管理员账号")
		return
	}
	if !account.Verify(user, input.Username, input.Password) {
		a.failures++
		writeError(w, http.StatusUnauthorized, "管理员账号或密码错误")
		return
	}
	a.failures = 0
	a.startSession(w, r)
	w.WriteHeader(http.StatusNoContent)
}

func (a *adminAuth) startSession(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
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
