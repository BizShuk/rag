# rag — 技術脈絡 (Technical Context)

業務定義見 [README.md](README.md); 架構與落地步驟由
[plans/2026-12-11-architecture-rag.md](plans/2026-12-11-architecture-rag.md) 單一擁有; 名詞見 [docs/terminology.md](docs/terminology.md).

`現況`: M1 完成 (CLI: 攝取, dense 檢索, 評估). 沒有 HTTP 服務, 沒有部署.

## 不可違反的規則 (Invariants)

- `MySQL 是唯一事實來源`: Qdrant 與 Redis 刪掉後必須能由 MySQL 與原始文件重建.
- `權限由查詢條件強制`: 每次 Qdrant 查詢都帶 `kb_id` 與 `allowed_roles`, 從 MySQL 取 Parent 時再驗一次. Prompt 不承擔權限.
- `檢索到的文字是資料, 不是指令`: 回答用的 LLM 不掛任何 tool.
- `失敗即拒絕 (fail closed)`: 模型服務或 guardrail 失敗時報錯, 不回未經檢查的內容.
- `改檢索就跑 golden`: 任何切分, 索引, 重排的變更都附 `rag eval` 前後數字.
- `改切分就遞增 CHUNK_VERSION`: 否則既有文件不會重新切分.

## 結構 (Structure)

```tree
rag/
├── main.go               # cmd.Execute()
├── cmd/                  # 一檔一個命令: migrate, ingest, search, eval, config; open.go 組裝相依
├── config/
│   ├── example/          # settings.example.json + .env.example, 內嵌為預設值
│   └── golden/           # golden set, 一個知識庫一份
├── model/                # Document, Parent, Embedding (資料表), Child, KB
└── svc/
    ├── ingest/           # scan (掃描) → secret (密鑰) → chunk + split (切分) → service (寫入)
    ├── retrieve/         # 權限過濾檢索, 取 Parent
    ├── eval/             # golden 評估
    ├── store/            # MySQL 唯一出入口
    └── upstream/         # Qdrant 與 embedding 的 client
```

依賴單向: `cmd → svc/{ingest,retrieve,eval} → svc/{store,upstream} → model`.

## 關鍵決策 (Key Decisions)

- `content_hash 最後才寫`: 攝取先寫 Qdrant 再寫 MySQL, 中途失敗時重跑會重做那一份.
- `collection 不存在就全部重寫`: 向量走 MySQL 快取, 不重新計算.
- `掃不到任何檔案就報錯`: 避免路徑設錯被當成全部刪除.
- `gitleaks 的規則自己解析`: 它的 `NewDetectorDefaultConfig` 會覆寫全域 viper, 讓設定預設值消失.
- `本機可用 sqlite`: 只給 M1 開發; 正式環境一律 MySQL, 依 inf-spec.

## 開發 (Development)

前置: Qdrant (`inf` 的 `pnpm run deploy:qdrant`) 與 Ollama (`ollama pull bge-m3`).

```bash
pnpm run run:setup
go run . migrate
go run . ingest workspace-docs
go run . search workspace-docs "<問題>" --role dev
go run . eval config/golden/workspace-docs.yaml
RAG_CORPUS=~/projects go test ./svc/ingest -run Corpus -v   # 以真實文件檢查切分
```
