package cmd

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/bizshuk/rag/svc/eval"
)

var EvalCmd = &cobra.Command{
	Use:   "eval <golden.yaml>",
	Short: "以 golden set 量測檢索品質; 有權限洩漏時以錯誤結束",
	Args:  cobra.ExactArgs(1),
	RunE: func(c *cobra.Command, args []string) error {
		g, err := eval.Load(args[0])
		if err != nil {
			return err
		}
		svc, closeFn, err := openRetriever()
		if err != nil {
			return err
		}
		defer closeFn()
		rep, err := eval.Run(c.Context(), svc, g)
		if err != nil {
			return err
		}
		out := c.OutOrStdout()
		for _, m := range rep.Missed {
			fmt.Fprintf(out, "未進前 5 (名次 %d): %s\n  答案: %s\n  第一名: %s\n", m.Rank, m.Case.Query, m.Case.Path, m.Top)
		}
		fmt.Fprintf(out, "可答 %d 題: Recall@50 %.3f, Recall@5 %.3f, MRR %.3f\n", rep.Answerable, rep.RecallAll, rep.Recall5, rep.MRR)
		fmt.Fprintf(out, "第一名分數: 可答 %s; 不可答 %s\n", band(rep.AnswerScores), band(rep.NoAnswerScores))
		fmt.Fprintf(out, "權限 %d 題: 洩漏 %d\n", rep.Forbidden, len(rep.Leaks))
		if len(rep.Leaks) > 0 {
			return errors.New("權限洩漏: " + fmt.Sprint(rep.Leaks))
		}
		return nil
	},
}

// band 以 最低 / 中位 / 最高 描述一組已排序的分數.
func band(s []float32) string {
	if len(s) == 0 {
		return "無"
	}
	return fmt.Sprintf("%.3f / %.3f / %.3f", s[0], s[len(s)/2], s[len(s)-1])
}

func init() { RootCmd.AddCommand(EvalCmd) }
