# rag-cli — 用 Go 标准库写一个 RAG 知识库问答 CLI

Go 实现的检索增强生成（RAG）命令行工具：核心仅用标准库，PDF 解析使用 `ledongthuc/pdf` 一个第三方依赖。
支持 Qdrant 向量数据库 + DeepSeek/OpenAI 兼容 API，也支持完全离线的本地哈希 embedding 与 JSON 索引。

## 架构

```
文档(.md/.txt/.pdf) → 切片(段落+句子边界, 800字符/重叠80)
  → Embedding(本地哈希 或 API)
  → 向量存储(Qdrant / JSON 文件)
  → 重复导入自动跳过(文件修改时间缓存)
  → Cosine 相似度 Top-K 检索
  → 拼 Prompt → LLM SSE 流式回答
```

## 快速开始

### 0. 零依赖离线试玩（无需 API Key / Docker）

`--local` 使用内置哈希 embedding（256 维），数据存本地 `rag_index.json`；`search` 只做检索、不调用 LLM。需 Go 1.24+：

```powershell
# Windows PowerShell（Linux/macOS 同样可用 go run .）
go run . --local ingest notes.md
go run . --local search "超时怎么设？"
go run . --local search "超时怎么设？" --source notes.md --topk 5
```

修改 `notes.md` 后重新执行同一条 `ingest`：该文件的旧切片会被**整体替换**，不会残留过时片段或重复堆积；未变化的文件按修改时间自动跳过。

### 1. 可选：启动 Qdrant（使用向量数据库后端时）

```bash
docker compose up -d
# 或
docker run -d -p 6333:6333 qdrant/qdrant
```

### 2. 配置 API Key（仅 `ask` 或非本地 embedding 需要）

```powershell
# Windows
$env:RAG_API_KEY="sk-你的deepseek key"

# Linux/Mac
export RAG_API_KEY="sk-xxx"
```

### 3. 导入知识库

`--qdrant` 表示向量写入 Qdrant（需先完成第 1 步）；不带 `--qdrant` 时写入本地 `rag_index.json`（见第 0 步，离线可用）。

```bash
# 导入单个文件（支持 .md/.txt/.pdf）
./rag-cli --local --qdrant ingest notes.md

# 导入整个目录（自动遍历）
./rag-cli --local --qdrant ingest ./docs/

# 重复导入自动跳过未变化的文件；文件内容变化后重新导入会替换该文件的旧切片
./rag-cli --local --qdrant ingest ./docs/
```

### 4. 提问

```bash
# 基础问答（Qdrant 后端）
./rag-cli --local --qdrant ask "context 怎么取消 goroutine？"

# 按文件名过滤检索、返回 Top-5 片段
./rag-cli --local --qdrant ask "超时怎么设？" --source notes.md --topk 5
```

> 本地 JSON 后端去掉 `--qdrant` 即可，例如 `go run . --local ask "超时怎么设？"`（`ask` 仍需配置 LLM API Key）。

### 5. 只查检索（不调用 LLM）

导入后想确认「这条问题到底命中了哪些片段、分数多少」，用 `search`。它只做 embedding + 检索，不花 LLM token，`--local` 下完全离线。以下示例对应本地 JSON 后端；若数据导入 Qdrant，命令末尾加 `--qdrant`：

```bash
./rag-cli --local search "超时怎么设？"
./rag-cli --local search "超时怎么设？" --source notes.md --topk 5
./rag-cli --local search "超时怎么设？" --threshold 0.5
```

输出每个片段的相似度分数、来源文件与片段编号，用来判断是切片问题还是资料缺失。

## 命令行参数

| 参数 | 说明 |
|------|------|
| `--local` | 使用本地哈希 embedding（256维，不需要 Embedding API） |
| `--qdrant` | 使用 Qdrant 向量数据库（默认 JSON 文件存储） |
| `ingest <路径>` | 导入文件或目录 |
| `search "<问题>"` | 只检索并打印片段与分数，不调用 LLM |
| `ask "<问题>"` | 基于知识库提问 |
| `--source <文件名>` | 按来源文件名过滤检索范围（`ask`/`search` 通用） |
| `--topk <N>` | 返回片段条数，默认 3（`ask`/`search` 通用） |
| `--threshold <0.0-1.0>` | 只保留相似度不低于阈值的片段，默认 `0.0` 不启用下限（`ask`/`search` 通用） |

## 环境变量

| 变量 | 默认值 | 说明 |
|------|--------|------|
| `RAG_BASE_URL` | `https://api.deepseek.com/v1` | LLM API 地址 |
| `RAG_API_KEY` | （空） | API Key |
| `RAG_MODEL` | `deepseek-chat` | 聊天模型 |
| `RAG_EMBED_MODEL` | `text-embedding-3-small` | Embedding 模型 |
| `QDRANT_URL` | `http://localhost:6333` | Qdrant 地址 |
| `QDRANT_COLLECTION` | `rag_knowledge` | Qdrant 集合名 |

## 技术要点

- **依赖极简**：核心仅用标准库 `net/http`，仅 PDF 解析引入 `ledongthuc/pdf`；`go build` 产出单文件二进制
- **双后端存储**：Qdrant（生产）/ JSON 文件（轻量离线）
- **多格式支持**：Markdown、TXT、PDF（`ledongthuc/pdf`）
- **智能切片**：按段落和句子边界切分，单句超长时强制按字符上限切分，重叠 80 字符保留上下文
- **导入可重复且幂等**：未变化文件按 mtime 跳过；内容变化后重新导入按来源整体替换旧切片，不残留过时片段；缓存仅在 embedding 与写入成功后提交，失败可直接重跑
- **检索与生成解耦**：`search` 子命令只跑 embedding + 相似度，不调用 LLM，可离线核对召回质量并调整 `--topk`
- **SSE 流式输出**：逐 token 打印 LLM 回答
- **批量导入**：目录遍历，自动识别 .md/.txt/.markdown/.pdf
- **元数据过滤**：按 source 文件名过滤检索

## 项目结构

```
rag-cli/
├── main.go             # CLI 入口，参数解析，ingest/ask/search 流程
├── chunker.go          # 文档切片（段落+句子边界）
├── retrieve.go         # 检索：Top-K、source 过滤、阈值、结果渲染
├── index_store.go      # JSON 索引按来源替换（upsert）与写盘
├── embedding.go        # Embedding API 调用 + 余弦相似度
├── local_embed.go      # 本地哈希 embedding（FNV + 3-gram）
├── llm.go              # LLM SSE 流式调用
├── qdrant.go           # Qdrant REST API 客户端
├── pdf.go              # PDF 文本提取（ledongthuc/pdf）
├── cache.go            # 导入缓存（mtime 跳过 + 写入成功后记账）
├── types.go            # 数据结构定义
├── *_test.go           # 切片 / 检索 / 导入替换单元测试
├── docker-compose.yml
├── Makefile
└── notes.md            # 示例文档
```

## License

MIT

---

## 关于作者

林壮（[IYABAO](https://github.com/IYABAO)），10 年以上后端经验，关注 Go 后端架构与 AI 工程化。
技术博客：[www.plbear.com](https://www.plbear.com/) （后端架构 / AI 工程 / 云原生，实战踩坑与压测数据）
