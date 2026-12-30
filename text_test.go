package main

import (
	"slices"
	"strings"
	"testing"
)

func TestSplitText(t *testing.T) {
	filler := func(n int) string { return strings.TrimSpace(strings.Repeat("word ", n)) }
	for _, tc := range []struct {
		name, text string
		want       []string
	}{
		{"empty", "", nil},
		{"blank", " \n ", nil},
		{"short", "Hello there. How are you?", []string{"Hello there. How are you?"}},
		{"sentence", filler(20) + ". " + filler(20) + ", " + filler(50), []string{filler(20) + ".", filler(20) + ", " + filler(50)}},
		{"clause", filler(40) + ", " + filler(60), []string{filler(40) + ",", filler(60)}},
		{"line", filler(40) + "\n" + filler(60), []string{filler(40), filler(60)}},
		{"word", filler(100), []string{filler(80), filler(20)}},
		{"abbreviation", filler(30) + ", " + filler(20) + " Dr. " + filler(60), []string{filler(30) + ",", filler(20) + " Dr. " + filler(59), filler(1)}},
		{"no spaces", strings.Repeat("a", 900), []string{strings.Repeat("a", 400), strings.Repeat("a", 400), strings.Repeat("a", 100)}},
		{"digits", strings.Repeat("7", 60), []string{strings.Repeat("7", 50), strings.Repeat("7", 10)}},
		{"chinese", strings.Repeat("好", 60) + "。" + strings.Repeat("好", 60), []string{strings.Repeat("好", 60) + "。", strings.Repeat("好", 60)}},
		{"chinese run-on", strings.Repeat("好", 150), []string{strings.Repeat("好", 100), strings.Repeat("好", 50)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := splitText(tc.text, maxChunkCost); !slices.Equal(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestChunkCostLimit(t *testing.T) {
	for _, tc := range []struct {
		speed float64
		want  int
	}{{0, 400}, {1, 400}, {2, 400}, {0.5, 200}, {0.001, 40}, {1e-320, 40}} {
		if got := chunkCostLimit(speedToLengthScale(tc.speed)); got != tc.want {
			t.Errorf("speed %v: got %d, want %d", tc.speed, got, tc.want)
		}
	}
}
