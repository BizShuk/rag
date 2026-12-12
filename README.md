# rag — 知識檢索與有據回答服務 (Retrieval-Augmented Generation)

把文件變成`可檢索, 可引用, 受權限控管`的知識庫, 讓 agent 與使用者得到有出處的答案.
資料不足時回答 `現有資料不足以回答此問題`, 不猜.

`狀態`: M1, 可在本機以 CLI 攝取與檢索 workspace 文件; 尚未部署. 計畫見 [plans/2026-12-11-architecture-rag.md](plans/2026-12-11-architecture-rag.md).

## 業務領域 (Business Domains)

| 領域 | 回答什麼 | 核心實體 |
| --- | --- | --- |
| 攝取 (Ingestion) | 文件怎麼變成可檢索的片段 | `Document`, `Parent`, `Child` |
| 檢索 (Retrieval) | 這個人問這句話, 該看到哪些片段 | `Principal`, `Evidence` |
| 回答 (Answering) | 依片段產生附引用的答案, 或拒答 | `Answer`, `Citation` |
| 評估 (Evaluation) | 品質有沒有變好, 哪裡變差 | `GoldenCase`, `Feedback` |

## 使用者 (Consumers)

1. 工作區的 coding agent 與開發者: 查詢 workspace 文件 (首個知識庫)
2. `customer_service`, `conversation_agent`: 之後以 API 取代各自的檢索; 不在第一版
