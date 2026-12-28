package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"sync"

	"github.com/gin-gonic/gin"
)

var (
	processMu  sync.Mutex
	processMap = make(map[int]*os.Process)
)

func trackProcess(p *os.Process) {
	processMu.Lock()
	processMap[p.Pid] = p
	processMu.Unlock()
}

func untrackProcess(p *os.Process) {
	processMu.Lock()
	delete(processMap, p.Pid)
	processMu.Unlock()
}

func killAllProcesses() {
	processMu.Lock()
	defer processMu.Unlock()
	for _, p := range processMap {
		p.Kill()
	}
}

func streamAudio(c *gin.Context, audio io.Reader) error {
	buffer := make([]byte, 4096)
	for {
		n, err := audio.Read(buffer)
		if n > 0 {
			if _, writeErr := c.Writer.Write(buffer[:n]); writeErr != nil {
				return writeErr
			}
			c.Writer.Flush()
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// speedToLengthScale converts a playback speed multiplier into piper's
// length_scale, which is inversely proportional to speed. Non-positive
// speeds fall back to normal speed.
func speedToLengthScale(speed float64) float64 {
	if speed <= 0 {
		return 1.0
	}
	return 1.0 / speed
}

func buildPiperCmd(ctx context.Context, voice string, speaker int, lengthScale float64) *exec.Cmd {
	cmdArgs := []string{
		"--model", fmt.Sprintf("%s/%s.onnx", VOICES_PATH, voice),
		"--config", fmt.Sprintf("%s/%s.onnx.json", VOICES_PATH, voice),
		"--json-input",
		"--output-raw",
	}
	if speaker > 0 {
		cmdArgs = append(cmdArgs, "--speaker-id", strconv.Itoa(speaker))
	}
	if lengthScale > 0 && lengthScale != 1.0 {
		cmdArgs = append(cmdArgs, "--length-scale", strconv.FormatFloat(lengthScale, 'f', -1, 64))
	}
	return exec.CommandContext(ctx, PIPER_BINARY, cmdArgs...)
}

func buildFfmpegCmd(ctx context.Context, sampleRate int) *exec.Cmd {
	return exec.CommandContext(ctx, "ffmpeg",
		"-f", "s16le",
		"-ar", strconv.Itoa(sampleRate),
		"-ac", "1",
		"-i", "pipe:0",
		"-f", "mp3",
		"-codec:a", "libmp3lame",
		"-id3v2_version", "0",
		"pipe:1",
	)
}

func startAudioCommand(cmd *exec.Cmd) (io.ReadCloser, error) {
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	trackProcess(cmd.Process)
	return stdout, nil
}

func finishAudioCommand(cmd *exec.Cmd, streamErr error) error {
	defer untrackProcess(cmd.Process)
	if streamErr != nil {
		cmd.Process.Kill()
	}
	return errors.Join(streamErr, cmd.Wait())
}

// buildPiperInput marshals the JSON line fed to piper on stdin. The speaker
// must be passed here rather than (only) via the --speaker-id CLI flag:
// released piper binaries ignore --speaker-id, but honor the per-line
// "speaker_id" field of --json-input.
func buildPiperInput(text string, speaker int) ([]byte, error) {
	payload := map[string]interface{}{"text": text}
	if speaker > 0 {
		payload["speaker_id"] = speaker
	}
	return json.Marshal(payload)
}

func streamTTS(c *gin.Context, input TTSRequestInput, speaker, sampleRate int) (err error) {
	if logInput {
		fmt.Println(strconv.Quote(input.Text))
	}
	data, err := buildPiperInput(input.Text, speaker)
	if err != nil {
		return err
	}
	ctx := c.Request.Context()
	piper := buildPiperCmd(ctx, input.Voice, speaker, speedToLengthScale(input.Speed))
	piper.Stdin = bytes.NewReader(data)
	log.Println("running piper command:", piper)
	stdout, err := startAudioCommand(piper)
	if err != nil {
		return fmt.Errorf("failed to start piper: %w", err)
	}
	defer func() { err = finishAudioCommand(piper, err) }()

	pcm := bufio.NewReader(stdout)
	if _, err := pcm.Peek(2); err != nil {
		return fmt.Errorf("piper produced no audio for voice %q: %w", input.Voice, err)
	}

	if input.OutputFormat == "wav" {
		if err := writeWavStreamHttpHeaders(c, sampleRate, 1, 16); err != nil {
			return err
		}
		return streamAudio(c, pcm)
	}

	ffmpeg := buildFfmpegCmd(ctx, sampleRate)
	ffmpeg.Stdin = pcm
	output, err := startAudioCommand(ffmpeg)
	if err != nil {
		return fmt.Errorf("failed to start ffmpeg: %w", err)
	}
	defer func() { err = finishAudioCommand(ffmpeg, err) }()
	defer stdout.Close()

	mp3 := bufio.NewReader(output)
	if _, err := mp3.Peek(1); err != nil {
		return fmt.Errorf("ffmpeg produced no output: %w", err)
	}
	c.Header("Content-Type", "audio/mpeg")
	c.Header("Transfer-Encoding", "chunked")
	c.Header("Connection", "keep-alive")
	c.Writer.WriteHeader(http.StatusOK)
	return streamAudio(c, mp3)
}
