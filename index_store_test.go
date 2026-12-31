package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// mkChunks 构造带本地哈希向量的测试切片，避免测试依赖外部 embedding API。
func mkChunks(source string, texts ...string) []Chunk {
	out := make([]Chunk, 0, len(texts))
	for i, tx := range texts {
		out = append(out, Chunk{ID: i, Source: source, Text: tx, Vector: localEmbed(tx, 8)})
	}
	return out
}

func chunkTexts(idx *Index) []string {
	texts := make([]string, 0, len(idx.Chunks))
	for _, c := range idx.Chunks {
		texts = append(texts, c.Text)
	}
	return texts
}

func TestReplaceChunksForSourceReplacesStale(t *testing.T) {
	idx := &Index{Chunks: []Chunk{
		{ID: 0, Source: "a.md", Text: "旧A1", Vector: []float32{1, 0}},
		{ID: 1, Source: "a.md", Text: "旧A2", Vector: []float32{0, 1}},
		{ID: 2, Source: "b.md", Text: "B保留", Vector: []float32{1, 1}},
	}}
	fresh := []Chunk{{ID: 0, Source: "a.md", Text: "新A", Vector: []float32{1, 0}}}

	removed := replaceChunksForSource(idx, "a.md", fresh)
	if removed != 2 {
		t.Fatalf("removed = %d, want 2", removed)
	}
	if len(idx.Chunks) != 2 {
		t.Fatalf("len(chunks) = %d, want 2", len(idx.Chunks))
	}
	joined := strings.Join(chunkTexts(idx), "|")
	if strings.Contains(joined, "旧A") {
		t.Fatalf("stale chunks remain: %v", chunkTexts(idx))
	}
	if !strings.Contains(joined, "新A") || !strings.Contains(joined, "B保留") {
		t.Fatalf("missing expected chunks: %v", chunkTexts(idx))
	}
	for i, c := range idx.Chunks {
		if c.ID != i {
			t.Fatalf("chunk ID not contiguous at index %d: got %d", i, c.ID)
		}
	}
}

func TestReplaceChunksForSourceIsIdempotent(t *testing.T) {
	idx := &Index{}
	fresh := mkChunks("a.md", "第一片", "第二片")
	replaceChunksForSource(idx, "a.md", fresh)
	replaceChunksForSource(idx, "a.md", fresh)
	if len(idx.Chunks) != 2 {
		t.Fatalf("replacement is not idempotent: %d chunks", len(idx.Chunks))
	}
}

func TestReplaceChunksForSourceNewSourceAppends(t *testing.T) {
	idx := &Index{Chunks: []Chunk{{ID: 0, Source: "a.md", Text: "A"}}}
	replaceChunksForSource(idx, "b.md", []Chunk{{Source: "b.md", Text: "B"}})
	if len(idx.Chunks) != 2 {
		t.Fatalf("len(chunks) = %d, want 2", len(idx.Chunks))
	}
}

func TestUpsertChunksToIndexReplacesOnDiskAndRetrievesNew(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rag_index.json")

	v1 := mkChunks("notes.md", "超时时间默认三十秒，由 context 派生。")
	total, sources, err := upsertChunksToIndex(path, v1, 8, "local-test")
	if err != nil || total != 1 || sources != 1 {
		t.Fatalf("first upsert: total=%d sources=%d err=%v", total, sources, err)
	}

	idx1 := loadIndex(path)
	if len(idx1.Chunks) != 1 || idx1.Model != "local-test" {
		t.Fatalf("persisted index wrong: %+v", idx1)
	}

	v2 := mkChunks("notes.md", "超时时间默认五分钟，由 context 派生。")
	total, _, err = upsertChunksToIndex(path, v2, 8, "local-test")
	if err != nil || total != 1 {
		t.Fatalf("second upsert: total=%d err=%v", total, err)
	}

	idx2 := loadIndex(path)
	if len(idx2.Chunks) != 1 {
		t.Fatalf("stale chunks persisted: %d", len(idx2.Chunks))
	}
	if strings.Contains(idx2.Chunks[0].Text, "三十秒") {
		t.Fatalf("stale text still on disk: %s", idx2.Chunks[0].Text)
	}
	if !strings.Contains(idx2.Chunks[0].Text, "五分钟") {
		t.Fatalf("new text missing: %s", idx2.Chunks[0].Text)
	}

	// 检索链路：更新后用问题向量检索，旧内容不得命中。
	qv := localEmbed("超时时间默认多少秒", 8)
	got := retrieveResults(idx2, qv, "notes.md", 3)
	if len(got) != 1 || strings.Contains(got[0].Chunk.Text, "三十秒") {
		t.Fatalf("retrieval returned stale/wrong result: %+v", got)
	}
}

