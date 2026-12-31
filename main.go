package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	cfg := loadConfig()

	subCmd := ""
	var subArgs []string
	for _, a := range os.Args[1:] {
		if a == "--local" || a == "--qdrant" || a == "--help" || a == "-h" {
			continue
		}
		if subCmd == "" {
			subCmd = a
		} else {
			subArgs = append(subArgs, a)
		}
	}

	switch subCmd {
	case "ingest":
		if len(subArgs) < 1 {
			fmt.Println("用法: rag-cli ingest <文件或目录>")
			os.Exit(1)
		}
		runIngest(subArgs[0], cfg)
	case "ask":
		if len(subArgs) < 1 {
			fmt.Println("用法: rag-cli ask \"你的问题\" [--source 文件名] [--topk N]")
			os.Exit(1)
		}
		question, sourceFilter, topK, threshold, err := parseQueryFlags(subArgs, cfg.TopK, 0)
		if err != nil {
			fmt.Println("参数错误:", err)
			os.Exit(1)
		}
		runAsk(question, sourceFilter, topK, threshold, cfg)
	case "search":
		if len(subArgs) < 1 {
			fmt.Println("用法: rag-cli search \"你的问题\" [--source 文件名] [--topk N]")
			os.Exit(1)
		}
		question, sourceFilter, topK, threshold, err := parseQueryFlags(subArgs, cfg.TopK, 0)
		if err != nil {
			fmt.Println("参数错误:", err)
			os.Exit(1)
		}
		runSearch(question, sourceFilter, topK, threshold, cfg)
	default:
		printUsage()
	}
}

type config struct {
	BaseURL       string
	APIKey        string
	ChatModel     string
	EmbedModel    string
	IndexFile     string
	MaxChunkChars int
	Overlap       int
	TopK          int
	LocalEmbed    bool
	UseQdrant     bool
	QdrantURL     string
	Collection    string
}

func loadConfig() *config {
	c := &config{
		BaseURL:       getenv("RAG_BASE_URL", "https://api.deepseek.com/v1"),
		APIKey:        getenv("RAG_API_KEY", ""),
		ChatModel:     getenv("RAG_MODEL", "deepseek-chat"),
		EmbedModel:    getenv("RAG_EMBED_MODEL", "text-embedding-3-small"),
		IndexFile:     "rag_index.json",
		MaxChunkChars: 800,
		Overlap:       80,
		TopK:          3,
		QdrantURL:     getenv("QDRANT_URL", "http://localhost:6333"),
		Collection:    getenv("QDRANT_COLLECTION", "rag_knowledge"),
	}
	for _, a := range os.Args {
		if a == "--local" {
			c.LocalEmbed = true
		}
		if a == "--qdrant" {
			c.UseQdrant = true
		}
	}
	if c.APIKey == "" && !c.LocalEmbed {
		fmt.Fprintln(os.Stderr, "警告: RAG_API_KEY 未设置，或用 --local 启用本地 embedding")
	}
	return c
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func printUsage() {
	fmt.Println(`rag-cli — 本地知识库问答

环境变量:
  RAG_BASE_URL      API 地址 (默认 https://api.deepseek.com/v1)
  RAG_API_KEY       API Key
  RAG_MODEL         聊天模型 (默认 deepseek-chat)
  RAG_EMBED_MODEL   Embedding 模型 (默认 text-embedding-3-small)
  QDRANT_URL        Qdrant 地址 (默认 http://localhost:6333)
  QDRANT_COLLECTION 集合名 (默认 rag_knowledge)

用法:
  rag-cli [--qdrant] ingest <文件或目录>   导入知识库（目录批量导入 .md/.txt/.pdf）
  rag-cli [--qdrant] search "<问题>"       只检索并打印片段与分数，不调 LLM
  rag-cli [--qdrant] ask "<问题>"          基于知识库提问
  rag-cli [--qdrant] ask "<问题>" --source notes.md --topk 5   按文件名过滤、调整召回条数
  rag-cli [--qdrant] search "<问题>" --threshold 0.5          只保留相似度不低于 0.5 的片段`)
}

// collectFiles 收集目录下所有 .md/.txt 文件
func collectFiles(path string) ([]string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return []string{path}, nil
	}
	var files []string
	filepath.Walk(path, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		if ext == ".md" || ext == ".txt" || ext == ".markdown" || ext == ".pdf" {
			files = append(files, p)
		}
		return nil
	})
	return files, nil
}

