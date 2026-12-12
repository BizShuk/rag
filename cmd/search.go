package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/bizshuk/rag/svc/retrieve"
)

var SearchCmd = &cobra.Command{
	Use:   "search <kb> <query>",
	Short: "以指定角色檢索, 列出證據",
	Args:  cobra.ExactArgs(2),
	RunE: func(c *cobra.Command, args []string) error {
		svc, closeFn, err := openRetriever()
		if err != nil {
			return err
		}
		defer closeFn()
		roles, _ := c.Flags().GetStringSlice("role")
		found, err := svc.Search(c.Context(), retrieve.Query{KB: args[0], Text: args[1], Roles: roles})
		if err != nil {
			return err
		}
		out := c.OutOrStdout()
		if len(found) == 0 {
			fmt.Fprintln(out, "沒有結果")
		}
		for _, e := range found[:min(len(found), viper.GetInt("search_top_k"))] {
			fmt.Fprintf(out, "── %.3f  %s > %s\n%s\n\n", e.Score, e.Path, e.Heading, e.Text)
		}
		return nil
	},
}

func init() {
	SearchCmd.Flags().StringSlice("role", nil, "呼叫者的角色, 可重複 (例: --role dev)")
	_ = SearchCmd.MarkFlagRequired("role")
	RootCmd.AddCommand(SearchCmd)
}
