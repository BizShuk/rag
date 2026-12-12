// Package cmd 是 cobra 命令目錄: 每個命令一個檔案, 命令是 package-level exported var.
package cmd

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	sdkcmd "github.com/bizshuk/gosdk/v2/cmd"
	"github.com/bizshuk/gosdk/v2/config"
	"github.com/spf13/cobra"

	"github.com/bizshuk/rag/config/example"
	"github.com/bizshuk/rag/model"
)

var RootCmd = &cobra.Command{
	Use:   model.APP_NAME,
	Short: "知識檢索服務",
	Long: `rag 把文件切成可檢索的片段, 依權限找出證據.

設定在 ~/.config/rag/: settings.json (一般設定) 與 .env (DB_DSN).
用 rag config default 產生, rag config 檢視合併後結果.`,
	SilenceUsage:  true,
	SilenceErrors: true,
}

func init() {
	cobra.OnInitialize(func() {
		config.Default(
			config.WithAppName(model.APP_NAME),
			config.WithConfigDir(model.CONFIG_DIR),
			config.WithDefaultValue(string(example.Settings)),
		)
	})
	RootCmd.AddCommand(sdkcmd.ConfigCmd)
}

func Execute() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := RootCmd.ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, model.APP_NAME+":", err)
		os.Exit(1)
	}
}
