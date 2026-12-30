package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"strings"
	"testing"
	"testing/iotest"
)

func TestSpeedToLengthScale(t *testing.T) {
	tests := []struct {
		speed float64
		want  float64
	}{
		{1.0, 1.0},
		{2.0, 0.5},
		{0.5, 2.0},
		{0, 1.0},
		{-1.0, 1.0},
	}
	for _, tt := range tests {
		if got := speedToLengthScale(tt.speed); got != tt.want {
			t.Errorf("speedToLengthScale(%v) = %v, want %v", tt.speed, got, tt.want)
		}
	}
}

func hasFlagWithValue(args []string, flag, value string) bool {
	for i, a := range args {
		if a == flag {
			return i+1 < len(args) && args[i+1] == value
		}
	}
	return false
}

func TestBuildPiperCmd_LengthScale(t *testing.T) {
	cmd := buildPiperCmd(t.Context(), "en_US-amy-low", 0, 0.5)
	if !hasFlagWithValue(cmd.Args, "--length-scale", "0.5") {
		t.Fatalf("expected --length-scale 0.5 in args, got %v", cmd.Args)
	}
}

func TestBuildPiperCmd_NormalSpeedOmitsLengthScale(t *testing.T) {
	cmd := buildPiperCmd(t.Context(), "en_US-amy-low", 0, 1.0)
	for _, a := range cmd.Args {
		if a == "--length-scale" {
			t.Fatalf("expected no --length-scale at speed 1.0, got %v", cmd.Args)
		}
	}
}

func TestBuildPiperCmd_NonPositiveLengthScaleOmitsFlag(t *testing.T) {
	cmd := buildPiperCmd(t.Context(), "en_US-amy-low", 0, 0)
	for _, a := range cmd.Args {
		if a == "--length-scale" {
			t.Fatalf("expected no --length-scale for non-positive value, got %v", cmd.Args)
		}
	}
}

func TestBuildPiperCmd_SpeakerId(t *testing.T) {
	cmd := buildPiperCmd(t.Context(), "en_US-amy-low", 3, 1.0)
	if !hasFlagWithValue(cmd.Args, "--speaker", "3") || !hasFlagWithValue(cmd.Args, "--output-file", "-") {
		t.Fatalf("expected speaker 3 and WAV on stdout, got %v", cmd.Args)
	}
	if !strings.Contains(strings.Join(cmd.Args, " "), "en_US-amy-low.onnx") {
		t.Fatalf("expected model path in args, got %v", cmd.Args)
	}
}

func TestReadPiperHeader(t *testing.T) {
	header := piperHeader()
	for _, data := range [][]byte{
		header,
		append(generateWAVHeader(22050, 1, 16), 1, 2, 3, 4),
		make([]byte, 48),
	} {
		if err := readPiperHeader(bufio.NewReader(bytes.NewReader(data)), 22050); err == nil {
			t.Fatal("accepted invalid or empty WAV")
		}
	}
}

func TestPiperPCM(t *testing.T) {
	header := string(piperHeader())
	otherRate := generateWAVHeader(16000, 1, 32)
	otherRate[20] = 3
	for _, tc := range []struct {
		name, input, want string
		fails             bool
	}{
		{"single", "abcdefgh", "abcdefgh", false},
		{"several", "abcd" + header + "efghijkl" + header + "mnop", "abcdefghijklmnop", false},
		{"unaligned marker", "abRIFFcd", "abRIFFcd", false},
		{"partial sample", "abcdef", "abcd", true},
		{"truncated header", "abcd" + header[:20], "abcd", true},
		{"other sample rate", "abcd" + string(otherRate) + "efgh", "abcd", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, src := range []io.Reader{
				strings.NewReader(tc.input),
				iotest.OneByteReader(strings.NewReader(tc.input)),
			} {
				pcm := &piperPCM{src: bufio.NewReader(src), sampleRate: 22050}
				got, err := io.ReadAll(iotest.OneByteReader(pcm))
				if string(got) != tc.want || (err != nil) != tc.fails {
					t.Fatalf("got %q, %v", got, err)
				}
			}
		})
	}
}

func TestStreamFloatWAV(t *testing.T) {
	var audio bytes.Buffer
	for _, f := range []float32{-2, -1, -0.5, 0, 0.5, 1, 2} {
		binary.Write(&audio, binary.LittleEndian, math.Float32bits(f))
	}
	c, w := newTestContext("GET", "/", "")
	if err := streamWAV(c, bufio.NewReaderSize(&audio, 17), 22050); err != nil {
		t.Fatal(err)
	}
	want := []int16{-32768, -32768, -16384, 0, 16384, 32767, 32767}
	if w.Body.Len() != 44+len(want)*2 {
		t.Fatalf("unexpected output size %d", w.Body.Len())
	}
	for i, sample := range want {
		if got := int16(binary.LittleEndian.Uint16(w.Body.Bytes()[44+2*i:])); got != sample {
			t.Fatalf("sample %d: got %d, want %d", i, got, sample)
		}
	}
}
