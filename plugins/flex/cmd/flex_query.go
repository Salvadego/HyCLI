package cmd

import (
	"encoding/csv"
	"encoding/json"
	"flex/utils"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/Salvadego/hac/hac"
	"github.com/spf13/cobra"
)

type OutputType string

const (
	TableOutput OutputType = "table"
	JSONOutput  OutputType = "json"
	CSVOutput   OutputType = "csv"
)

// queryFlags are shared by `query` and `sql`.
type queryFlags struct {
	file       string
	output     string
	countMax   int
	user       string
	locale     string
	dataSource string
	commit     bool
}

func (f *queryFlags) register(cmd *cobra.Command, fileHelp string) {
	cmd.Flags().StringVarP(&f.file, "file", "f", "", fileHelp)
	cmd.Flags().StringVarP(&f.output, "output", "o", "table", "table|json|csv")
	cmd.Flags().IntVarP(&f.countMax, "max", "m", 100, "Max results")
	cmd.Flags().StringVar(&f.user, "user", "",
		"Run the query as this user (default: the client's login user)")
	cmd.Flags().StringVar(&f.locale, "locale", "en", "Session locale for localized attributes")
	cmd.Flags().StringVar(&f.dataSource, "data-source", "master", "Data source id")
	cmd.Flags().BoolVarP(&f.commit, "commit", "c", false, "Commit changes")
	cmd.RegisterFlagCompletionFunc("output", utils.CompleteOutputFormat)
}

// text returns the query from --file or the first argument.
func (f *queryFlags) text(args []string) (string, error) {
	if f.file != "" {
		content, err := os.ReadFile(f.file)
		if err != nil {
			return "", err
		}
		return string(content), nil
	}
	if len(args) == 0 {
		return "", fmt.Errorf("a query is required unless --file is used")
	}
	return args[0], nil
}

// run executes the query and prints it. buildQuery puts the text in the right field.
func (f *queryFlags) run(cmd *cobra.Command, args []string, sqlOnly bool,
	buildQuery func(text string) hac.FlexQuery) error {
	text, err := f.text(args)
	if err != nil {
		return err
	}

	client, selected, err := connect(cmd, 0)
	if err != nil {
		return err
	}

	query := buildQuery(text)
	query.User = f.user
	if query.User == "" {
		query.User = selected.Client.User
	}
	query.MaxCount = f.countMax
	query.Locale = f.locale
	query.DataSource = f.dataSource
	query.Commit = f.commit

	resp, err := client.Flex.Execute(cmd.Context(), query, nil)
	if err != nil {
		return err
	}
	if sqlOnly {
		fmt.Println(resp.Query)
		return resp.Err()
	}
	return flexQueryOutput(resp, OutputType(f.output))
}

var (
	flexQuery    queryFlags
	flexQuerySQL bool
)

var flexQueryCmd = &cobra.Command{
	Use:   "query [FLEXSEARCH_QUERY]",
	Short: "Run a FlexibleSearch query",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return flexQuery.run(cmd, args, flexQuerySQL, func(text string) hac.FlexQuery {
			return hac.FlexQuery{FlexibleSearchQuery: text}
		})
	},
}

func flexOutputSuccess(resp *hac.FlexSearchResponse, out OutputType) error {
	switch out {
	case JSONOutput:
		b, err := json.MarshalIndent(resp.ResultList, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(b))
		return nil

	case CSVOutput:
		w := csv.NewWriter(os.Stdout)
		if err := w.Write(resp.Headers); err != nil {
			return err
		}
		for _, row := range resp.ResultList {
			if err := w.Write(row); err != nil {
				return err
			}
		}
		w.Flush()
		return w.Error()

	default:
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, strings.Join(resp.Headers, "\t"))
		for _, row := range resp.ResultList {
			fmt.Fprintln(w, strings.Join(row, "\t"))
		}
		return w.Flush()
	}
}

func flexOutputException(resp *hac.FlexSearchResponse, out OutputType) error {
	switch out {
	case JSONOutput:
		b, err := json.MarshalIndent(resp.Exception, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(b))
	case CSVOutput:
		w := csv.NewWriter(os.Stdout)
		if err := w.Write([]string{"Exception"}); err != nil {
			return err
		}
		if err := w.Write([]string{resp.Exception.Cause.Message}); err != nil {
			return err
		}
		w.Flush()
		if err := w.Error(); err != nil {
			return err
		}
	}
	// The table format prints nothing here: cobra prints the returned error.
	return resp.Err()
}

func flexQueryOutput(resp *hac.FlexSearchResponse, out OutputType) error {
	if resp.Err() != nil {
		return flexOutputException(resp, out)
	}
	return flexOutputSuccess(resp, out)
}

func init() {
	flexQuery.register(flexQueryCmd, "File with FlexibleSearch query")
	flexQueryCmd.Flags().BoolVar(&flexQuerySQL, "sql", false, "Print only generated SQL")
	rootCmd.AddCommand(flexQueryCmd)
}
