package cmd

import (
	"HyCLI/internal/output"
	"fmt"
	"strings"

	"github.com/Salvadego/hac/hac"
	"github.com/spf13/cobra"
)

var typeCmd = &cobra.Command{
	Use:   "type",
	Short: "Inspect the type system of the running platform",
}

var (
	typeListRegex  string
	typeListLimit  int
	typeListFormat output.Format
)

var typeListCmd = &cobra.Command{
	Use:     "ls [PREFIX]",
	Aliases: []string{"list"},
	Short:   "List types by code prefix (case-insensitive) or regex",
	Args:    cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := typeListFormat.Validate(); err != nil {
			return err
		}
		client, _, err := connect(cmd, 0)
		if err != nil {
			return err
		}
		query := hac.TypeQuery{Regex: typeListRegex, Limit: typeListLimit}
		if len(args) == 1 {
			query.Prefix = args[0]
		}
		list, err := client.TypeSystem.List(cmd.Context(), query)
		if err != nil {
			return err
		}
		if list.Truncated {
			output.Note("showing the first %d types; narrow the search or raise --limit",
				len(list.Types))
		}
		if typeListFormat == output.JSON {
			return output.PrintJSON(list.Types)
		}
		rows := make([][]string, 0, len(list.Types))
		for _, t := range list.Types {
			rows = append(rows, []string{t.Code, t.Kind, t.Supertype, yesNo(t.Abstract)})
		}
		return output.PrintTable([]string{"CODE", "KIND", "SUPERTYPE", "ABSTRACT"}, rows)
	},
}

var (
	typeShowAttribute string
	typeShowFormat    output.Format
)

var typeShowCmd = &cobra.Command{
	Use:   "show TYPE",
	Short: "Show a type's hierarchy, deployment and attributes",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := typeShowFormat.Validate(); err != nil {
			return err
		}
		client, _, err := connect(cmd, 0)
		if err != nil {
			return err
		}
		info, err := client.TypeSystem.Get(cmd.Context(), args[0])
		if err != nil {
			return err
		}
		info.Attributes = filterAttributes(info.Attributes, typeShowAttribute)
		if typeShowFormat == output.JSON {
			return output.PrintJSON(info)
		}
		printTypeHeader(info)
		rows := make([][]string, 0, len(info.Attributes))
		for _, a := range info.Attributes {
			typeName := a.Type
			if a.ElementType != "" {
				typeName += " (of " + a.ElementType + ")"
			}
			rows = append(rows, []string{a.Qualifier, typeName, a.DeclaredIn, a.Persistence,
				a.Column, attributeFlags(a)})
		}
		fmt.Println()
		return output.PrintTable([]string{"QUALIFIER", "TYPE", "DECLARED IN", "PERSISTENCE",
			"COLUMN", "FLAGS"}, rows)
	},
}

func printTypeHeader(info *hac.TypeInfo) {
	fields := [][]string{
		{"Code", info.Code},
		{"Kind", info.Kind},
		{"Supertype", info.Supertype},
		{"Abstract", yesNo(info.Abstract)},
		{"Table", info.Table},
		{"Jalo class", info.JaloClass},
		{"Subtypes", strings.Join(info.Subtypes, ", ")},
	}
	if len(info.Values) > 0 {
		fields = append(fields, []string{"Values", strings.Join(info.Values, ", ")})
	}
	for _, field := range fields {
		if field[1] != "" {
			fmt.Printf("%-11s %s\n", field[0]+":", field[1])
		}
	}
}

// filterAttributes keeps attributes whose qualifier contains filter, ignoring case.
func filterAttributes(attributes []hac.TypeAttribute, filter string) []hac.TypeAttribute {
	if filter == "" {
		return attributes
	}
	filter = strings.ToLower(filter)
	kept := attributes[:0:0]
	for _, a := range attributes {
		if strings.Contains(strings.ToLower(a.Qualifier), filter) {
			kept = append(kept, a)
		}
	}
	return kept
}

// attributeFlags lists what is notable about an attribute: the defaults
// (optional, readable, writable, not unique...) are left out.
func attributeFlags(a hac.TypeAttribute) string {
	var flags []string
	if a.Unique {
		flags = append(flags, "unique")
	}
	if !a.Optional {
		flags = append(flags, "mandatory")
	}
	if a.Localized {
		flags = append(flags, "localized")
	}
	if a.Initial {
		flags = append(flags, "initial")
	}
	if a.PartOf {
		flags = append(flags, "partOf")
	}
	if !a.Writable {
		flags = append(flags, "read-only")
	}
	if !a.Readable {
		flags = append(flags, "not-readable")
	}
	return strings.Join(flags, ",")
}

func yesNo(value bool) string {
	if value {
		return "yes"
	}
	return "no"
}

// completeTypes asks the server for type codes starting with toComplete.
func completeTypes(cmd *cobra.Command, args []string, toComplete string) ([]string,
	cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	client := completionClient(cmd)
	if client == nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	list, err := client.TypeSystem.List(cmd.Context(), hac.TypeQuery{Prefix: toComplete,
		Limit: 200})
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	codes := make([]string, 0, len(list.Types))
	for _, t := range list.Types {
		codes = append(codes, t.Code)
	}
	return codes, cobra.ShellCompDirectiveNoFileComp
}

func init() {
	typeListCmd.Flags().StringVar(&typeListRegex, "regex", "", "Java regex the whole code must match")
	typeListCmd.Flags().IntVarP(&typeListLimit, "limit", "n", 200, "Most types shown (max 10000)")
	output.AddFlag(typeListCmd, &typeListFormat)

	typeShowCmd.Flags().StringVarP(&typeShowAttribute, "attr", "a", "",
		"Only attributes whose qualifier contains this text")
	output.AddFlag(typeShowCmd, &typeShowFormat)
	typeShowCmd.ValidArgsFunction = completeTypes

	typeCmd.AddCommand(typeListCmd, typeShowCmd)
	rootCmd.AddCommand(typeCmd)
}
