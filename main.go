// Command rag 是知識檢索服務: 把文件切成可檢索的片段, 依權限找出證據.
//
// 業務定義見 README.md, 技術脈絡見 AGENTS.md.
package main

import (
	_ "github.com/bizshuk/gosdk/v2/log" // init() 依 LOG_LEVEL / LOG_FORMAT 設定 slog 全域 logger

	"github.com/bizshuk/rag/cmd"
)

func main() {
	cmd.Execute()
}