func TestUpsertChunksToIndexKeepsOtherSources(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "idx.json")

	if _, _, err := upsertChunksToIndex(path, append(mkChunks("a.md", "A旧"), mkChunks("b.md", "B内容")...), 8, "m"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := upsertChunksToIndex(path, mkChunks("a.md", "A新"), 8, "m"); err != nil {
		t.Fatal(err)
	}

	idx := loadIndex(path)
	if len(idx.Chunks) != 2 {
		t.Fatalf("len(chunks) = %d, want 2", len(idx.Chunks))
	}
	hasAnew, hasB := false, false
	for _, c := range idx.Chunks {
		switch c.Source {
		case "a.md":
			if strings.Contains(c.Text, "A旧") {
				t.Fatal("old a.md chunk remains after replacement")
			}
			if strings.Contains(c.Text, "A新") {
				hasAnew = true
			}
		case "b.md":
			if strings.Contains(c.Text, "B内容") {
				hasB = true
			}
		}
	}
	if !hasAnew || !hasB {
		t.Fatalf("missing expected chunks: %+v", idx.Chunks)
	}
}

func TestIngestJSONReimportReplacesStaleChunks(t *testing.T) {
	// 走 main.ingestJSON 真实调用路径（含索引文件 IO 与打印）。
	dir := t.TempDir()
	cfg := &config{IndexFile: filepath.Join(dir, "rag_index.json"), EmbedModel: "local-test"}

	ingestJSON(mkChunks("notes.md", "第一版片段一三十秒", "第一版片段二补充"), cfg)
	ingestJSON(mkChunks("notes.md", "第二版只有一片五分钟"), cfg)

	idx := loadIndex(cfg.IndexFile)
	if len(idx.Chunks) != 1 {
		t.Fatalf("after reimport chunks = %d, want 1 (old 2 replaced by new 1)", len(idx.Chunks))
	}
	if strings.Contains(idx.Chunks[0].Text, "三十秒") || strings.Contains(idx.Chunks[0].Text, "第一版") {
		t.Fatalf("stale chunks via ingestJSON: %s", idx.Chunks[0].Text)
	}
	if !strings.Contains(idx.Chunks[0].Text, "五分钟") {
		t.Fatalf("new chunk missing: %s", idx.Chunks[0].Text)
	}
}

func TestCommitImportLogRecordsChangedFiles(t *testing.T) {
	log := loadImportLog(filepath.Join(t.TempDir(), "import_log.json"))
	commitImportLog(log, []changedFile{
		{path: "notes.md", chunks: 2},
		{path: "guide.md", chunks: 5},
	})
	if len(log.Files) != 2 {
		t.Fatalf("cached files = %d, want 2", len(log.Files))
	}
	if rec, ok := log.Files[filepath.Clean("notes.md")]; !ok || rec.Chunks != 2 {
		t.Fatalf("notes.md record wrong: %+v", log.Files)
	}
	if rec, ok := log.Files[filepath.Clean("guide.md")]; !ok || rec.Chunks != 5 {
		t.Fatalf("guide.md record wrong: %+v", log.Files)
	}
}
