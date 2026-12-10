package cmd

import (
	"HyCLI/internal/hacconn"
	"HyCLI/internal/output"
	"HyCLI/internal/utils"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/Salvadego/hac/hac"
	"github.com/spf13/cobra"
)

// propLimitAll is the most properties diff compares; the library maximum.
const propLimitAll = 10_000

var propCmd = &cobra.Command{
	Use:   "prop",
	Short: "Read and change configuration properties",
	Long: `Read and change configuration properties of the running platform.

Changes made with set and rm apply at runtime only, on the node that answers:
they are not written to local.properties and are lost on restart.`,
}

var propGetFormat output.Format

var propGetCmd = &cobra.Command{
	Use:   "get KEY...",
	Short: "Print property values (one key: the bare value)",
	Args:  cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := propGetFormat.Validate(); err != nil {
			return err
		}
		client, _, err := connect(cmd, 0)
		if err != nil {
			return err
		}
		values, err := client.Properties.Get(cmd.Context(), args...)
		if err != nil {
			return err
		}

		var missing []string
		for _, key := range args {
			if _, ok := values[key]; !ok {
				missing = append(missing, key)
			}
		}
		if propGetFormat == output.JSON {
			if err := output.PrintJSON(values); err != nil {
				return err
			}
		} else if len(args) == 1 && len(missing) == 0 {
			fmt.Println(values[args[0]])
		} else {
			for _, key := range args {
				if value, ok := values[key]; ok {
					fmt.Printf("%s=%s\n", key, value)
				}
			}
		}
		if len(missing) > 0 {
			return fmt.Errorf("not set: %s", strings.Join(missing, ", "))
		}
		return nil
	},
}

var (
	propListRegex  string
	propListLimit  int
	propListFormat output.Format
)

var propListCmd = &cobra.Command{
	Use:     "ls [PREFIX]",
	Aliases: []string{"list"},
	Short:   "List properties, optionally by key prefix or regex",
	Args:    cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := propListFormat.Validate(); err != nil {
			return err
		}
		client, _, err := connect(cmd, 0)
		if err != nil {
			return err
		}
		query := hac.PropertyQuery{Regex: propListRegex, Limit: propListLimit}
		if len(args) == 1 {
			query.Prefix = args[0]
		}
		list, err := client.Properties.List(cmd.Context(), query)
		if err != nil {
			return err
		}
		if list.Truncated {
			output.Note("showing the first %d properties; narrow the search or raise --limit",
				len(list.Properties))
		}
		if propListFormat == output.JSON {
			return output.PrintJSON(list.Properties)
		}
		keys := sortedKeys(list.Properties)
		rows := make([][]string, 0, len(keys))
		for _, key := range keys {
			rows = append(rows, []string{key, list.Properties[key]})
		}
		return output.PrintTable([]string{"KEY", "VALUE"}, rows)
	},
}

var propSetCmd = &cobra.Command{
	Use:   "set KEY VALUE",
	Short: "Create or change a property at runtime",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		client, selected, err := connect(cmd, 0)
		if err != nil {
			return err
		}
		created, err := client.Properties.Set(cmd.Context(), args[0], args[1])
		if err != nil {
			return err
		}
		verb := "updated"
		if created {
			verb = "created"
		}
		fmt.Printf("%s %s on %s\n", verb, args[0], selected.Name)
		output.Note("runtime only: the change is lost when the server restarts")
		return nil
	},
}

var propRemoveCmd = &cobra.Command{
	Use:     "rm KEY",
	Aliases: []string{"remove", "delete"},
	Short:   "Remove a property at runtime",
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		client, selected, err := connect(cmd, 0)
		if err != nil {
			return err
		}
		if err := client.Properties.Delete(cmd.Context(), args[0]); err != nil {
			return err
		}
		fmt.Printf("removed %s on %s\n", args[0], selected.Name)
		return nil
	},
}

var (
	propDiffPrefix   string
	propDiffRegex    string
	propDiffFormat   output.Format
	propDiffExitCode bool
)

// propDifference is one key whose value differs between two clients.
type propDifference struct {
	Key string `json:"key"`
	// A and B are nil when the key is not set on that client.
	A *string `json:"a"`
	B *string `json:"b"`
}

