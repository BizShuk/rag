package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

var MigrateCmd = &cobra.Command{
	Use:   "migrate",
	Short: "建立或更新資料表, 不寫入資料",
	Args:  cobra.NoArgs,
	RunE: func(c *cobra.Command, _ []string) error {
		st, err := openStore()
		if err != nil {
			return err
		}
		if err := st.Migrate(c.Context()); err != nil {
			return err
		}
		fmt.Fprintln(c.OutOrStdout(), "documents, parents, embeddings 已就緒")
		return nil
	},
}

func init() { RootCmd.AddCommand(MigrateCmd) }
