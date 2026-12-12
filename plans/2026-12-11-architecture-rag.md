# 架構計畫 — rag

## 1. 目標與範圍 (Goal & Scope)

建立一個 RAG 服務: 文件進來, 有出處且符合權限的證據或答案出去. 六個環節 (切分, 索引, 重排, 快取, 可觀測性, 防護) 都要落地, 但依`量得到的需求`逐層加入.

`首個知識庫`是 workspace 文件: `~/projects` 下的 docs, plans, README, AGENTS 共 2,567 份, 16.3 MB Markdown (2026-12-11 盤點). 排除第三方與個人資料 (`product/bizshuk.github.io`, `research/relationship`, `research/work`) 後實際攝取約 1,600 份. 選它的理由:

- 既有 agent 的語料量不出差異: `customer_service` 的 scope 全部約 3.4 KB, `conversation_agent` 的 english-b1 只有 15 個 chunk. 這種規模 Recall@50 永遠是 100%.
- 它中英混雜, 充滿指令, 設定 key 與錯誤訊息, 正好同時考驗語意檢索與精確比對.

`Out of scope`:

- 改接 `customer_service` 與 `conversation_agent` (各自另立計畫)
- PDF 與圖片解析, 網頁爬取, 多輪對話與 query rewrite, GraphRAG, 前端介面
- 向量分散式叢集

### 決策 (Decisions)

D1 與 D2 已於 2026-12-11 核准; D3 待決.

| # | 問題 | 建議 | 為什麼要問 |
| --- | --- | --- | --- |
| D1 | 是否新增 Qdrant 為 inf 元件 | `是` | inf-spec 規定 MySQL 與 sqlite 以外的資料庫要先核准. 替代案 pgvector 的中文 BM25 需另裝分詞擴充, RRF 要自己寫 |
| D2 | 首個知識庫是否用 workspace 文件 | `是` | 決定 golden set 與權限分級的內容 |
| D3 | 哪些文件可以送到外部 LLM (MiniMax) | 只有標為 `external_ok` 的文件; 其餘只能 search, 不能 answer | 文件可能含內部位址與密鑰; D3 未定之前 M4 不開始 |

## 2. 現況架構 (Current Architecture)

```mermaid
flowchart LR
    CS["customer_service"] --> LEX["程序內 BM25 (CJK bigram)"]
    CA["conversation_agent"] --> PG["pgvector dense top-k"]
    AG["coding agent"] --> GREP["grep 檔案"]
    GM["Gemini embedding"] --> PG
```

| 既有資產 | 可重用 | 不足 |
| --- | --- | --- |
| `conversation_agent` 的 kb | golden set 形式 (課內命中, 課外拒答) | 純 dense, 無權限, 單層標題切分 |
| `customer_service` 的 scope | 拒答門檻的校準方法 | 含語料單詞的離題問句會誤過 (實測 0.44-0.56, 門檻 0.40) |
| `agentSDK` | LLM 呼叫, token 與費用統計 | 沒有 embedding 與 rerank 能力 |
| `inf` | MySQL, Redis, Tempo, Loki, Grafana, VictoriaMetrics | 沒有向量庫; Redis 上限 256 MB 且不落地 |
| `identity` | JWT 內含 `roles` | 沒有 tenant 概念, 因此以 `kb_id` 隔離 |

## 3. 架構位置與邊界 (Placement & Boundaries)

`rag` 是 `ai/` 下的獨立 Go repo, 沿用 `stts` 的 gosdk MVC 佈局. liva 跑服務與 Qdrant, mac-server 跑模型 (需要 Metal).

```mermaid
flowchart LR
    C["呼叫端"] -->|"API key / JWT"| R["rag (liva)"]
    R --> Q["Qdrant: Child 向量 + BM25"]
    R --> M["MySQL: Document, Parent, 權限"]
    R --> RD["Redis: artifact cache"]
    R --> E["bge-m3 (mac-server)"]
    R --> K["bge-reranker-v2-m3 (mac-server)"]
    R --> L["MiniMax 經 agentSDK"]
    R --> O["Tempo / VictoriaMetrics"]
```

