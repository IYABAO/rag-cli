package main

import (
	"strings"
)

// chunkText 按段落切片，超长段落按句子二次切分
func chunkText(text string, source string, maxChars int, overlap int) []Chunk {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if maxChars <= 0 {
		maxChars = 800
	}
	if overlap < 0 || overlap >= maxChars {
		overlap = 0
	}

	// 先按双换行分段落
	paragraphs := strings.Split(text, "\n\n")
	var chunks []Chunk
	id := 0
	appendChunk := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		chunks = append(chunks, Chunk{ID: id, Source: source, Text: s, Tokens: estimateTokens(s)})
		id++
	}

	for _, p := range paragraphs {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		// 短段落直接作为一片
		if runeLen(p) <= maxChars {
			appendChunk(p)
			continue
		}

		// 长段落按句子切分；单句仍超长时强制按 maxChars 切分
		sentences := splitBySentence(p)
		var cur string
		for _, s := range sentences {
			s = strings.TrimSpace(s)
			if s == "" {
				continue
			}
			if runeLen(s) > maxChars {
				if strings.TrimSpace(cur) != "" {
					appendChunk(cur)
					cur = ""
				}
				for _, part := range splitLongSentence(s, maxChars, overlap) {
					appendChunk(part)
				}
				continue
			}
			if runeLen(cur)+runeLen(s) > maxChars && strings.TrimSpace(cur) != "" {
				appendChunk(cur)
				cur = overlapPrefix(cur, s, maxChars, overlap)
				continue
			}
			cur += s
		}
		appendChunk(cur)
	}
	return chunks
}

// splitLongSentence 对没有句子边界的长文本按 rune 强制切分，保留 overlap。
func splitLongSentence(s string, maxChars int, overlap int) []string {
	r := []rune(strings.TrimSpace(s))
	if len(r) == 0 {
		return nil
	}
	if maxChars <= 0 {
		maxChars = 800
	}
	if overlap < 0 || overlap >= maxChars {
		overlap = 0
	}

	var parts []string
	for start := 0; start < len(r); {
		end := start + maxChars
		if end > len(r) {
			end = len(r)
		}
		if part := strings.TrimSpace(string(r[start:end])); part != "" {
			parts = append(parts, part)
		}
		if end == len(r) {
			break
		}
		start = end - overlap
	}
	return parts
}

// overlapPrefix 把上一片的尾部 overlap 个 rune 接到下一句前，且保证单片不超过 maxChars。
func overlapPrefix(prev, next string, maxChars int, overlap int) string {
	tailN := overlap
	allowed := maxChars - runeLen(next)
	if tailN > allowed {
		tailN = allowed
	}
	if tailN <= 0 {
		return next
	}
	return lastRunes(prev, tailN) + next
}

func runeLen(s string) int {
	return len([]rune(s))
}

func lastRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[len(r)-n:])
}

// splitBySentence 按中英文句子边界切分
func splitBySentence(text string) []string {
	var parts []string
	var buf strings.Builder
	for _, r := range text {
		buf.WriteRune(r)
		if r == '。' || r == '！' || r == '？' || r == '.' || r == '!' || r == '?' || r == '\n' {
			s := buf.String()
			if strings.TrimSpace(s) != "" {
				parts = append(parts, s)
			}
			buf.Reset()
		}
	}
	if buf.Len() > 0 {
		parts = append(parts, buf.String())
	}
	return parts
}

// estimateTokens 粗略估算：中文按字，英文按词
func estimateTokens(s string) int {
	r := []rune(s)
	// 粗略：每 1.5 个字符约 1 token
	return (len(r) + 1) / 2
}
