// Package output prints command results as aligned tables or JSON.
package output

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
)

// Format is the value of a command's -o flag.
type Format string

const (
	Table Format = "table"
	JSON  Format = "json"
)

// AddFlag registers -o/--output on cmd.
func AddFlag(cmd *cobra.Command, format *Format) {
	*format = Table
	cmd.Flags().StringVarP((*string)(format), "output", "o", string(Table), "table|json")
	_ = cmd.RegisterFlagCompletionFunc("output", func(*cobra.Command, []string, string) (
		[]string, cobra.ShellCompDirective) {
		return []string{string(Table), string(JSON)}, cobra.ShellCompDirectiveNoFileComp
	})
}

// Validate rejects unknown formats before any request is sent.
func (f Format) Validate() error {
	if f != Table && f != JSON {
		return fmt.Errorf("unknown output format %q (use table or json)", f)
	}
	return nil
}

// PrintJSON writes v as indented JSON to stdout.
func PrintJSON(v any) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(v)
}

// PrintTable writes rows under headers, columns aligned, to stdout.
func PrintTable(headers []string, rows [][]string) error {
	return WriteTable(os.Stdout, headers, rows)
}

// WriteTable is PrintTable to any writer. Tabs and newlines inside cells are
// replaced, so a value cannot break the table layout.
func WriteTable(w io.Writer, headers []string, rows [][]string) error {
	writer := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	if len(headers) > 0 {
		fmt.Fprintln(writer, strings.Join(headers, "\t"))
	}
	clean := strings.NewReplacer("\t", " ", "\n", "⏎", "\r", "")
	for _, row := range rows {
		cells := make([]string, len(row))
		for i, cell := range row {
			cells[i] = clean.Replace(cell)
		}
		fmt.Fprintln(writer, strings.Join(cells, "\t"))
	}
	return writer.Flush()
}

// Note prints a message for the user on stderr, keeping stdout for results.
func Note(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
}
