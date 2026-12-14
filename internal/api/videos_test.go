package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go-quick/internal/account"
	"go-quick/internal/database"
	"go-quick/internal/media"
	"go-quick/internal/model"
)

func TestVideoLibrary(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GO_QUICK_DB", filepath.Join(dir, "test.db"))
	t.Setenv("VIDEO_HUB_MEDIA_DIR", filepath.Join(dir, "media"))
	db, path, err := database.Open()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if created, err := account.CreateAdmin(db, "admin", "test-password"); err != nil || !created {
		t.Fatalf("initialize test administrator: created=%v, err=%v", created, err)
	}
	library, err := media.Start(db, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(library.Close)
	handler := NewHandler(db, library)

	request := func(method, path string, body io.Reader, contentType string, cookie *http.Cookie, headers map[string]string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, body)
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		for key, value := range headers {
			req.Header.Set(key, value)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Code != status {
			t.Fatalf("%s %s: got %d, want %d; response: %s", method, path, response.Code, status, response.Body)
		}
		return response
	}

	for _, endpoint := range []struct{ method, path string }{
		{"GET", "/api/settings"}, {"POST", "/api/settings"}, {"DELETE", "/api/settings/theme"},
		{"GET", "/api/admin/videos"}, {"GET", "/api/admin/videos/unknown"}, {"POST", "/api/admin/videos"},
		{"PATCH", "/api/admin/videos/unknown"}, {"DELETE", "/api/admin/videos/unknown"},
		{"POST", "/api/admin/videos/unknown/retry"},
	} {
		request(endpoint.method, endpoint.path, nil, "", nil, nil, http.StatusUnauthorized)
	}
	request("GET", "/api/videos", nil, "", nil, nil, http.StatusOK)
	request("POST", "/api/admin/login", strings.NewReader(`{"username":"visitor","password":"test-password"}`), "application/json", nil, nil, http.StatusUnauthorized)
	login := request("POST", "/api/admin/login", strings.NewReader(`{"username":"admin","password":"test-password"}`), "application/json", nil, nil, http.StatusNoContent)
	cookies := login.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("unexpected administration cookie: %v", cookies)
	}
	admin := cookies[0]
	request("GET", "/api/settings", nil, "", admin, nil, http.StatusOK)
	request("POST", "/api/settings", strings.NewReader(`{"key":"theme","value":"dark"}`), "application/json", admin, nil, http.StatusOK)
	request("DELETE", "/api/settings/theme", nil, "", admin, map[string]string{"Origin": "https://example.invalid"}, http.StatusForbidden)
	request("DELETE", "/api/settings/theme", nil, "", admin, nil, http.StatusNoContent)

	t.Run("invalid screenshot interval", func(t *testing.T) {
		for _, interval := range []string{"0", "-5", "2.5"} {
			var body bytes.Buffer
			form := multipart.NewWriter(&body)
			if err := form.WriteField("frameIntervalSeconds", interval); err != nil {
				t.Fatal(err)
			}
			if err := form.Close(); err != nil {
				t.Fatal(err)
			}
			response := request("POST", "/api/admin/videos", &body, form.FormDataContentType(), admin, nil, http.StatusBadRequest)
			if !strings.Contains(response.Body.String(), "截图间隔必须是正整数") {
				t.Fatalf("unexpected response for interval %s: %s", interval, response.Body)
			}
		}
	})

	t.Run("real video upload to playback and deletion", func(t *testing.T) {
		for _, executable := range []string{"ffmpeg", "ffprobe"} {
			if _, err := exec.LookPath(executable); err != nil {
				t.Skipf("%s is required for the media integration test", executable)
			}
		}
		t.Setenv("VIDEO_HUB_FFMPEG", "")
		t.Setenv("VIDEO_HUB_FFPROBE", "")
		fixture := filepath.Join(dir, "fixture.avi")
		output, err := exec.Command("ffmpeg", "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i",
			"testsrc2=size=160x90:rate=2", "-t", "200", "-c:v", "mpeg4", fixture).CombinedOutput()
		if err != nil {
			t.Fatalf("generate fixture: %v: %s", err, output)
		}
		content, err := os.ReadFile(fixture)
		if err != nil {
			t.Fatal(err)
		}
		uploadVideo := func(transcode bool, intervalSeconds int) model.Video {
			t.Helper()
			var body bytes.Buffer
			form := multipart.NewWriter(&body)
			if transcode {
				if err := form.WriteField("transcode", "true"); err != nil {
					t.Fatal(err)
				}
			}
			if intervalSeconds > 0 {
				if err := form.WriteField("frameIntervalSeconds", fmt.Sprint(intervalSeconds)); err != nil {
					t.Fatal(err)
				}
			}
			file, err := form.CreateFormFile("file", "原始视频.avi")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := file.Write(content); err != nil {
				t.Fatal(err)
			}
			if err := form.Close(); err != nil {
				t.Fatal(err)
			}
			upload := request("POST", "/api/admin/videos", &body, form.FormDataContentType(), admin, nil, http.StatusAccepted)
			var video model.Video
			if err := json.NewDecoder(upload.Body).Decode(&video); err != nil {
				t.Fatal(err)
			}
			if video.Title != "原始视频" {
				t.Fatalf("default title = %q", video.Title)
			}
			waitUntil(t, func() bool {
				if err := db.Take(&video, "id = ?", video.ID).Error; err != nil {
					t.Fatal(err)
				}
				if video.Status == model.VideoFailed {
					t.Fatal("video processing failed:", video.Error)
				}
				return video.Status == model.VideoReady
			})
			if video.Transcode == nil || *video.Transcode != transcode {
				t.Fatalf("upload did not persist the transcode option: want %v, got %v", transcode, video.Transcode)
			}
			return video
		}
		video := uploadVideo(true, 0)
		if video.FrameIntervalSeconds != 60 || video.FrameCount != 4 || video.Duration != 200 {
			t.Fatalf("got %d frames every %d seconds for %.2f seconds", video.FrameCount, video.FrameIntervalSeconds, video.Duration)
		}
		base := "/api/videos/" + video.ID
		request("GET", base, nil, "", nil, nil, http.StatusOK)
		request("GET", base+"/cover", nil, "", nil, nil, http.StatusOK)
		for _, second := range []string{"0", "60", "120", "180"} {
			request("GET", base+"/frames/"+second, nil, "", nil, nil, http.StatusOK)
		}
		request("GET", base+"/frames/240", nil, "", nil, nil, http.StatusNotFound)
		partial := request("GET", base+"/playback", nil, "", nil, map[string]string{"Range": "bytes=0-127"}, http.StatusPartialContent)
		if partial.Body.Len() != 128 || partial.Header().Get("Content-Type") != "video/mp4" {
			t.Fatal("video range response does not contain the requested MP4 bytes")
		}
		adminPath := "/api/admin/videos/" + video.ID
		request("PATCH", adminPath, strings.NewReader(`{"title":"新标题 100%","description":"更新简介"}`), "application/json", admin, nil, http.StatusOK)
		search := request("GET", "/api/videos?q=%E6%96%B0%E6%A0%87%E9%A2%98&page=99", nil, "", nil, nil, http.StatusOK)
		if !strings.Contains(search.Body.String(), "新标题 100%") || !strings.Contains(search.Body.String(), `"page":1`) {
			t.Fatalf("updated video is missing from the search results: %s", search.Body)
		}
		request("DELETE", adminPath, nil, "", admin, nil, http.StatusNoContent)
		request("GET", base+"/playback", nil, "", nil, nil, http.StatusNotFound)
		waitUntil(t, func() bool {
			_, err := os.Stat(library.Directory(video.ID))
			return os.IsNotExist(err)
		})

		direct := uploadVideo(false, 45)
		if direct.FrameIntervalSeconds != 45 || direct.FrameCount != 5 || direct.Duration != 200 {
			t.Fatalf("direct upload got %d frames every %d seconds for %.2f seconds", direct.FrameCount, direct.FrameIntervalSeconds, direct.Duration)
		}
		base = "/api/videos/" + direct.ID
		detail := request("GET", base, nil, "", nil, nil, http.StatusOK)
		var listed model.Video
		if err := json.NewDecoder(detail.Body).Decode(&listed); err != nil || listed.FrameIntervalSeconds != 45 {
			t.Fatalf("public video detail did not return the screenshot interval: %d, %v", listed.FrameIntervalSeconds, err)
		}
		partial = request("GET", base+"/playback", nil, "", nil, map[string]string{"Range": "bytes=0-127"}, http.StatusPartialContent)
		if !bytes.Equal(partial.Body.Bytes(), content[:128]) || partial.Header().Get("Content-Type") != "video/x-msvideo" {
			t.Fatal("direct playback did not return the original container and bytes")
		}
		request("GET", base+"/cover", nil, "", nil, nil, http.StatusOK)
		for _, second := range []string{"0", "45", "90", "135", "180"} {
			request("GET", base+"/frames/"+second, nil, "", nil, nil, http.StatusOK)
		}
		request("GET", base+"/frames/60", nil, "", nil, nil, http.StatusNotFound)
		request("GET", base+"/frames/225", nil, "", nil, nil, http.StatusNotFound)
		if _, err := os.Stat(filepath.Join(library.Directory(direct.ID), media.PlaybackFile)); !os.IsNotExist(err) {
			t.Fatalf("direct upload should have no separate playback file: %v", err)
		}
	})

	t.Run("keyframe screenshots retain original timestamps when transcoding", func(t *testing.T) {
		for _, executable := range []string{"ffmpeg", "ffprobe"} {
			if _, err := exec.LookPath(executable); err != nil {
				t.Skipf("%s is required for the media integration test", executable)
			}
		}
		t.Setenv("VIDEO_HUB_FFMPEG", "")
		t.Setenv("VIDEO_HUB_FFPROBE", "")
		fixture := filepath.Join(dir, "keyframes.mp4")
		output, err := exec.Command("ffmpeg", "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i",
			"color=blue:size=160x90:rate=5:duration=4", "-c:v", "libx264", "-threads", "1", "-g", "50",
			"-sc_threshold", "0", "-force_key_frames", "0,1.2,2.6", fixture).CombinedOutput()
		if err != nil {
			t.Fatalf("generate keyframe fixture: %v: %s", err, output)
		}
		content, err := os.ReadFile(fixture)
		if err != nil {
			t.Fatal(err)
		}
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		if err := form.WriteField("frameMode", "keyframes"); err != nil {
			t.Fatal(err)
		}
		if err := form.WriteField("transcode", "true"); err != nil {
			t.Fatal(err)
		}
		part, err := form.CreateFormFile("file", "keyframes.mp4")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(content); err != nil {
			t.Fatal(err)
		}
		if err := form.Close(); err != nil {
			t.Fatal(err)
		}
		response := request("POST", "/api/admin/videos", &body, form.FormDataContentType(), admin, nil, http.StatusAccepted)
		var video model.Video
		if err := json.NewDecoder(response.Body).Decode(&video); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, func() bool {
			if err := db.Take(&video, "id = ?", video.ID).Error; err != nil {
				t.Fatal(err)
			}
			if video.Status == model.VideoFailed {
				t.Fatal("keyframe processing failed:", video.Error)
			}
			return video.Status == model.VideoReady
		})
		if video.FrameMode != model.FrameModeKeyframes || video.FrameCount != 3 {
			t.Fatalf("unexpected frame settings: mode %s, count %d", video.FrameMode, video.FrameCount)
		}
		base := "/api/videos/" + video.ID
		response = request("GET", base+"/keyframes", nil, "", nil, nil, http.StatusOK)
		var timestamps []float64
		if err := json.NewDecoder(response.Body).Decode(&timestamps); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(timestamps, []float64{0, 1.2, 2.6}) {
			t.Fatalf("unexpected keyframe timestamps: %v", timestamps)
		}
		for index := range timestamps {
			response = request("GET", fmt.Sprintf("%s/keyframes/%d", base, index), nil, "", nil, nil, http.StatusOK)
			if !bytes.HasPrefix(response.Body.Bytes(), []byte{0xff, 0xd8}) {
				t.Fatalf("keyframe %d did not return a JPEG", index)
			}
		}
		request("GET", base+"/cover", nil, "", nil, nil, http.StatusOK)
		request("GET", base+"/keyframes/3", nil, "", nil, nil, http.StatusNotFound)
		request("GET", base+"/frames/0", nil, "", nil, nil, http.StatusNotFound)
	})

	t.Run("visitor search paginates ready videos", func(t *testing.T) {
		var fixtures []model.Video
		for index := range 25 {
			fixtures = append(fixtures, model.Video{
				ID: fmt.Sprintf("fixture-%02d", index), Title: "录像", OriginalName: "记录100%.mp4", Status: model.VideoReady,
			})
		}
		fixtures = append(fixtures,
			model.Video{ID: "queued", Title: "录像", OriginalName: "记录100%.mp4", Status: model.VideoQueued},
			model.Video{ID: "other", Title: "录像", OriginalName: "记录1000.mp4", Status: model.VideoReady},
		)
		if err := db.Create(&fixtures).Error; err != nil {
			t.Fatal(err)
		}
		for _, page := range []int{1, 2} {
			response := request("GET", fmt.Sprintf("/api/videos?q=100%%25&page=%d", page), nil, "", nil, nil, http.StatusOK)
			var result struct {
				Items []model.Video
				Total int
				Page  int
				Pages int
			}
			if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
				t.Fatal(err)
			}
			if result.Total != 25 || result.Pages != 2 || result.Page != page || len(result.Items) != [2]int{24, 1}[page-1] {
				t.Fatalf("unexpected result for page %d: page=%d, pages=%d, total=%d, items=%d",
					page, result.Page, result.Pages, result.Total, len(result.Items))
			}
		}
	})

	request("POST", "/api/admin/logout", nil, "", admin, nil, http.StatusNoContent)
	request("GET", "/api/settings", nil, "", admin, nil, http.StatusUnauthorized)
}

func waitUntil(t *testing.T, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatal("video state did not change before the deadline")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
