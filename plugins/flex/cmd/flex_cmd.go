package cmd

import (
	"github.com/Salvadego/hac/hac"
	"github.com/spf13/cobra"
)

var flexSQL queryFlags

var flexSQLCmd = &cobra.Command{
	Use:   "sql [SQL_QUERY]",
	Short: "Run raw SQL",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return flexSQL.run(cmd, args, false, func(text string) hac.FlexQuery {
			return hac.FlexQuery{SQLQuery: text}
		})
	},
}

func init() {
	flexSQL.register(flexSQLCmd, "File with SQL")
	rootCmd.AddCommand(flexSQLCmd)
}
