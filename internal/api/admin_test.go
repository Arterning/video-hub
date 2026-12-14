package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"go-quick/internal/database"
	"go-quick/internal/model"
	"gorm.io/gorm"
)

func TestAdministratorPersistsAcrossDatabaseReopen(t *testing.T) {
	t.Setenv("GO_QUICK_DB", filepath.Join(t.TempDir(), "library.db"))

	open := func() (*gorm.DB, func()) {
		t.Helper()
		db, _, err := database.Open()
		if err != nil {
			t.Fatal(err)
		}
		sqlDB, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		close := func() { _ = sqlDB.Close() }
		t.Cleanup(close)
		return db, close
	}
	call := func(handler http.Handler, method, endpoint, body, host, remote string, headers map[string]string, cookie *http.Cookie, expected int) *httptest.ResponseRecorder {
		t.Helper()
		response := httptest.NewRecorder()
		request := httptest.NewRequest(method, "http://"+host+endpoint, strings.NewReader(body))
		request.RemoteAddr = remote
		for key, value := range headers {
			request.Header.Set(key, value)
		}
		if cookie != nil {
			request.AddCookie(cookie)
		}
		handler.ServeHTTP(response, request)
		if response.Code != expected {
			t.Fatalf("%s %s got %d (want %d): %s", method, endpoint, response.Code, expected, response.Body)
		}
		return response
	}

	const credentials = `{"username":"admin","password":"initial-password"}`
	const localHost = "127.0.0.1:5173"
	const localPeer = "127.0.0.1:48123"
	const setup = "/api/admin/setup"
	db, closeDB := open()
	handler := NewHandler(db, nil)
	response := call(handler, http.MethodGet, setup, "", localHost, localPeer, nil, nil, http.StatusOK)
	var status map[string]bool
	if err := json.NewDecoder(response.Body).Decode(&status); err != nil || !status["required"] || !status["allowed"] {
		t.Fatalf("unexpected setup status: %v (%v)", status, err)
	}
	call(handler, http.MethodPost, "/api/admin/login", credentials, localHost, localPeer, nil, nil, http.StatusServiceUnavailable)
	call(handler, http.MethodPost, setup, credentials, localHost, "192.0.2.10:48123", nil, nil, http.StatusForbidden)
	call(handler, http.MethodPost, setup, credentials, "example.invalid", localPeer, nil, nil, http.StatusForbidden)
	call(handler, http.MethodPost, setup, credentials, localHost, localPeer,
		map[string]string{"X-Forwarded-For": "192.0.2.10"}, nil, http.StatusForbidden)
	call(handler, http.MethodPost, setup, credentials, localHost, localPeer,
		map[string]string{"Origin": "http://example.invalid"}, nil, http.StatusForbidden)
	call(handler, http.MethodPost, setup, `{"username":"admin","password":"short"}`, localHost, localPeer, nil, nil, http.StatusBadRequest)

	response = call(handler, http.MethodPost, setup, credentials, localHost, localPeer,
		map[string]string{"Origin": "http://" + localHost}, nil, http.StatusNoContent)
	cookies := response.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatal("setup did not sign in the new administrator")
	}
	call(handler, http.MethodGet, "/api/settings", "", localHost, localPeer, nil, cookies[0], http.StatusOK)
	var user model.User
	if err := db.Take(&user).Error; err != nil {
		t.Fatal(err)
	}
	if user.Username != "admin" || user.Role != "admin" || len(user.PasswordSalt) != 16 ||
		len(user.PasswordHash) != 32 || string(user.PasswordHash) == "initial-password" {
		t.Fatal("database is missing the administrator credentials or password hash")
	}
	status = nil
	response = call(handler, http.MethodGet, setup, "", localHost, localPeer, nil, nil, http.StatusOK)
	if err := json.NewDecoder(response.Body).Decode(&status); err != nil || status["required"] || status["allowed"] {
		t.Fatalf("setup should be closed: %v (%v)", status, err)
	}
	call(handler, http.MethodPost, setup, `{"username":"replacement","password":"replacement-password"}`, localHost, localPeer,
		nil, nil, http.StatusConflict)
	closeDB()

	db, _ = open()
	handler = NewHandler(db, nil)
	call(handler, http.MethodPost, "/api/admin/login", credentials, localHost, localPeer, nil, nil, http.StatusNoContent)
}
