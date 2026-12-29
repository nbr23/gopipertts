package main

import (
	"bytes"
	"encoding/binary"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestPiperSynthesis(t *testing.T) {
	mode := os.Getenv("PIPER_TEST")
	if mode == "" {
		t.Skip("set PIPER_TEST=smoke or PIPER_TEST=all to run real synthesis")
	}
	voices := getAvailableVoices(VOICES_JSON_PATH)
	if mode == "smoke" {
		testSynthesis(t, voices, "en_US-amy-medium", "wav")
		return
	}
	if mode != "all" {
		t.Fatalf("invalid PIPER_TEST %q", mode)
	}
	for _, name := range []string{"en_US-amy-low", "en_US-amy-medium", "es_ES-sharvard-medium"} {
		if _, ok := voices[name]; !ok {
			t.Fatalf("missing required voice %s", name)
		}
	}
	for name := range voices {
		t.Run(name, func(t *testing.T) {
			testSynthesis(t, voices, name, "wav")
		})
	}
	testSynthesis(t, voices, "en_US-amy-medium", "mp3")
}

func testSynthesis(t *testing.T, voices Voices, name, format string) {
	t.Helper()
	voice, ok := voices[name]
	if !ok || voice.Key != name {
		t.Fatalf("invalid catalog key %q", name)
	}
	for _, suffix := range []string{".onnx", ".onnx.json"} {
		found := false
		for path, file := range voice.Files {
			if filepath.Base(path) == name+suffix && file.SizeBytes > 0 && file.MD5Digest != "" {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing file metadata for %s%s", name, suffix)
		}
	}
	details, err := getVoiceDetails(&voices, name)
	if err != nil {
		t.Fatal(err)
	}
	if details.NumSpeakers != voice.NumSpeakers || !maps.Equal(details.SpeakerIdMap, voice.SpeakerIDMap) {
		t.Fatalf("speaker metadata mismatch for %s", name)
	}
	input := TTSRequestInput{Text: "This is a voice test.", Voice: name, OutputFormat: format}
	switch voice.Language.Family {
	case "es":
		input.Text = "Esta es una prueba de voz."
	case "ja":
		input.Text = "こんにちは、今日は良い天気です。"
	case "zh":
		input.Text = "你好世界，今天天气很好。"
	case "uk":
		input.Text = "Привіт, це перевірка голосу."
	}
	for speaker, id := range details.SpeakerIdMap {
		if id < 0 || id >= details.NumSpeakers {
			t.Fatalf("invalid speaker ID %d", id)
		}
		if id == 1 {
			input.Speaker = speaker
		}
	}
	c, w := newTestContext("GET", "/api/tts", "")
	if err := streamTTS(c, input, details.SpeakerIdMap[input.Speaker], details.Audio.SampleRate); err != nil {
		t.Fatal(err)
	}
	checkAudio(t, w.Body.Bytes(), format, details.Audio.SampleRate)
}

func checkAudio(t *testing.T, audio []byte, format string, sampleRate int) {
	t.Helper()
	args := []string{"-v", "error", "-f", format}
	if format == "wav" {
		if !bytes.HasPrefix(audio, generateWAVHeader(sampleRate, 1, 16)) {
			t.Fatal("invalid streaming WAV header")
		}
		args = append(args, "-ignore_length", "1")
	} else {
		args = append(args, "-xerror")
	}
	cmd := exec.CommandContext(t.Context(), "ffmpeg", append(args, "-i", "pipe:0", "-f", "s16le", "pipe:1")...)
	cmd.Stdin = bytes.NewReader(audio)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	pcm, err := cmd.Output()
	if err != nil {
		t.Fatalf("decode %s: %v %s", format, err, &stderr)
	}
	if format == "wav" && !bytes.Equal(pcm, audio[44:]) {
		t.Fatal("decoded samples differ from WAV payload")
	}
	var audible int
	for i := 0; i+1 < len(pcm); i += 2 {
		sample := int16(binary.LittleEndian.Uint16(pcm[i:]))
		if sample > 100 || sample < -100 {
			audible++
		}
	}
	if audible < sampleRate/100 {
		t.Fatalf("only %d audible samples", audible)
	}
}
