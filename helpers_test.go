package main

import (
	"encoding/json"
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
			var input struct{ Text string }
			if err := json.NewDecoder(os.Stdin).Decode(&input); err != nil || input.Text != "hello" {
				os.Exit(1)
			}
			if pcm != "" {
				header := generateWAVHeader(22050, 1, 32)
				header[20] = 3
				os.Stdout.Write(header)
			}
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
