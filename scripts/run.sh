#!/usr/bin/env bash
# run.sh: 設定前置作業, 不安裝, 不啟動服務, 可重複執行 (idempotent).
# 由 package.json 的 `run:setup` 叫用.
set -euo pipefail

CONFIG_ROOT="${HOME}/.config/rag"
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

mkdir -p "${CONFIG_ROOT}/data" "${CONFIG_ROOT}/logs" "${REPO_ROOT}/tmp"
[[ -e "${REPO_ROOT}/tmp/config" ]] || ln -s "${CONFIG_ROOT}" "${REPO_ROOT}/tmp/config"

# 已存在的值一律保留, 只補缺少的 key.
(cd "${REPO_ROOT}" && go run . config default)
echo "資料庫: 把 DB_DSN 填進 ${CONFIG_ROOT}/.env"