func runIngest(path string, cfg *config) {
	files, err := collectFiles(path)
	if err != nil {
		fmt.Println("路径错误:", err)
		os.Exit(1)
	}
	fmt.Printf("发现 %d 个文件\n", len(files))

	// 加载导入日志，缓存未变化的文件
	log := loadImportLog("import_log.json")
	fmt.Println(log.summary())

	// 收集所有切片；缓存记账延迟到 embedding 与索引写入成功之后
	var allChunks []Chunk
	var changed []changedFile
	for _, f := range files {
		if !log.isFileChanged(f) {
			fmt.Printf("  跳过(未变化): %s\n", f)
			continue
		}
		text, err := loadFile(f)
		if err != nil {
			fmt.Printf("  跳过 %s: %v\n", f, err)
			continue
		}
		chunks := chunkText(text, filepath.Base(f), cfg.MaxChunkChars, cfg.Overlap)
		fmt.Printf("  %s: %d 段\n", f, len(chunks))
		changed = append(changed, changedFile{path: f, chunks: len(chunks)})
		allChunks = append(allChunks, chunks...)
	}

	if len(allChunks) == 0 {
		// 没有切片（含空文件）也要提交缓存，避免每次运行重复扫描同一文件。
		commitImportLog(log, changed)
		saveImportLog("import_log.json", log)
		fmt.Println("没有新内容需要导入")
		return
	}

	fmt.Printf("共 %d 段需要 embedding...\n", len(allChunks))

	// Embedding（失败直接退出，不提交缓存，下次运行可原样重试）
	for i := range allChunks {
		fmt.Printf("  %d/%d\r", i+1, len(allChunks))
		if cfg.LocalEmbed {
			allChunks[i].Vector = localEmbed(allChunks[i].Text, 256)
		} else {
			vec, err := embed(allChunks[i].Text, cfg.BaseURL, cfg.APIKey, cfg.EmbedModel)
			if err != nil {
				fmt.Printf("\nembedding 失败 [%s]: %v\n", allChunks[i].Source, err)
				os.Exit(1)
			}
			allChunks[i].Vector = vec
		}
	}
	fmt.Println()

	if cfg.UseQdrant {
		ingestQdrant(allChunks, cfg)
	} else {
		ingestJSON(allChunks, cfg)
	}

	// 向量写入成功后才提交导入缓存；写入函数内部失败会 os.Exit，不会走到这里。
	commitImportLog(log, changed)
	saveImportLog("import_log.json", log)
}

func ingestQdrant(chunks []Chunk, cfg *config) {
	qc := NewQdrantClient(cfg.QdrantURL)
	dim := 256
	if len(chunks) > 0 && len(chunks[0].Vector) > 0 {
		dim = len(chunks[0].Vector)
	}

	if err := qc.ensureCollection(cfg.Collection, dim); err != nil {
		fmt.Println("Qdrant 连接失败:", err)
		fmt.Println("请先启动: docker run -p 6333:6333 qdrant/qdrant")
		os.Exit(1)
	}

	// 获取当前最大 ID（追加模式）
	existing, _ := qc.CountPoints(cfg.Collection)
	fmt.Printf("集合 %s 现有 %d 段\n", cfg.Collection, existing)

	points := make([]qdrantPoint, len(chunks))
	for i, c := range chunks {
		points[i] = qdrantPoint{
			ID:     existing + i,
			Vector: c.Vector,
			Payload: map[string]interface{}{
				"source":   c.Source,
				"text":     c.Text,
				"chunk_id": c.ID,
				"tokens":   c.Tokens,
			},
		}
	}

	if err := qc.UpsertPoints(cfg.Collection, points); err != nil {
		fmt.Println("写入 Qdrant 失败:", err)
		os.Exit(1)
	}

	total, _ := qc.CountPoints(cfg.Collection)
	fmt.Printf("完成: %d 段已写入 Qdrant，集合共 %d 段\n", len(chunks), total)
}

func ingestJSON(chunks []Chunk, cfg *config) {
	dim := 0
	if len(chunks) > 0 && len(chunks[0].Vector) > 0 {
		dim = len(chunks[0].Vector)
	}
	total, sources, err := upsertChunksToIndex(cfg.IndexFile, chunks, dim, cfg.EmbedModel)
	if err != nil {
		fmt.Println("写入索引失败:", err)
		os.Exit(1)
	}
	fmt.Printf("完成: 本次 %d 段已按来源替换写入 %s（更新 %d 个来源，索引共 %d 段）\n",
		len(chunks), cfg.IndexFile, sources, total)
}

