package main

import (
	"strings"
	"testing"
)

func TestParseQueryFlagsKeepsSourceOutOfQuestion(t *testing.T) {
	q, source, topK, threshold, err := parseQueryFlags([]string{"超时怎么设？", "--source", "notes.md"}, 3, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if q != "超时怎么设？" {
		t.Fatalf("question = %q, want %q", q, "超时怎么设？")
	}
	if source != "notes.md" {
		t.Fatalf("source = %q, want notes.md", source)
	}
	if topK != 3 {
		t.Fatalf("topK = %d, want default 3", topK)
	}
	if threshold != 0 {
		t.Fatalf("threshold = %v, want default 0", threshold)
	}
}

func TestParseQueryFlagsTopK(t *testing.T) {
	q, _, topK, _, err := parseQueryFlags([]string{"goroutine 取消", "--topk", "5"}, 3, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if q != "goroutine 取消" || topK != 5 {
		t.Fatalf("got question=%q topK=%d, want question=%q topK=5", q, topK, "goroutine 取消")
	}
}

func TestParseQueryFlagsRejectsBadTopK(t *testing.T) {
	for _, args := range [][]string{
		{"问题", "--topk", "abc"},
		{"问题", "--topk", "0"},
		{"问题", "--topk"},
		{"问题", "--source"},
	} {
		if _, _, _, _, err := parseQueryFlags(args, 3, 0); err == nil {
			t.Fatalf("args %v should be rejected", args)
		}
	}
}

func TestParseQueryFlagsJoinsMultipleWords(t *testing.T) {
	q, _, _, _, err := parseQueryFlags([]string{"context", "怎么取消", "goroutine？"}, 3, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if q != "context 怎么取消 goroutine？" {
		t.Fatalf("question = %q", q)
	}
}

func TestParseQueryFlagsThreshold(t *testing.T) {
	q, _, _, threshold, err := parseQueryFlags([]string{"context 取消", "--threshold", "0.5"}, 3, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if q != "context 取消" {
		t.Fatalf("question = %q", q)
	}
	if threshold != 0.5 {
		t.Fatalf("threshold = %v, want 0.5", threshold)
	}
}

func TestParseQueryFlagsRejectsBadThreshold(t *testing.T) {
	for _, args := range [][]string{
		{"问题", "--threshold", "abc"},
		{"问题", "--threshold", "-0.1"},
		{"问题", "--threshold", "1.5"},
		{"问题", "--threshold"},
	} {
		if _, _, _, _, err := parseQueryFlags(args, 3, 0); err == nil {
			t.Fatalf("args %v should be rejected", args)
		}
	}
}

func TestFilterByThresholdKeepsOnlyQualified(t *testing.T) {
	results := []scoredChunk{
		{Chunk: Chunk{ID: 0, Source: "a.md", Text: "高相关"}, Score: 0.8},
		{Chunk: Chunk{ID: 1, Source: "b.md", Text: "中相关"}, Score: 0.4},
		{Chunk: Chunk{ID: 2, Source: "c.md", Text: "低相关"}, Score: 0.2},
	}
	got := filterByThreshold(results, 0.5)
	if len(got) != 1 {
		t.Fatalf("len = %d, want 1", len(got))
	}
	if got[0].Chunk.Text != "高相关" || got[0].Score != 0.8 {
		t.Fatalf("unexpected result: %+v", got[0])
	}
}

func TestRetrieveResultsRanksAndCapsTopK(t *testing.T) {
	idx := &Index{Chunks: []Chunk{
		{ID: 0, Source: "a.md", Text: "低相关", Vector: []float32{0, 1}},
		{ID: 1, Source: "b.md", Text: "最相关", Vector: []float32{1, 0}},
		{ID: 2, Source: "c.md", Text: "中等", Vector: []float32{0.8, 0.6}},
	}}
	got := retrieveResults(idx, []float32{1, 0}, "", 2)
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if got[0].Chunk.Text != "最相关" || got[1].Chunk.Text != "中等" {
		t.Fatalf("unexpected order: %q, %q", got[0].Chunk.Text, got[1].Chunk.Text)
	}
	if got[0].Score <= got[1].Score {
		t.Fatalf("scores not descending: %.3f, %.3f", got[0].Score, got[1].Score)
	}
}

func TestRetrieveResultsFiltersBySource(t *testing.T) {
	idx := &Index{Chunks: []Chunk{
		{ID: 0, Source: "notes.md", Text: "命中", Vector: []float32{1, 0}},
		{ID: 1, Source: "other.md", Text: "另一篇", Vector: []float32{1, 0}},
	}}
	got := retrieveResults(idx, []float32{1, 0}, "notes.md", 3)
	if len(got) != 1 || got[0].Chunk.Source != "notes.md" {
		t.Fatalf("source filter failed: %+v", got)
	}
}

func TestRetrieveResultsEmpty(t *testing.T) {
	if got := retrieveResults(&Index{}, []float32{1, 0}, "", 3); len(got) != 0 {
		t.Fatalf("want empty, got %d", len(got))
	}
}

func TestFormatSearchResultsIncludesScoreAndSource(t *testing.T) {
	got := []scoredChunk{{Chunk: Chunk{ID: 7, Source: "notes.md", Text: "超时控制"}, Score: 0.812}}
	out := formatSearchResults(got, "本地JSON")
	for _, want := range []string{"Top-1", "0.812", "notes.md", "超时控制"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}
}
