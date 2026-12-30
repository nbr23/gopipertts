package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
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
		"--output-file", "-",
		"--data-dir", getEnv("PIPER_DATA_DIR", "/usr/share/piper"),
	}
	if speaker > 0 {
		cmdArgs = append(cmdArgs, "--speaker", strconv.Itoa(speaker))
	}
	if lengthScale > 0 && lengthScale != 1.0 {
		cmdArgs = append(cmdArgs, "--length-scale", strconv.FormatFloat(lengthScale, 'f', -1, 64))
	}
	return exec.CommandContext(ctx, PIPER_BINARY, cmdArgs...)
}

func buildFfmpegCmd(ctx context.Context, sampleRate int) *exec.Cmd {
	return exec.CommandContext(ctx, "ffmpeg",
		"-loglevel", "error",
		"-f", "f32le",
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
	cmd.Stderr = new(bytes.Buffer)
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
	err := cmd.Wait()
	if stderr := cmd.Stderr.(*bytes.Buffer); err != nil && cmd.ProcessState.ExitCode() > 0 && stderr.Len() > 0 {
		tail := stderr.Bytes()
		err = fmt.Errorf("%w: %s", err, bytes.TrimSpace(tail[max(0, len(tail)-1024):]))
	}
	return errors.Join(streamErr, err)
}

func readPiperHeader(audio *bufio.Reader, sampleRate int) error {
	var header [44]byte
	if _, err := io.ReadFull(audio, header[:]); err != nil {
		return err
	}
	expected := generateWAVHeader(sampleRate, 1, 32)
	expected[20] = 3
	if string(header[:4]) != "RIFF" || !bytes.Equal(header[8:40], expected[8:40]) {
		return errors.New("expected mono float32 WAV from piper")
	}
	_, err := audio.Peek(4)
	return err
}

type piperPCM struct {
	src        *bufio.Reader
	sampleRate int
	available  int
}

func (p *piperPCM) Read(b []byte) (int, error) {
	for p.available == 0 {
		next, err := p.src.Peek(4)
		if err == io.EOF && len(next) > 0 {
			return 0, io.ErrUnexpectedEOF
		}
		if err != nil {
			return 0, err
		}
		// Piper starts a new WAV for each input line. As a float32 sample, "RIFF"
		// would be far outside the audio range, so it can only be a header.
		if string(next) == "RIFF" {
			if err := readPiperHeader(p.src, p.sampleRate); err != nil {
				return 0, fmt.Errorf("invalid piper header: %w", err)
			}
			continue
		}
		data, _ := p.src.Peek(p.src.Buffered() / 4 * 4)
		for p.available < len(data) && string(data[p.available:p.available+4]) != "RIFF" {
			p.available += 4
		}
	}
	n, err := p.src.Read(b[:min(len(b), p.available)])
	p.available -= n
	return n, err
}

func streamWAV(c *gin.Context, audio *bufio.Reader, sampleRate int) error {
	if err := writeWavStreamHttpHeaders(c, sampleRate, 1, 16); err != nil {
		return err
	}
	var pcm [2048]byte
	for {
		if _, err := audio.Peek(4); err != nil {
			if err == io.EOF && audio.Buffered() == 0 {
				return nil
			}
			return fmt.Errorf("incomplete piper sample: %w", err)
		}
		n := min(audio.Buffered()/4, len(pcm)/2)
		data, _ := audio.Peek(n * 4)
		for i := range n {
			f := math.Float32frombits(binary.LittleEndian.Uint32(data[4*i:]))
			sample := int16(max(-32768, min(32767, f*32768)))
			binary.LittleEndian.PutUint16(pcm[2*i:], uint16(sample))
		}
		audio.Discard(n * 4)
		if _, err := c.Writer.Write(pcm[:n*2]); err != nil {
			return err
		}
		c.Writer.Flush()
	}
}

func streamTTS(c *gin.Context, input TTSRequestInput, speaker, sampleRate int) (err error) {
	if logInput {
		fmt.Println(strconv.Quote(input.Text))
	}
	lengthScale := speedToLengthScale(input.Speed)
	var lines bytes.Buffer
	encoder := json.NewEncoder(&lines)
	for _, chunk := range splitText(input.Text, chunkCostLimit(lengthScale)) {
		if err := encoder.Encode(map[string]string{"text": chunk}); err != nil {
			return err
		}
	}
	ctx := c.Request.Context()
	piper := buildPiperCmd(ctx, input.Voice, speaker, lengthScale)
	piper.Stdin = &lines
	log.Println("running piper command:", piper)
	stdout, err := startAudioCommand(piper)
	if err != nil {
		return fmt.Errorf("failed to start piper: %w", err)
	}
	defer func() { err = finishAudioCommand(piper, err) }()

	audio := bufio.NewReader(stdout)
	if err := readPiperHeader(audio, sampleRate); err != nil {
		return fmt.Errorf("invalid piper output for voice %q: %w", input.Voice, err)
	}
	pcm := bufio.NewReader(&piperPCM{src: audio, sampleRate: sampleRate})

	if input.OutputFormat == "wav" {
		return streamWAV(c, pcm, sampleRate)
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