// runSearch 只做检索并把片段打印出来，不调用 LLM，用于验证知识库召回
func runSearch(question, sourceFilter string, topK int, threshold float32, cfg *config) {
	var qVec []float32
	if cfg.LocalEmbed {
		qVec = localEmbed(question, 256)
	} else {
		var err error
		qVec, err = embed(question, cfg.BaseURL, cfg.APIKey, cfg.EmbedModel)
		if err != nil {
			fmt.Println("问题 embedding 失败:", err)
			os.Exit(1)
		}
	}

	if cfg.UseQdrant {
		qc := NewQdrantClient(cfg.QdrantURL)
		results, err := qc.Search(cfg.Collection, qVec, topK, sourceFilter)
		if err != nil {
			fmt.Println("Qdrant 搜索失败:", err)
			os.Exit(1)
		}
		if len(results) == 0 {
			fmt.Println("未检索到相关片段")
			return
		}
		scored := make([]scoredChunk, 0, len(results))
		for _, r := range results {
			source, _ := r.Payload["source"].(string)
			text, _ := r.Payload["text"].(string)
			chunkID, _ := r.Payload["chunk_id"].(float64)
			scored = append(scored, scoredChunk{
				Chunk: Chunk{ID: int(chunkID), Source: source, Text: text},
				Score: r.Score,
			})
		}
		scored = filterByThreshold(scored, threshold)
		fmt.Print(formatSearchResults(scored, "Qdrant"))
		return
	}

	idx := loadIndex(cfg.IndexFile)
	if len(idx.Chunks) == 0 {
		fmt.Println("知识库为空，先运行 rag-cli ingest <文件>")
		os.Exit(1)
	}
	results := retrieveResults(idx, qVec, sourceFilter, topK)
	results = filterByThreshold(results, threshold)
	if len(results) == 0 {
		fmt.Println("未检索到相关片段")
		return
	}
	fmt.Print(formatSearchResults(results, "本地JSON"))
}

func runAsk(question, sourceFilter string, topK int, threshold float32, cfg *config) {
	// 问题 embedding
	var qVec []float32
	if cfg.LocalEmbed {
		qVec = localEmbed(question, 256)
	} else {
		var err error
		qVec, err = embed(question, cfg.BaseURL, cfg.APIKey, cfg.EmbedModel)
		if err != nil {
			fmt.Println("问题 embedding 失败:", err)
			os.Exit(1)
		}
	}

	var context string

	if cfg.UseQdrant {
		qc := NewQdrantClient(cfg.QdrantURL)
		results, err := qc.Search(cfg.Collection, qVec, topK, sourceFilter)
		if err != nil {
			fmt.Println("Qdrant 搜索失败:", err)
			os.Exit(1)
		}
		scored := make([]scoredChunk, 0, len(results))
		for _, r := range results {
			source, _ := r.Payload["source"].(string)
			text, _ := r.Payload["text"].(string)
			scored = append(scored, scoredChunk{
				Chunk: Chunk{ID: r.ID, Source: source, Text: text},
				Score: r.Score,
			})
		}
		scored = filterByThreshold(scored, threshold)
		if len(scored) == 0 {
			fmt.Println("未检索到相关片段")
			os.Exit(0)
		}
		fmt.Printf("=== 检索到 Top-%d 片段 (Qdrant) ===\n", len(scored))
		for i, r := range scored {
			fmt.Printf("[score=%.3f] %s\n", r.Score, r.Chunk.Source)
			context += fmt.Sprintf("--- 片段%d (来自 %s) ---\n%s\n\n", i+1, r.Chunk.Source, r.Chunk.Text)
		}
	} else {
		idx := loadIndex(cfg.IndexFile)
		if len(idx.Chunks) == 0 {
			fmt.Println("知识库为空，先运行 rag-cli ingest <文件>")
			os.Exit(1)
		}
		results := retrieveResults(idx, qVec, sourceFilter, topK)
		results = filterByThreshold(results, threshold)
		if len(results) == 0 {
			fmt.Println("未检索到相关片段")
			os.Exit(0)
		}
		fmt.Printf("=== 检索到 Top-%d 片段 (本地JSON) ===\n", len(results))
		for i, r := range results {
			fmt.Printf("[score=%.3f] %s\n", r.Score, r.Chunk.Source)
			context += fmt.Sprintf("--- 片段%d (来自 %s) ---\n%s\n\n", i+1, r.Chunk.Source, r.Chunk.Text)
		}
	}

	fmt.Println("=== AI 回答 ===")
	prompt := fmt.Sprintf(`你是一个知识库问答助手。根据以下参考资料回答问题。
如果资料里没有答案，直接说"根据现有资料无法回答"，不要编造。

参考资料：
%s

问题：%s`, context, question)

	msgs := []ChatMessage{{Role: "user", Content: prompt}}
	chatStream(cfg.BaseURL, cfg.APIKey, cfg.ChatModel, msgs)
}

func loadIndex(path string) *Index {
	b, err := os.ReadFile(path)
	if err != nil {
		return &Index{}
	}
	var idx Index
	json.Unmarshal(b, &idx)
	return &idx
}

func saveIndex(path string, idx *Index) error {
	b, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0644)
}