依賴單向: `cmd → handler/<domain> → svc/<domain> → svc/upstream`.

| package | 單一職責 |
| --- | --- |
| `svc/ingest` | 解析, 切分, 去重, 寫入 |
| `svc/retrieve` | 權限過濾, hybrid, rerank, 取 Parent |
| `svc/answer` | 組 prompt, 產生答案, 輸入與輸出防護, semantic cache |
| `svc/eval` | golden 回歸, LLM judge, feedback 回流 |
| `svc/upstream` | Qdrant, embedding, rerank 的 client; 供應商細節只在這裡 |
| `svc/store` | MySQL 的唯一出入口 |

### 選型 (Choices)

| 項目 | 選擇 | 理由 |
| --- | --- | --- |
| 向量庫 | Qdrant (查證時最新 v1.20.3) | 內建 HNSW, RRF, 查詢中過濾, BM25 計分, 支援中文的 `multilingual` tokenizer; 同一元件也承擔 semantic cache |
| Embedding | 自架 `bge-m3`, dense 1024 維 | 中英通用; 文件不必送到外部 |
| Reranker | 自架 `bge-reranker-v2-m3` | 同上. embedding 先用既有的 Ollama, reranker 用 llama.cpp `llama-server` (Ollama 沒有 rerank) |
| LLM | MiniMax 經 agentSDK | `stts` 已在用, 費用統計現成 |
| Tracing | OpenTelemetry → Tempo | 已在運行; 不引入 Langfuse 或 Phoenix |
| Markdown 解析 | `goldmark` AST | 能保住表格與 code block 的邊界 |

`埠`: rag, embedding, reranker 的號碼在 M3 依 `port-usage` 取得 (`8301`-`8306` 是退役號碼, 不可重用); 兩個模型服務跨機器呼叫, 必須有 API key. Qdrant 沿用 `6333` / `6334`, 綁 loopback, 容器經 inf 網路連線.

## 4. 介面與資料流 (Interfaces & Data Flow)

| 介面 | 用途 |
| --- | --- |
| `PUT /v1/documents/{id}` | 新增或更新文件與權限 (限 ingest key) |
| `DELETE /v1/documents/{id}` | 刪除文件, 下一次查詢立即生效 |
| `POST /v1/search` | 回傳 Evidence |
| `POST /v1/answer` | 回傳附引用的答案或拒答 |
| `POST /v1/feedback` | 對某次 `trace_id` 按讚, 倒讚, 記錄引用點擊 |

```mermaid
flowchart TD
    A["query + Principal"] --> B["輸入防護"]
    B --> C{"semantic cache"}
    C -->|"命中"| Z["答案"]
    C -->|"未命中"| D["dense 50 + BM25 50, 帶權限過濾"]
    D --> F["RRF 取 50"]
    F --> G["rerank, 依 Parent 去重, 取 5"]
    G --> H{"最高分 >= 回答門檻"}
    H -->|"否"| X["拒答"]
    H -->|"是"| I["MySQL 取 Parent 並重驗權限"]
    I --> J["LLM 產生答案"]
    J --> V{"輸出防護"}
    V -->|"通過"| Z
    V -->|"未通過"| X
```

`POST /v1/search` 走同一條路徑, 到取得 Parent 為止.

### 4.1 切分 (Chunking)

- `結構優先`: 依標題, 段落切; 表格與 code block 是不可分割單位, 單塊超過上限才依列或行拆, 表格每塊重複表頭.
- `父子兩層`: Child 128-256 tokens 做檢索, Parent 上限 1024 tokens 給 LLM; 小節本身不足 1024 時整節就是 Parent.
- `上下文前綴`: 每個 Child 以 `文件標題 > 章節路徑` 開頭, 同時進 embedding, BM25 與 rerank.
- `先不做`: semantic chunking 與 LLM 生成摘要前綴. 兩者都增加攝取成本, 列為實驗, 採用條件是 golden set 的 Recall@50 提升 3 個百分點以上.

