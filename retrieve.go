package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// scoredChunk 是带相似度分数的检索结果
type scoredChunk struct {
	Chunk Chunk
	Score float32
}

// parseQueryFlags 解析 ask/search 的问题与过滤参数。
// 旧实现把 --source 的值误判成问题的一部分（README 承诺的过滤实际失效），这里是唯一入口。
func parseQueryFlags(args []string, defaultTopK int, defaultThreshold float32) (question string, source string, topK int, threshold float32, err error) {
	topK = defaultTopK
	threshold = defaultThreshold
	var parts []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--source":
			if i+1 >= len(args) {
				return "", "", 0, 0, fmt.Errorf("--source 缺少文件名")
			}
			source = args[i+1]
			i++
		case "--topk":
			if i+1 >= len(args) {
				return "", "", 0, 0, fmt.Errorf("--topk 缺少数值")
			}
			n, convErr := strconv.Atoi(args[i+1])
			if convErr != nil || n <= 0 {
				return "", "", 0, 0, fmt.Errorf("--topk 必须是正整数，收到 %q", args[i+1])
			}
			topK = n
			i++
		case "--threshold":
			if i+1 >= len(args) {
				return "", "", 0, 0, fmt.Errorf("--threshold 缺少阈值")
			}
			v, convErr := strconv.ParseFloat(args[i+1], 32)
			if convErr != nil || v < 0 || v > 1 {
				return "", "", 0, 0, fmt.Errorf("--threshold 必须是 0.0 到 1.0 之间的数值，收到 %q", args[i+1])
			}
			threshold = float32(v)
			i++
		default:
			parts = append(parts, args[i])
		}
	}
	question = strings.Join(parts, " ")
	if strings.TrimSpace(question) == "" {
		return "", "", 0, 0, fmt.Errorf("问题不能为空")
	}
	return question, source, topK, threshold, nil
}

// retrieveResults 从 JSON 索引里按余弦相似度取 Top-K，可按来源文件过滤。
// 抽成纯函数，便于单测与后续替换为 rerank。
func retrieveResults(idx *Index, qVec []float32, sourceFilter string, topK int) []scoredChunk {
	if idx == nil || len(idx.Chunks) == 0 || len(qVec) == 0 {
		return nil
	}
	var out []scoredChunk
	for _, c := range idx.Chunks {
		if sourceFilter != "" && c.Source != sourceFilter {
			continue
		}
		if len(c.Vector) != len(qVec) {
			continue
		}
		out = append(out, scoredChunk{Chunk: c, Score: cosineSimilarity(qVec, c.Vector)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if topK <= 0 {
		topK = 3
	}
	if topK > len(out) {
		topK = len(out)
	}
	return out[:topK]
}

// filterByThreshold 剔除相似度低于阈值的片段；阈值 0 表示不启用下限。
func filterByThreshold(results []scoredChunk, minScore float32) []scoredChunk {
	if minScore <= 0 {
		return results
	}
	out := make([]scoredChunk, 0, len(results))
	for _, r := range results {
		if r.Score >= minScore {
			out = append(out, r)
		}
	}
	return out
}

// formatSearchResults 渲染检索结果，供 search 子命令直接打印。
func formatSearchResults(results []scoredChunk, backend string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "=== 检索结果 Top-%d（%s）===\n", len(results), backend)
	for i, r := range results {
		fmt.Fprintf(&b, "[%d] score=%.3f  %s  (片段 #%d, ~%d tokens)\n%s\n\n",
			i+1, r.Score, r.Chunk.Source, r.Chunk.ID, r.Chunk.Tokens, r.Chunk.Text)
	}
	return b.String()
}
