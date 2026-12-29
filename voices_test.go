package main

import (
	"crypto/md5"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

const testVoiceConfig = `{"audio":{"sample_rate":22050},"speaker_id_map":{"s0":0},"num_speakers":1,"phoneme_id_map":{"aɪ":[161]},"vowel_clusters":[["a","ɪ"]]}`

func TestParseVoiceDetails_ValidJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "voice.json")
	if err := os.WriteFile(path, []byte(testVoiceConfig), 0644); err != nil {
		t.Fatal(err)
	}
	v, err := parseVoiceDetails(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if v.Audio.SampleRate != 22050 {
		t.Fatalf("expected sample rate 22050, got %d", v.Audio.SampleRate)
	}
	if id, ok := v.SpeakerIdMap["s0"]; !ok || id != 0 {
		t.Fatalf("expected SpeakerIdMap[s0]=0, got %v", v.SpeakerIdMap)
	}
}

func TestParseVoiceDetails_InvalidJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "voice.json")
	for _, data := range []string{
		"not json", "{}", testVoiceConfig + "{}",
		strings.Replace(testVoiceConfig, "aɪ", "a", 1),
		strings.Replace(testVoiceConfig, "161", "-1", 1),
		strings.Replace(testVoiceConfig, "{", `{"phoneme_type":"unknown",`, 1),
	} {
		if err := os.WriteFile(path, []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := parseVoiceDetails(path); err == nil {
			t.Fatalf("accepted invalid configuration %s", data)
		}
	}
}

func TestParseVoiceDetails_FileNotFound(t *testing.T) {
	_, err := parseVoiceDetails("/nonexistent/path/voice.json")
	if err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestGetVoiceDetails_Cached(t *testing.T) {
	voices := Voices{}
	const name = "test-cached-voice"
	DOWNLOADED_VOICES[name] = VoiceDetails{Audio: VoiceDetailsAudio{SampleRate: 22050}}
	defer delete(DOWNLOADED_VOICES, name)

	v, err := getVoiceDetails(&voices, name)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if v.Audio.SampleRate != 22050 {
		t.Fatalf("expected cached sample rate 22050, got %d", v.Audio.SampleRate)
	}
}

func TestGetVoiceDetails_NotFound(t *testing.T) {
	voices := Voices{}
	_, err := getVoiceDetails(&voices, "missing-voice")
	if err == nil {
		t.Fatal("expected error for voice not in list")
	}
}

func TestDownloadVoiceFiles_AlreadyDownloaded(t *testing.T) {
	voices := Voices{}
	const name = "test-downloaded-voice"
	DOWNLOADED_VOICES[name] = VoiceDetails{}
	defer delete(DOWNLOADED_VOICES, name)

	if err := downloadVoiceFiles(&voices, name); err != nil {
		t.Fatalf("expected nil for already-downloaded voice, got %v", err)
	}
}

func TestDownloadVoiceFiles_NotInList(t *testing.T) {
	voices := Voices{}
	if err := downloadVoiceFiles(&voices, "missing-voice"); err == nil {
		t.Fatal("expected error for voice not in list")
	}
}

func TestDownloadVoiceFile(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		body    string
		wantErr string
	}{
		{"upstream error", http.StatusNotFound, "hello", "404"},
		{"checksum mismatch", http.StatusOK, "bad", "MD5 mismatch"},
		{"verified", http.StatusOK, "hello", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				w.Write([]byte(tc.body))
			}))
			defer server.Close()
			dir := t.TempDir()
			path := filepath.Join(dir, "test.onnx")
			err := downloadVoiceFile(server.URL, path, "5d41402abc4b2a76b9719d911017c592")
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("expected %q, got %v", tc.wantErr, err)
				}
				if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
					t.Fatalf("expected empty cache, got %v, %v", files, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != tc.body {
				t.Fatalf("unexpected download %q, %v", data, err)
			}
		})
	}
}

func TestConcurrentVoiceDownloads(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Write([]byte(testVoiceConfig))
	}))
	defer server.Close()

	oldPath, oldURL := VOICES_PATH, VOICES_REPO_BASE_URL
	VOICES_PATH, VOICES_REPO_BASE_URL = t.TempDir(), server.URL
	defer func() { VOICES_PATH, VOICES_REPO_BASE_URL = oldPath, oldURL }()

	voices := Voices{}
	for _, name := range []string{"first", "second"} {
		voices[name] = Voice{Files: map[string]File{
			name + ".onnx.json": {MD5Digest: fmt.Sprintf("%x", md5.Sum([]byte(testVoiceConfig)))},
		}}
		defer delete(DOWNLOADED_VOICES, name)
		defer voiceDownloadLocks.Delete(name)
	}

	var wg sync.WaitGroup
	start := make(chan struct{})
	for name := range voices {
		for range 16 {
			wg.Go(func() {
				<-start
				if _, err := getVoiceDetails(&voices, name); err != nil {
					t.Error(err)
				}
			})
		}
	}
	close(start)
	wg.Wait()
	if got := requests.Load(); got != int32(len(voices)) {
		t.Fatalf("expected one download per voice, got %d requests", got)
	}
}

func TestVoiceCacheAcrossRevisions(t *testing.T) {
	const name = "test-revision"
	const model = name + ".onnx"
	const config = model + ".json"
	files := map[string]string{
		model:  "new",
		config: testVoiceConfig,
	}
	voice := Voice{Files: make(map[string]File)}
	for path, data := range files {
		voice.Files[path] = File{
			SizeBytes: int64(len(data)),
			MD5Digest: fmt.Sprintf("%x", md5.Sum([]byte(data))),
		}
	}
	voices := Voices{name: voice}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Write([]byte(files[filepath.Base(r.URL.Path)]))
	}))
	defer server.Close()

	oldPath, oldURL := VOICES_PATH, VOICES_REPO_BASE_URL
	VOICES_PATH, VOICES_REPO_BASE_URL = t.TempDir(), server.URL
	defer func() { VOICES_PATH, VOICES_REPO_BASE_URL = oldPath, oldURL }()
	defer delete(DOWNLOADED_VOICES, name)
	defer delete(DOWNLOADED_VOICES, "custom")
	defer voiceDownloadLocks.Delete(name)
	for path, data := range map[string]string{
		model:              "old",
		config:             `{"audio":{"sample_rate":16000}}`,
		"custom.onnx":      "local",
		"custom.onnx.json": files[config],
	} {
		if err := os.WriteFile(filepath.Join(VOICES_PATH, path), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}

	for range 2 {
		delete(DOWNLOADED_VOICES, name)
		loadVoicesDetails(voices)
		if _, ok := cachedVoice("custom"); !ok {
			t.Fatal("missing local voice")
		}
		got, err := getVoiceDetails(&voices, name)
		if err != nil || got.Audio.SampleRate != 22050 {
			t.Fatalf("got voice %+v, %v", got, err)
		}
		if n := requests.Load(); n != 2 {
			t.Fatalf("expected one download per stale file, got %d", n)
		}
		for path, want := range files {
			data, err := os.ReadFile(filepath.Join(VOICES_PATH, path))
			if err != nil || string(data) != want {
				t.Fatalf("got %q, %v for %s", data, err, path)
			}
		}
	}
}