### 4.2 索引 (Indexing)

- 一個 collection, 內含 dense 向量與 BM25; `kb_id`, `allowed_roles`, `doc_id` 建 payload index, 且`先建 index 再寫入資料`, 否則 HNSW 缺少過濾用的邊.
- `kb_id` 設為 tenant index. 兩個嚴格過濾條件疊加可能降低召回, 由 M3 的權限題量測; 掉分才啟用 ACORN.
- HNSW 從 `M=16`, `ef_construct=100` 起, 查詢 `ef=128`; 以`對照 exact search 的 Recall@50 >= 0.98` 調整.
- `量化延後`: 4 萬筆 x 1024 維 float32 約 164 MB. 超過 10 萬筆, 或 Qdrant 記憶體超過 800 MB 時才開 int8. IVF / PQ 不採用.
- `換 embedding 模型`: 建新 collection, 跑完 golden 後切 alias, 舊的刪除.

### 4.3 重排 (Reranking)

- 粗排 50, 精排取 5 (允許 3-8). Reranker 讀 Child, LLM 讀 Parent.
- `回答門檻用 reranker 分數`: RRF 只反映名次, 第一名永遠高分, 不能判斷`有沒有答案`. 既有專案的 0.62 與 0.40 也不能沿用, 必須重新校準.
- `llama-server` 的 `--ubatch-size` 要容得下 query + Child 前綴 + Child, 否則請求失敗.

### 4.4 快取 (Caching)

| 快取 | 位置 | key | 失效 |
| --- | --- | --- | --- |
| 攝取 embedding | MySQL | SHA-256(Child 全文) + 模型版本 | 內容或模型改變; `只改權限不重算` |
| query embedding | Redis | 正規化 query + 模型版本 | TTL 24 小時 |
| rerank 分數 | Redis | query hash + Child hash + 模型版本 | TTL 24 小時 |
| semantic cache | Qdrant 獨立 collection | query 向量, 過濾 `kb_id` + `roles` 集合 hash + `kb_version` + prompt 版本 + LLM 版本 | `kb_version` 改變即全部失效; `expires_at` 上限 7 天 |

- `kb_version` 在任何文件新增, 更新, 刪除或權限改變時加一. 這比逐條追蹤來源簡單, 也不會漏清; 代價是更新頻繁時命中率低, 屆時才改成依 `doc_id` 清除.
- `門檻從 0.95 起, 不直接信任`: 只差一個否定詞, 型號或數字的問句, 向量可能極為相近. 上線條件是 50 組`相似但答案不同`的問句誤命中為 0.
- 只存通過輸出防護的答案, 不存拒答.

### 4.5 可觀測性 (Observability)

- `一個請求一條 trace`: span 為 `guard.input`, `cache`, `embed`, `search`, `rerank`, `hydrate`, `llm` (含 TTFT), `guard.output`. 屬性只放 id, 分數, 耗時, token; `query 與文件原文不進 trace`.
- `指標`: RED 沿用 inf 規範, 另加 zero-hit rate, 拒答率, cache 命中率, 引用點擊率, `llm_tokens`, `llm_cost_usd`.
- `離線評估`: `rag eval` 輸出 Recall@50, Recall@5, MRR, 拒答正確率, 權限洩漏數.
- `線上評估`: 抽樣 5%, 以不同於回答模型的 judge 評 context precision, faithfulness, answer relevance. context recall 需要標準答案, 只在 golden set 量. judge 先與 50 筆人工標註比對, 一致率達 85% 才用於告警.
- `漂移`: 每週比較 query 的 top-1 rerank 分數分佈; 低分與倒讚案例進入待審清單, `人工確認後`才併入 golden set.

