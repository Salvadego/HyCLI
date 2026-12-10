package cmd

import (
	"HyCLI/internal/output"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/Salvadego/hac/hac"
	"github.com/spf13/cobra"
)

// pkCountMax bounds how many PKs one command analyzes (one request each).
const pkCountMax = 100

var (
	pkItem   bool
	pkFormat output.Format
)

// pkResult is one analyzed PK, with the item when --item is given.
type pkResult struct {
	Analysis *hac.PKAnalyzeResponse `json:"analysis"`
	Item     *hac.Item              `json:"item,omitempty"`
}

var pkCmd = &cobra.Command{
	Use:   "pk PK...",
	Short: "Decode PKs: type, cluster, creation time; --item also loads the item",
	Args:  cobra.RangeArgs(1, pkCountMax),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := pkFormat.Validate(); err != nil {
			return err
		}
		for _, pk := range args {
			if _, err := strconv.ParseUint(pk, 10, 64); err != nil {
				return fmt.Errorf("%q is not a PK (a positive number)", pk)
			}
		}
		client, _, err := connect(cmd, 0)
		if err != nil {
			return err
		}

		results := make([]pkResult, 0, len(args))
		for _, pk := range args {
			analysis, err := client.PKA.Analyze(cmd.Context(), hac.PKAnalyzeRequest{PKString: pk})
			if err != nil {
				return err
			}
			if analysis.PossibleException != nil {
				detail, _ := json.Marshal(analysis.PossibleException)
				return fmt.Errorf("HAC could not analyze %s: %.200s", pk, detail)
			}
			result := pkResult{Analysis: analysis}
			if pkItem {
				result.Item, err = client.Items.Get(cmd.Context(), pk)
				if err != nil {
					return err
				}
			}
			results = append(results, result)
		}

		if pkFormat == output.JSON {
			return output.PrintJSON(results)
		}
		return printPKResults(results)
	},
}

func printPKResults(results []pkResult) error {
	rows := make([][]string, 0, len(results))
	for _, r := range results {
		a := r.Analysis
		// Counter-based PKs carry a counter, not a timestamp.
		created := a.PKCreationDate
		if a.CounterBased {
			created = "(counter-based)"
		}
		rows = append(rows, []string{a.PKString, a.PKComposedTypeCode,
			strconv.Itoa(a.PKTypeCode), strconv.Itoa(a.PKClusterId), created})
	}
	if err := output.PrintTable([]string{"PK", "TYPE", "TYPECODE", "CLUSTER", "CREATED"},
		rows); err != nil {
		return err
	}

	for _, r := range results {
		if r.Item == nil {
			continue
		}
		fmt.Printf("\n%s %s\n", r.Item.Type, r.Item.PK)
		keys := sortedKeys(r.Item.Attributes)
		itemRows := make([][]string, 0, len(keys))
		for _, key := range keys {
			itemRows = append(itemRows, []string{key, attributeText(r.Item.Attributes[key])})
		}
		if err := output.PrintTable([]string{"ATTRIBUTE", "VALUE"}, itemRows); err != nil {
			return err
		}
	}
	return nil
}

// attributeText renders an item attribute: strings as is, lists as JSON.
func attributeText(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	default:
		text, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v)
		}
		return string(text)
	}
}

func init() {
	pkCmd.Flags().BoolVarP(&pkItem, "item", "i", false, "Also load the item and show its attributes")
	output.AddFlag(pkCmd, &pkFormat)
	rootCmd.AddCommand(pkCmd)
}
