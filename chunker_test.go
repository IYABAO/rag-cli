package main

import (
	"strings"
	"testing"
)

func TestChunkTextCapsLongUnpunctuatedParagraph(t *testing.T) {
	text := strings.Repeat("中", 2500)
	chunks := chunkText(text, "long.md", 800, 80)
	if len(chunks) < 2 {
		t.Fatalf("expected multiple chunks for 2500 runes, got %d", len(chunks))
	}
	for i, c := range chunks {
		if n := runeLen(c.Text); n > 800 {
			t.Fatalf("chunk %d has %d runes, exceeds max 800", i, n)
		}
	}
}

func TestChunkTextUsesRuneLengthForChinese(t *testing.T) {
	text := strings.Repeat("这是第一句。", 120) // 720 runes, below 800 characters
	chunks := chunkText(text, "zh.md", 800, 80)
	if len(chunks) != 1 {
		t.Fatalf("expected 1 chunk for 720 Chinese runes, got %d", len(chunks))
	}
	if n := runeLen(chunks[0].Text); n != 720 {
		t.Fatalf("chunk has %d runes, want 720", n)
	}
}

func TestChunkTextEmpty(t *testing.T) {
	if chunks := chunkText(" \n\n ", "empty.md", 800, 80); len(chunks) != 0 {
		t.Fatalf("expected no chunks, got %d", len(chunks))
	}
}
