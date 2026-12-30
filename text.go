package main

import (
	"strings"
	"unicode"
)

const (
	maxChunkCost = 400
	minChunkCost = 40
)

// Piper's memory use follows the length of the spoken audio, so characters
// that are read out as syllables or whole words count for more.
func speechCost(r rune) int {
	switch {
	case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul):
		return 4
	case unicode.IsNumber(r), unicode.IsSymbol(r):
		return 8
	default:
		return 1
	}
}

func chunkCostLimit(lengthScale float64) int {
	return max(minChunkCost, int(maxChunkCost/max(1, lengthScale)))
}

type breakKind int

const (
	noBreak breakKind = iota
	wordBreak
	clauseBreak
	sentenceBreak
	breakKinds
)

func breakAfter(runes []rune, i int) breakKind {
	switch runes[i] {
	case '。', '！', '？', '．':
		return sentenceBreak
	case '、', '，', '；', '：', '\n':
		return clauseBreak
	}
	if i+1 < len(runes) && unicode.IsSpace(runes[i+1]) {
		switch runes[i] {
		case '!', '?', '…', '।', '؟':
			return sentenceBreak
		case '.':
			// Short words are often abbreviations or initials, as in "Dr. Smith".
			if i >= 4 && !strings.ContainsFunc(string(runes[i-4:i]), func(r rune) bool { return !unicode.IsLetter(r) }) {
				return sentenceBreak
			}
		case ',', ';', ':', '،', '؛':
			return clauseBreak
		}
	}
	if unicode.IsSpace(runes[i]) {
		return wordBreak
	}
	return noBreak
}

func nextChunkLength(runes []rune, limit int) int {
	var ends [breakKinds]int
	cost := 0
	for i, r := range runes {
		cost += speechCost(r)
		if cost > limit {
			for kind := sentenceBreak; kind > noBreak; kind-- {
				if ends[kind] > 0 {
					return ends[kind]
				}
			}
			return i
		}
		ends[breakAfter(runes, i)] = i + 1
	}
	return len(runes)
}

func splitText(text string, limit int) []string {
	var chunks []string
	for runes := []rune(text); len(runes) > 0; {
		n := nextChunkLength(runes, limit)
		if chunk := strings.TrimSpace(string(runes[:n])); chunk != "" {
			chunks = append(chunks, chunk)
		}
		runes = runes[n:]
	}
	return chunks
}
