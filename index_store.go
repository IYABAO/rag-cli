package main

// replaceChunksForSource 删除索引中同一来源文件的旧切片，追加本次新切片，
// 并把全量切片 ID 重排为连续的 0..N-1。
//
// 背景：文件内容变更后重新导入时，旧实现只做 append，导致同一 source 的
// 新旧切片并存，search/ask 会召回已过时的片段，且重复切片挤占 Top-K。
// 替换语义让「重新导入」等价于「用当前文件内容覆盖该来源」。
// 返回被移除的旧切片数。
func replaceChunksForSource(idx *Index, source string, fresh []Chunk) int {
	removed := 0
	kept := make([]Chunk, 0, len(idx.Chunks)+len(fresh))
	for _, c := range idx.Chunks {
		if c.Source == source {
			removed++
			continue
		}
		kept = append(kept, c)
	}
	kept = append(kept, fresh...)
	for i := range kept {
		kept[i].ID = i
	}
	idx.Chunks = kept
	return removed
}

// upsertChunksToIndex 把本次导入的切片按 source 分组替换进磁盘 JSON 索引：
// incoming 中出现的每个来源都整体替换其旧切片，未涉及的来源原样保留，
// 最后统一重排 ID 并写盘。返回写入后的切片总数、被替换的来源数与写盘错误。
func upsertChunksToIndex(path string, incoming []Chunk, dim int, model string) (total int, replacedSources int, err error) {
	idx := loadIndex(path)

	// 本次涉及的来源按首次出现顺序去重，保证日志与测试结果稳定。
	seen := make(map[string]bool)
	var sources []string
	for _, c := range incoming {
		if !seen[c.Source] {
			seen[c.Source] = true
			sources = append(sources, c.Source)
		}
	}

	for _, src := range sources {
		fresh := make([]Chunk, 0)
		for _, c := range incoming {
			if c.Source == src {
				fresh = append(fresh, c)
			}
		}
		replaceChunksForSource(idx, src, fresh)
	}

	if dim > 0 {
		idx.Dimension = dim
	} else if len(incoming) > 0 && len(incoming[0].Vector) > 0 {
		idx.Dimension = len(incoming[0].Vector)
	}
	if model != "" {
		idx.Model = model
	}

	if err = saveIndex(path, idx); err != nil {
		return 0, len(sources), err
	}
	return len(idx.Chunks), len(sources), nil
}
