# 術語表 (Terminology)

| 術語 | 定義 |
| --- | --- |
| `kb` (知識庫) | 一組文件與其權限的命名空間, 例如 `workspace-docs`; 檢索不跨 kb |
| `Document` (文件) | 一份來源檔; 權限 (`allowed_roles`) 的最小單位 |
| `Parent` | 約 1024 tokens 的大片段, 交給 LLM 閱讀; 存 MySQL |
| `Child` | 128-256 tokens 的小片段, 用於檢索; 存 Qdrant, 以 `parent_id` 指向 Parent |
| `Principal` (呼叫者) | 通過驗證的身分: 可用的 kb 與 roles |
| `Evidence` (證據) | 通過重排與門檻, 可以餵給 LLM 的 Parent |
| `Answer gate` (回答門檻) | 最高 reranker 分數低於它就拒答 |
| `Golden set` | 有標準答案的測試題, 檢索品質的唯一判準 |
