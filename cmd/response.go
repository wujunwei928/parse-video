package cmd

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/go-resty/resty/v2"
)

const (
	ErrMissingParameter      = "MISSING_PARAMETER"
	ErrUnsupportedURL        = "UNSUPPORTED_URL"
	ErrUnsupportedSource     = "UNSUPPORTED_SOURCE"
	ErrIDParseNotSupported   = "ID_PARSE_NOT_SUPPORTED"
	ErrParseFailed           = "PARSE_FAILED"
	ErrDownloadFailed        = "DOWNLOAD_FAILED"
	ErrRequestTooLarge       = "REQUEST_TOO_LARGE"
	ErrConversionUnavailable = "CONVERSION_UNAVAILABLE"
	ErrConversionFailed      = "CONVERSION_FAILED"
	ErrUnauthorized          = "UNAUTHORIZED"
	ErrRateLimited           = "RATE_LIMITED"
	ErrInternal              = "INTERNAL_ERROR"
)

type apiResponse struct {
	Status string `json:"status"`
	Data   any    `json:"data"`
}

type apiErrorResponse struct {
	Status string   `json:"status"`
	Error  apiError `json:"error"`
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func sendSuccess(c *gin.Context, data any) {
	c.JSON(http.StatusOK, apiResponse{Status: "success", Data: data})
}

func sendError(c *gin.Context, httpStatus int, code string, message string) {
	c.JSON(httpStatus, apiErrorResponse{
		Status: "error",
		Error:  apiError{Code: code, Message: message},
	})
}

// classifyParseError 将 parser 返回的 error 统一分类为 PARSE_FAILED（422）
// parser 包返回 error 接口无类型化错误，一律归类为解析失败
func classifyParseError(err error) (int, string) {
	return 422, ErrParseFailed
}

func parseErrorMessage(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "解析超时"
	case errors.Is(err, context.Canceled):
		return "解析请求已取消"
	case errors.Is(err, resty.ErrResponseBodyTooLarge):
		return "上游响应超出大小限制"
	default:
		return "解析失败，请确认链接或视频 ID 后重试"
	}
}
