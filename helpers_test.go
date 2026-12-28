package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestMain(m *testing.M) {
	if pcm, ok := os.LookupEnv("GOPIPERTTS_TEST_PCM"); ok {
		if filepath.Base(os.Args[0]) == "ffmpeg" {
			io.Copy(os.Stdout, os.Stdin)
		} else {
			io.Copy(io.Discard, os.Stdin)
			io.WriteString(os.Stdout, pcm)
		}
		return
	}
	gin.SetMode(gin.TestMode)
	m.Run()
}

func newTestContext(method, path, body string) (*gin.Context, *httptest.ResponseRecorder) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	var req *http.Request
	if body != "" {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	} else {
		req = httptest.NewRequest(method, path, nil)
	}
	c.Request = req
	return c, w
}
