package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestV1VideoConvertHandlerValidation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("PARSE_VIDEO_FFMPEG", filepath.Join(t.TempDir(), "missing-ffmpeg"))
	router := gin.New()
	router.POST("/api/v1/video/convert", v1VideoConvertHandler)

	cases := []struct {
		name       string
		shareText  string
		ratio      string
		wantStatus int
		wantCode   string
	}{
		{"missing share", "", "9:16", http.StatusBadRequest, ErrUnsupportedURL},
		{"unsupported ratio", "https://v.douyin.com/test/", "2:7", http.StatusBadRequest, ErrUnsupportedURL},
		{"unsupported link", "https://example.com/video.mp4", "9:16", http.StatusBadRequest, ErrUnsupportedURL},
		{"ffmpeg missing", "https://v.douyin.com/test/", "9:16", http.StatusServiceUnavailable, ErrConversionUnavailable},
		{"wide ratio accepted", "https://v.douyin.com/test/", "21:9", http.StatusServiceUnavailable, ErrConversionUnavailable},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			form := url.Values{"share_text": {test.shareText}, "ratio": {test.ratio}}
			request := httptest.NewRequest(http.MethodPost, "/api/v1/video/convert", strings.NewReader(form.Encode()))
			request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d: %s", response.Code, test.wantStatus, response.Body.String())
			}
			var body apiErrorResponse
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatalf("invalid error response: %v", err)
			}
			if body.Error.Code != test.wantCode {
				t.Fatalf("error code = %q, want %q", body.Error.Code, test.wantCode)
			}
		})
	}
}
