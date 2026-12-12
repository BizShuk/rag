package cmd

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/bizshuk/rag/svc/ingest"
)

var IngestCmd = &cobra.Command{
	Use:   "ingest <kb>",
	Short: "攝取一個知識庫: 掃描, 切分, 轉向量, 寫入索引; 來源已刪除的文件一併移除",
	Args:  cobra.ExactArgs(1),
	RunE: func(c *cobra.Command, args []string) error {
		ctx, out := c.Context(), c.OutOrStdout()
		kb, err := loadKB(args[0])
		if err != nil {
			return err
		}
		st, err := openStore()
		if err != nil {
			return err
		}
		ix, err := openIndex()
		if err != nil {
			return err
		}
		defer ix.Close()
		created, err := ix.Ensure(ctx, viper.GetInt("embed_dim"))
		if err != nil {
			return err
		}
		secrets, err := ingest.NewSecretScanner()
		if err != nil {
			return err
		}
		force, _ := c.Flags().GetBool("force")
		start := time.Now()
		rep, err := ingest.New(st, ix, openEmbedder(), secrets).Run(ctx, kb, force || created, func(done, total int) {
			if done%50 == 0 || done == total {
				fmt.Fprintf(c.ErrOrStderr(), "%d/%d (%s)\n", done, total, time.Since(start).Round(time.Second))
			}
		})
		if err != nil {
			return err
		}
		total, err := ix.Count(ctx, kb.ID)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "文件 %d: 更新 %d, 不變 %d, 改權限 %d, 刪除 %d, 隔離 %d\n",
			rep.Scanned, rep.Updated, rep.Unchanged, rep.RolesChanged, rep.Deleted, len(rep.Quarantined))
		fmt.Fprintf(out, "片段: 寫入 %d, 計算 embedding %d, 索引現有 %d\n", rep.Children, rep.Embedded, total)
		for _, q := range rep.Quarantined {
			fmt.Fprintln(out, "隔離:", q)
		}
		return nil
	},
}

func init() {
	IngestCmd.Flags().Bool("force", false, "略過內容比對, 全部重寫 (向量仍走快取)")
	RootCmd.AddCommand(IngestCmd)
}