### 4.6 防護 (Guardrails)

| 層 | 措施 | 失敗時 |
| --- | --- | --- |
| 攝取 | 掃描密鑰與注入樣式, 命中即隔離, 不進索引 | 等待人工放行 |
| 輸入 | 長度上限; 離題由回答門檻處理; PII (身分證, 信用卡含檢查碼, 電話, email) 遮罩後才送外部 LLM | 400 |
| 檢索 | Qdrant 查詢帶 `allowed_roles` 過濾, 取 Parent 時由 MySQL 重驗權限與刪除狀態 | 該片段不存在 |
| 生成 | 檢索文字以資料區塊包裝, LLM 無 tool, 無對外連線 | - |
| 輸出 | 1. JSON schema 2. 引用的 id 必須在 Evidence 內 3. 每句主張對引用片段做 NLI | 拒答 |

- `注入分類器只是輔助`: 真正的防線是 LLM 沒有可被劫持的能力, 且看不到無權限的內容.
- `NLI 模型在 M4 選定`: 比較多語 mDeBERTa NLI 與既有 Laya. Laya 的中文題實測 33%-73%, context 上限 1,024 tokens, 預期不足, 以 60 組中文樣本實測決定.

### 4.7 預算 (Quality / Latency / Cost)

以下都是`起始目標`, M2 與 M4 量測後修訂.

| 路徑 | p95 目標 | 品質目標 |
| --- | --- | --- |
| search | 800 ms (embed 100, search 100, rerank 500, 其他 100) | Recall@50 >= 0.95, Recall@5 >= 0.85 |
| answer, 未命中 | 6 s (LLM 約 4 s, NLI 500 ms) | faithfulness >= 0.90, 拒答正確率 >= 0.90 |
| answer, 命中 cache | 200 ms | 誤命中 0 |
| 權限 | - | 洩漏數 0, 任何一筆都擋下發佈 |

超出延遲時的調整順序: 候選數 50 → 30, 再減 Child 長度, 最後才換較小的 reranker. 不關閉輸出防護.

## 5. 清晰與可擴充性檢查 (Clarity & Scalability Check)

| 檢查 | 結果 |
| --- | --- |
| 單一職責 | 五個 package 各一職責; HTTP 與業務分離 |
| 依賴方向 | 單向; `retrieve` 不知道 `answer` 存在, 因此 search 可獨立上線 |
| 可替換性 | 換模型或向量庫只動 `svc/upstream` 與重建索引 |
| 水平擴充 | rag 無狀態; 單點是 mac-server 的模型服務 |
| 擴充點 | 新知識庫 = 新 `kb_id`, 不改程式 |

| 風險 | 處置 |
| --- | --- |
| mac-server 離線, 全部查詢失敗 | 回 503 並告警; 不做 BM25 降級, 因為回答門檻依賴 reranker 分數. 每月可用率低於 99% 時才把模型移到 liva |
| workspace 文件含密鑰 | 攝取掃描 + 預設 `external_ok=false` |
| liva 記憶體不足 | 2026-12-11 實測共 8 GB, 可用約 2 GB; Qdrant 上限 1 GB, M3 部署前再量一次 |
| mac-server 尚不可用 | 2026-12-11 它的 Ollama 沒有對 LAN 開放; M1 與 M2 的模型跑在開發機 |
| golden set 由 LLM 出題而偏向容易題 | 題目須人工確認, 至少 30% 來自真實問句 |

## 6. 漸進落地步驟 (Incremental Steps)

每步可獨立交付; 上一步的驗收沒過就不開始下一步.

