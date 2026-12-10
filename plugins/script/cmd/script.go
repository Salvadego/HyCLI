package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"hycli-script/internal"
	"hycli-script/utils"

	"github.com/Salvadego/hac/hac"
	"github.com/spf13/cobra"
)

var (
	scriptFile         string
	scriptOut          string
	scriptType         string
	scriptShouldCommit bool
	scriptArgs         []string
)

func escapeForGroovyDoubleQuotedString(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '$':
			b.WriteString(`\$`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// argsParamKey carries the positional arguments inside the params payload.
const argsParamKey = "__hycli_args"

var positionalPattern = regexp.MustCompile(`\$(\d+)`)

// splitScriptArgs separates -P key=value pairs from positional values.
func splitScriptArgs(raw []string) (map[string]string, []string) {
	named := map[string]string{}
	positional := make([]string, 0, len(raw))
	for _, arg := range raw {
		key, value, isNamed := strings.Cut(arg, "=")
		if isNamed {
			named[key] = value
		} else {
			positional = append(positional, arg)
		}
	}
	return named, positional
}

// substitutePositional replaces $1..$N in one pass: $10 is never read as $1
// followed by 0, and a substituted value is never substituted again. Values are
// escaped for Groovy double-quoted strings, where the placeholders usually sit.
// Placeholders without a matching argument are left as they are.
func substitutePositional(script string, positional []string) string {
	return positionalPattern.ReplaceAllStringFunc(script, func(placeholder string) string {
		index, err := strconv.Atoi(placeholder[1:])
		if err != nil {
			return placeholder
		}
		if index < 1 {
			return placeholder
		}
		if index > len(positional) {
			return placeholder
		}
		return escapeForGroovyDoubleQuotedString(positional[index-1])
	})
}

var scriptCmd = &cobra.Command{
	Use:   "run [SCRIPT]",
	Short: "Execute a script",
	Args:  cobra.ArbitraryArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		var scriptContent string
		if templateName != "" {
			if scriptDir == "" {
				return fmt.Errorf("Script dir couldn't be found.")
			}

			templateFile := fmt.Sprintf("%s/%s", scriptDir, templateName)
			b, err := os.ReadFile(templateFile)
			if err != nil {
				return err
			}
			scriptContent = string(b)
		} else if scriptFile != "" {
			b, err := os.ReadFile(scriptFile)
			if err != nil {
				return err
			}
			scriptContent = string(b)
		} else {
			scriptContent = strings.Join(args, "\n")
			if scriptContent == "" {
				return fmt.Errorf("no script provided")
			}
		}

		if scriptType == "" {
			scriptType = "groovy"
		}
		named, positional := splitScriptArgs(scriptArgs)
		scriptContent = substitutePositional(scriptContent, positional)
		rendered, err := renderScript(scriptType, scriptContent, named, positional)
		if err != nil {
			return err
		}

		c, _, err := connect(cmd, 5*time.Minute)
		if err != nil {
			return err
		}

		resp, err := c.Groovy.Execute(cmd.Context(), hac.GroovyRequest{
			Script:     rendered,
			Commit:     scriptShouldCommit,
			ScriptType: hac.ScriptType(scriptType),
		})
		if err != nil {
			return err
		}

		printOutput(resp, internal.OutputFormat(scriptOut))
		return resp.Err()
	},
}

// bindingPrefix publishes params and args as script binding variables, not
// locals: scripts written for HAC by hand check them with
// binding.hasVariable('params'), which can't see a local `def`.
const bindingPrefix = "binding.setVariable('params', params); " +
	"args = params.remove('" + argsParamKey + "') ?: []\n"

// renderScript adds the params header to Groovy scripts. Other languages get
// the script as is: they have only $1-style substitution, so named params
// (key=value) are refused rather than silently dropped.
func renderScript(scriptType, script string, named map[string]string,
	positional []string) (string, error) {
	if scriptType != "groovy" {
		if len(named) > 0 {
			return "", fmt.Errorf("named parameters (-P key=value) only work with groovy; "+
				"use $1, $2 in a %s script", scriptType)
		}
		return script, nil
	}
	// params and args reach the script through Base64-encoded JSON, so their
	// values arrive exactly as given, whatever quotes or $ they contain.
	payload := map[string]any{argsParamKey: positional}
	for key, value := range named {
		payload[key] = value
	}
	return hac.RenderScript(bindingPrefix+script, payload)
}

func printOutput(resp *hac.GroovyResponse, format internal.OutputFormat) {
	switch format {
	case internal.OutputTable:
		if resp.Output != "" {
			fmt.Println(resp.Output)
		}
		if resp.Result != "" {
			fmt.Println(resp.Result)
		}
		// The first stacktrace line becomes the returned error; only the rest
		// is printed here, on stderr, so stdout carries just the script's output.
		_, rest, _ := strings.Cut(strings.TrimSpace(resp.Stacktrace), "\n")
		if rest = strings.TrimSpace(rest); rest != "" {
			fmt.Fprintln(os.Stderr, rest)
		}
	case internal.OutputJSON:
		b, err := json.MarshalIndent(resp, "", "  ")
		if err != nil {
			fmt.Println(err)
			return
		}
		fmt.Println(string(b))
	}
}

func init() {
	rootCmd.AddCommand(scriptCmd)
	scriptCmd.Flags().StringVarP(&scriptFile, "file", "f", "", "File containing the script")
	scriptCmd.Flags().StringVarP(&scriptType, "type", "t", "", "Script type: groovy|javascript|beanshell")
	scriptCmd.Flags().StringVarP(&scriptOut, "output", "o", "table", "table|json")
	scriptCmd.Flags().StringArrayVarP(&scriptArgs, "param", "P", nil, "Script parameters (use multiple -P flags)")
	scriptCmd.Flags().StringVarP(&templateName, "template", "T", "", "Script template")
	scriptCmd.Flags().BoolVarP(&scriptShouldCommit, "commit", "c", false, "Should commit changes")

	scriptCmd.RegisterFlagCompletionFunc("output", utils.CompleteOutputFormat)
	scriptCmd.RegisterFlagCompletionFunc("template", utils.CompleteTemplateName)
	scriptCmd.RegisterFlagCompletionFunc("type", utils.CompleteScriptType)
}
