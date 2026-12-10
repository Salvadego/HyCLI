package cmd

import (
	"HyCLI/internal/hacconn"
	"HyCLI/internal/output"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Salvadego/hac/hac"
	"github.com/spf13/cobra"
)

var templateCmd = &cobra.Command{
	Use:   "template",
	Short: "Run the Groovy templates bundled with hycli (or your own)",
	Long: `Templates are Groovy scripts that take parameters and return JSON.

hycli bundles the ones its commands use. Put a NAME.groovy file in
~/.local/share/hycli/templates to add a template or to override a bundled one.
A template reads its parameters from the "params" map and returns a JSON string.`,
}

// templateService lists and reads templates without a server connection.
func templateService() (*hac.TemplateService, error) {
	file, err := hacconn.LoadProfiles()
	if err != nil {
		return nil, err
	}
	dir := ""
	if selected, err := file.Profile(selectedClient); err == nil {
		dir = selected.TemplateDir()
	}
	return hac.NewTemplateService(nil, dir), nil
}

var templateListFormat output.Format

var templateListCmd = &cobra.Command{
	Use:     "ls",
	Aliases: []string{"list"},
	Short:   "List templates with their description",
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := templateListFormat.Validate(); err != nil {
			return err
		}
		service, err := templateService()
		if err != nil {
			return err
		}
		names, err := service.List()
		if err != nil {
			return err
		}
		descriptions := make(map[string]string, len(names))
		rows := make([][]string, 0, len(names))
		for _, name := range names {
			source, err := service.Source(name)
			if err != nil {
				return err
			}
			descriptions[name] = templateDescription(name, source)
			rows = append(rows, []string{name, descriptions[name]})
		}
		if templateListFormat == output.JSON {
			return output.PrintJSON(descriptions)
		}
		return output.PrintTable([]string{"NAME", "DESCRIPTION"}, rows)
	},
}

// templateDescription reads "// name: description" from a template's first line.
func templateDescription(name, source string) string {
	first, _, _ := strings.Cut(source, "\n")
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(first, "//"), " "+name+":"))
}

var templateShowCmd = &cobra.Command{
	Use:   "show NAME",
	Short: "Print a template's source (copy it to the templates dir to customise it)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		service, err := templateService()
		if err != nil {
			return err
		}
		source, err := service.Source(args[0])
		if err != nil {
			return err
		}
		fmt.Print(source)
		return nil
	},
}

var (
	templateRunStrings []string
	templateRunJSON    []string
	templateRunParams  string
	templateRunCommit  bool
	templateRunRaw     bool
)

var templateRunCmd = &cobra.Command{
	Use:   "run NAME",
	Short: "Run a template with parameters",
	Example: `  hycli template run config_get -j limit=20 -p prefix=mail.
  hycli template run type_info -p code=Product
  hycli template run cronjobs --params '{"status":"RUNNING","limit":10}'`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		params, err := templateParams(templateRunParams, templateRunStrings, templateRunJSON)
		if err != nil {
			return err
		}
		client, _, err := connect(cmd, 0)
		if err != nil {
			return err
		}
		resp, err := client.Templates.Run(cmd.Context(), hac.TemplateRun{Name: args[0],
			Params: params, Commit: templateRunCommit}, nil)
		if resp != nil && resp.Output != "" {
			fmt.Fprint(cmd.ErrOrStderr(), resp.Output)
		}
		if err != nil {
			return err
		}
		return printTemplateResult(resp.Result, templateRunRaw)
	},
}

// templateParams merges --params (a JSON object), -p key=string and -j key=json.
func templateParams(object string, strs, jsons []string) (map[string]any, error) {
	params := map[string]any{}
	if object != "" {
		if err := json.Unmarshal([]byte(object), &params); err != nil {
			return nil, fmt.Errorf("--params must be a JSON object: %w", err)
		}
	}
	for _, pair := range strs {
		key, value, ok := strings.Cut(pair, "=")
		if !ok || key == "" {
			return nil, fmt.Errorf("-p needs key=value, got %q", pair)
		}
		params[key] = value
	}
	for _, pair := range jsons {
		key, value, ok := strings.Cut(pair, "=")
		if !ok || key == "" {
			return nil, fmt.Errorf("-j needs key=json, got %q", pair)
		}
		var decoded any
		if err := json.Unmarshal([]byte(value), &decoded); err != nil {
			return nil, fmt.Errorf("-j %s: not JSON (%w); use -p for a plain string", key, err)
		}
		params[key] = decoded
	}
	return params, nil
}

// printTemplateResult pretty-prints a JSON result, or prints it as is.
func printTemplateResult(result string, raw bool) error {
	var decoded any
	if raw || json.Unmarshal([]byte(result), &decoded) != nil {
		fmt.Println(result)
		return nil
	}
	return output.PrintJSON(decoded)
}

func completeTemplates(cmd *cobra.Command, args []string, toComplete string) ([]string,
	cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	service, err := templateService()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	names, err := service.List()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return filterPrefix(names, toComplete), cobra.ShellCompDirectiveNoFileComp
}

func init() {
	output.AddFlag(templateListCmd, &templateListFormat)

	templateRunCmd.Flags().StringArrayVarP(&templateRunStrings, "param", "p", nil,
		"String parameter key=value (repeatable)")
	templateRunCmd.Flags().StringArrayVarP(&templateRunJSON, "json", "j", nil,
		"JSON parameter key=json, e.g. limit=10 or keys='[\"a\",\"b\"]' (repeatable)")
	templateRunCmd.Flags().StringVar(&templateRunParams, "params", "",
		"All parameters as one JSON object")
	templateRunCmd.Flags().BoolVar(&templateRunCommit, "commit", false,
		"Commit the changes the template makes (default: rolled back)")
	templateRunCmd.Flags().BoolVar(&templateRunRaw, "raw", false, "Print the result as returned")

	for _, c := range []*cobra.Command{templateShowCmd, templateRunCmd} {
		c.ValidArgsFunction = completeTemplates
	}
	templateCmd.AddCommand(templateListCmd, templateShowCmd, templateRunCmd)
	rootCmd.AddCommand(templateCmd)
}