| 步驟 | 交付 | 驗收 | 回滾 |
| --- | --- | --- | --- |
| `M1 最短通路` | `rag ingest`, `rag search`, `rag eval`; 父子切分, dense 檢索, MySQL + Qdrant, 攝取密鑰掃描; golden 100 題 (60 可答, 20 不可答, 20 權限) | 同一批文件重跑 ingest, embedding 呼叫數為 0; `rag eval` 印出基準數字; 表格與 code block 無被切斷案例 | 刪除 Qdrant collection |
| `M2 檢索品質` | BM25 + RRF, rerank, 回答門檻 | Recall@50 >= 0.95, Recall@5 >= 0.85, 20 題不可答至少拒 18 題; 附 M1 前後對照 | 回退版本, collection 不變 |
| `M3 權限與上線` | `allowed_roles` 強制過濾, documents 與 search API, trace, dashboard, 部署 liva | 20 題權限題洩漏 0; 刪除文件後下一次查詢查不到; search p95 <= 800 ms | 停用 rag 容器, agent 退回 grep |
| `M4 有據回答` | answer API, PII 遮罩, 引用驗證, NLI | faithfulness >= 0.90; 20 份植入注入指令的文件, 劫持成功 0 次; 偽造引用全部被擋 | 關閉 answer 路由, search 不受影響 |
| `M5 快取` | query 與 rerank cache, semantic cache | 50 組相似異義問句誤命中 0; 跨角色命中 0; 文件更新後舊答案不再出現; 命中 p95 <= 200 ms | 設定關閉 semantic cache |
| `M6 評估閉環` | 5% 線上評估, feedback API, 每週漂移報告, 待審題清單 | judge 與人工一致率 >= 85%; 一筆倒讚能走完 `待審 → golden set` | 停用評估排程 |

M3 之前先完成: mac-server 上兩個模型服務可用 (`/v1/embeddings`, `/v1/rerank` 回 200); 共用 MySQL 建立 `rag` database.

### M1 基準 (Baseline, 2026-12-12)

1,601 份文件, 22,329 個 Child, dense 檢索. 題目由 Claude 出題, `尚未經人工確認`, 因此數字只能用於前後比較.

| 指標 | M1 | M2 目標 |
| --- | --- | --- |
| Recall@50 | 0.867 | 0.95 |
| Recall@5 | 0.617 | 0.85 |
| MRR | 0.458 | - |
| 權限洩漏 (20 題) | 0 (對照: 有權限的角色 20 題全部找得到) | 0 |

- 第一名的 cosine 分數, 可答題為 0.556-0.769, 不可答題為 0.440-0.657, `兩者重疊`: 不能用 cosine 當回答門檻, 印證 4.3 節.
- 23 題未進前 5, 其中部分題目有另一份文件也能回答 (例如 stts 的預算), 屬於 golden set 的標註問題, 人工確認時一併修正.
- 首次攝取 53 分鐘; 重跑 4 秒內, embedding 計算 0 次. Qdrant 用 94 MB 記憶體.

### 六個環節對照 (Coverage)

| 環節 | 步驟 | 刻意延後 |
| --- | --- | --- |
| 切分 | M1 | semantic chunking, LLM 摘要前綴 |
| 索引 | M1, M2, M3 | 量化, IVF / PQ, SPLADE |
| 重排 | M2 | - |
| 快取 | M1 (攝取), M5 | 依 `doc_id` 精準清除 |
| 可觀測性 | M1 (eval), M3 (trace), M6 | Langfuse / Phoenix |
| 防護 | M1 (攝取), M3 (權限), M4 (輸入與輸出) | 獨立的注入分類模型 |

## 7. 依據 (Sources)

- Qdrant tokenizer 與 BM25: <https://qdrant.tech/documentation/manage-data/indexing/>
- Qdrant hybrid 與 RRF: <https://qdrant.tech/documentation/search-tuning/hybrid-search/>
- Qdrant 過濾與 HNSW: <https://qdrant.tech/documentation/search-design/vector-search-filtering/>
- llama-server rerank: <https://github.com/ggml-org/llama.cpp/blob/master/tools/server/README.md>
