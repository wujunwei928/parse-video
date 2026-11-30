package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestValidateBatchInputsAllowsMoreThanEightItems(t *testing.T) {
	items := make([]string, 9)
	for index := range items {
		items[index] = fmt.Sprintf("https://example.com/video/%d", index)
	}

	if message := validateBatchInputs(items); message != "" {
		t.Fatalf("validateBatchInputs() rejected %d items: %s", len(items), message)
	}
}

func TestBatchRequestTooLargeErrorExplainsLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	response := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(response)

	if !sendBatchRequestTooLarge(context, &http.MaxBytesError{Limit: maxBatchJSONBodyBytes}) {
		t.Fatal("sendBatchRequestTooLarge() did not handle the size error")
	}
	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusRequestEntityTooLarge)
	}
	var body apiErrorResponse
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid error response: %v", err)
	}
	if body.Error.Code != ErrRequestTooLarge || body.Error.Message != "请求超过 100 MiB，请减少输入项后重试" {
		t.Fatalf("error = %#v, want explicit 100 MiB message", body.Error)
	}
}
