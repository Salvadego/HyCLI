package cmd

import (
	"HyCLI/internal/output"
	"fmt"
	"strings"

	"github.com/Salvadego/hac/hac"
	"github.com/spf13/cobra"
)

var cronCmd = &cobra.Command{
	Use:   "cron",
	Short: "List, run and abort cronjobs, and read their logs",
}

var (
	cronListStatus string
	cronListLimit  int
	cronListFormat output.Format
)

var cronListCmd = &cobra.Command{
	Use:     "ls [CODE-FILTER]",
	Aliases: []string{"list"},
	Short:   "List cronjobs whose code contains the filter",
	Args:    cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := cronListFormat.Validate(); err != nil {
			return err
		}
		client, _, err := connect(cmd, 0)
		if err != nil {
			return err
		}
		query := hac.CronJobQuery{Status: cronListStatus, Limit: cronListLimit}
		if len(args) == 1 {
			query.Code = args[0]
		}
		list, err := client.CronJobs.List(cmd.Context(), query)
		if err != nil {
			return err
		}
		if list.Truncated {
			output.Note("showing the first %d cronjobs; narrow the search or raise --limit",
				len(list.CronJobs))
		}
		if cronListFormat == output.JSON {
			return output.PrintJSON(list.CronJobs)
		}
		rows := make([][]string, 0, len(list.CronJobs))
		for _, c := range list.CronJobs {
			rows = append(rows, []string{c.Code, c.Job, c.Status, c.Result, shortTime(c.StartTime),
				shortTime(c.EndTime), strings.Join(c.Triggers, " | ")})
		}
		return output.PrintTable([]string{"CODE", "JOB", "STATUS", "RESULT", "STARTED", "ENDED",
			"TRIGGERS"}, rows)
	},
}

var cronRunCmd = &cobra.Command{
	Use:   "run CODE",
	Short: "Start a cronjob now (asynchronously)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		client, selected, err := connect(cmd, 0)
		if err != nil {
			return err
		}
		if err := client.CronJobs.Run(cmd.Context(), args[0]); err != nil {
			return err
		}
		fmt.Printf("started %s on %s; follow it with `hycli cron ls %s` or `hycli cron logs %s`\n",
			args[0], selected.Name, args[0], args[0])
		return nil
	},
}

var cronAbortCmd = &cobra.Command{
	Use:   "abort CODE",
	Short: "Ask a running cronjob to stop",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		client, selected, err := connect(cmd, 0)
		if err != nil {
			return err
		}
		if err := client.CronJobs.Abort(cmd.Context(), args[0]); err != nil {
			return err
		}
		fmt.Printf("abort requested for %s on %s; it stops at its next abort check\n", args[0],
			selected.Name)
		return nil
	},
}

var (
	cronLogsLines  int
	cronLogsFormat output.Format
)

var cronLogsCmd = &cobra.Command{
	Use:   "logs CODE",
	Short: "Print the last lines of a cronjob's newest log",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := cronLogsFormat.Validate(); err != nil {
			return err
		}
		client, _, err := connect(cmd, 0)
		if err != nil {
			return err
		}
		logs, err := client.CronJobs.Logs(cmd.Context(), args[0], cronLogsLines)
		if err != nil {
			return err
		}
		if cronLogsFormat == output.JSON {
			return output.PrintJSON(logs)
		}
		if logs.Note != "" {
			output.Note("%s", logs.Note)
		}
		if logs.Source == "none" {
			output.Note("%s has no logs", logs.Code)
			return nil
		}
		for _, line := range logs.Lines {
			fmt.Println(line)
		}
		return nil
	},
}

// shortTime turns "2026-12-09T10:00:00.123Z" into "2026-12-09 10:00:00".
func shortTime(iso string) string {
	if len(iso) < 19 {
		return iso
	}
	return strings.Replace(iso[:19], "T", " ", 1)
}

// completeCronJobs asks the server for cronjob codes containing toComplete.
func completeCronJobs(cmd *cobra.Command, args []string, toComplete string) ([]string,
	cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	client := completionClient(cmd)
	if client == nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	list, err := client.CronJobs.List(cmd.Context(), hac.CronJobQuery{Code: toComplete,
		Limit: 200})
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	codes := make([]string, 0, len(list.CronJobs))
	for _, c := range list.CronJobs {
		codes = append(codes, c.Code)
	}
	return filterPrefix(codes, toComplete), cobra.ShellCompDirectiveNoFileComp
}

func init() {
	cronListCmd.Flags().StringVarP(&cronListStatus, "status", "s", "",
		"Only this status: RUNNING, FINISHED, ABORTED, ...")
	cronListCmd.Flags().IntVarP(&cronListLimit, "limit", "n", 200, "Most cronjobs shown (max 10000)")
	output.AddFlag(cronListCmd, &cronListFormat)

	cronLogsCmd.Flags().IntVarP(&cronLogsLines, "lines", "l", 100, "Lines to show (max 5000)")
	output.AddFlag(cronLogsCmd, &cronLogsFormat)

	for _, c := range []*cobra.Command{cronRunCmd, cronAbortCmd, cronLogsCmd} {
		c.ValidArgsFunction = completeCronJobs
	}
	cronCmd.AddCommand(cronListCmd, cronRunCmd, cronAbortCmd, cronLogsCmd)
	rootCmd.AddCommand(cronCmd)
}