var errPropertiesDiffer = errors.New("properties differ")

var propDiffCmd = &cobra.Command{
	Use:   "diff CLIENT_A [CLIENT_B]",
	Short: "Compare properties of two clients (one client: against the selected one)",
	Args:  cobra.RangeArgs(1, 2),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := propDiffFormat.Validate(); err != nil {
			return err
		}
		nameA, nameB := selectedClient, args[0]
		if len(args) == 2 {
			nameA, nameB = args[0], args[1]
		}
		query := hac.PropertyQuery{Prefix: propDiffPrefix, Regex: propDiffRegex,
			Limit: propLimitAll}

		propsA, err := fetchProperties(cmd, nameA, query)
		if err != nil {
			return err
		}
		propsB, err := fetchProperties(cmd, nameB, query)
		if err != nil {
			return err
		}

		differences := diffProperties(propsA, propsB)
		if propDiffFormat == output.JSON {
			if err := output.PrintJSON(differences); err != nil {
				return err
			}
		} else {
			rows := make([][]string, 0, len(differences))
			for _, d := range differences {
				rows = append(rows, []string{d.Key, showValue(d.A), showValue(d.B)})
			}
			if err := output.PrintTable([]string{"KEY", strings.ToUpper(labelOf(nameA)),
				strings.ToUpper(labelOf(nameB))}, rows); err != nil {
				return err
			}
			output.Note("%d difference(s)", len(differences))
		}
		if propDiffExitCode && len(differences) > 0 {
			return errPropertiesDiffer
		}
		return nil
	},
}

func fetchProperties(cmd *cobra.Command, name string, query hac.PropertyQuery) (
	map[string]string, error) {
	client, _, err := hacconn.Connect(cmd.Context(), name, hacconn.Options{})
	if err != nil {
		return nil, err
	}
	list, err := client.Properties.List(cmd.Context(), query)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", labelOf(name), err)
	}
	if list.Truncated {
		return nil, fmt.Errorf("%s has more than %d matching properties; narrow with "+
			"--prefix or --regex", labelOf(name), propLimitAll)
	}
	return list.Properties, nil
}

// diffProperties returns the keys whose values differ, sorted by key.
func diffProperties(a, b map[string]string) []propDifference {
	keys := map[string]bool{}
	for key := range a {
		keys[key] = true
	}
	for key := range b {
		keys[key] = true
	}

	differences := []propDifference{}
	for _, key := range sortedKeys(keys) {
		valueA, inA := a[key]
		valueB, inB := b[key]
		if inA && inB && valueA == valueB {
			continue
		}
		d := propDifference{Key: key}
		if inA {
			d.A = &valueA
		}
		if inB {
			d.B = &valueB
		}
		differences = append(differences, d)
	}
	return differences
}

func showValue(value *string) string {
	if value == nil {
		return "<unset>"
	}
	return *value
}

func labelOf(name string) string {
	if name == "" {
		return "default"
	}
	return name
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func init() {
	output.AddFlag(propGetCmd, &propGetFormat)

	propListCmd.Flags().StringVar(&propListRegex, "regex", "", "Java regex the whole key must match")
	propListCmd.Flags().IntVarP(&propListLimit, "limit", "n", 200, "Most properties shown (max 10000)")
	output.AddFlag(propListCmd, &propListFormat)

	propDiffCmd.Flags().StringVar(&propDiffPrefix, "prefix", "", "Only keys with this prefix")
	propDiffCmd.Flags().StringVar(&propDiffRegex, "regex", "", "Only keys matching this Java regex")
	propDiffCmd.Flags().BoolVar(&propDiffExitCode, "exit-code", false,
		"Exit with 1 when there are differences")
	output.AddFlag(propDiffCmd, &propDiffFormat)
	propDiffCmd.ValidArgsFunction = func(cmd *cobra.Command, args []string, toComplete string) (
		[]string, cobra.ShellCompDirective) {
		if len(args) >= 2 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return utils.ClientNameCompletion(cmd, args, toComplete)
	}

	propCmd.AddCommand(propGetCmd, propListCmd, propSetCmd, propRemoveCmd, propDiffCmd)
	rootCmd.AddCommand(propCmd)
}
