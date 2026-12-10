package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"text/tabwriter"
	"time"

	"hycli-impex/internal"
	"hycli-impex/utils"

	"github.com/Salvadego/hac/hac"
	"github.com/spf13/cobra"
)

// importFlags are the HAC import form options plus batch behaviour.
type importFlags struct {
	files               []string
	output              string
	validation          string
	threadCount         int
	encoding            string
	legacyMode          bool
	enableCodeExecution bool
	distributedMode     bool
	sldEnabled          bool
	dryRun              bool
	continueOnError     bool
	recursive           bool
	timeout             time.Duration
}

var importOptions importFlags

var importCmd = &cobra.Command{
	Use:   "import [FILE|DIR|GLOB]...",
	Short: "Import impex files, a folder of them, or a zip",
	Long: `Import one or more impex files in order, with a single login.

Directories import their *.impex, *.csv and *.zip files sorted by name; globs are
sorted too. The batch stops at the first failure unless --continue-on-error is
given. --dry-run validates each file instead of importing it.`,
	Example: `  hycli impex import -f data.impex
  hycli impex import resources/impex/          # every file, sorted by name
  hycli impex import 'essentialdata/*.impex' --dry-run
  hycli impex import a.impex b.impex --continue-on-error -o json`,
	RunE: runImport,
}

var validateCmd = &cobra.Command{
	Use:   "validate [FILE|DIR|GLOB]...",
	Short: "Validate impex files without importing them (same as import --dry-run)",
	Example: `  hycli impex validate data.impex
  hycli impex validate resources/impex/ --continue-on-error`,
	RunE: func(cmd *cobra.Command, args []string) error {
		importOptions.dryRun = true
		return runImport(cmd, args)
	},
}

// fileResult is one row of the batch summary.
type fileResult struct {
	File     string  `json:"file"`
	Status   string  `json:"status"`
	Seconds  float64 `json:"seconds"`
	Message  string  `json:"message"`
	Details  string  `json:"details,omitempty"`
	Imported bool    `json:"imported"`
}

const (
	statusOK      = "ok"
	statusFailed  = "failed"
	statusSkipped = "skipped"
)

func runImport(cmd *cobra.Command, args []string) error {
	options := importOptions
	if err := options.validate(); err != nil {
		return err
	}

	paths := append(append([]string{}, options.files...), args...)
	if len(paths) == 0 {
		return fmt.Errorf("give at least one file, directory or glob (or -f FILE)")
	}
	files, err := collectFiles(paths, options.recursive)
	if err != nil {
		return err
	}

	client, selected, err := connect(cmd, options.timeout)
	if err != nil {
		return err
	}
	verb := "Importing"
	if options.dryRun {
		verb = "Validating"
	}
	fmt.Fprintf(os.Stderr, "%s %d file(s) on %s\n", verb, len(files), selected.Name)

	results := make([]fileResult, 0, len(files))
	stopped := false
	for index, file := range files {
		if stopped {
			results = append(results, fileResult{File: file, Status: statusSkipped})
			continue
		}

		fmt.Fprintf(os.Stderr, "[%d/%d] %s ... ", index+1, len(files), file)
		result := options.runFile(cmd, client, file)
		fmt.Fprintf(os.Stderr, "%s (%.1fs)\n", result.Status, result.Seconds)
		if result.Status == statusFailed {
			fmt.Fprintf(os.Stderr, "      %s\n", result.Message)
			if !options.continueOnError {
				stopped = true
			}
		}
		results = append(results, result)
	}

	if err := printSummary(results, internal.OutputFormat(options.output)); err != nil {
		return err
	}
	return batchError(results)
}

func (o *importFlags) validate() error {
	if o.validation != "strict" && o.validation != "relaxed" {
		return fmt.Errorf("--validation must be strict or relaxed, not %q", o.validation)
	}
	if o.threadCount < 1 {
		return fmt.Errorf("--max-threads must be at least 1")
	}
	if o.output != string(internal.OutputTable) && o.output != string(internal.OutputJSON) {
		return fmt.Errorf("--output must be table or json")
	}
	return nil
}

func (o *importFlags) validationEnum() hac.ImportValidationEnum {
	if o.validation == "relaxed" {
		return hac.ImportRelaxed
	}
	return hac.ImportStrict
}

// runFile imports (or validates) one file and never returns an error: failures
// are part of the result, so the batch can report them and decide what to do.
func (o *importFlags) runFile(cmd *cobra.Command, client *hac.HACClient, file string) fileResult {
	started := time.Now()
	result := fileResult{File: file}

	outcome, err := o.send(cmd, client, file)
	result.Seconds = time.Since(started).Seconds()

	if err == nil {
		err = outcome.Err()
	}
	if err == nil {
		result.Status = statusOK
		result.Message = outcome.Message
		result.Imported = !o.dryRun
		return result
	}

	result.Status = statusFailed
	result.Message = err.Error()
	var impexError *hac.ImpexError
	if errors.As(err, &impexError) {
		result.Message = impexError.Message
		result.Details = impexError.Details
	}
	return result
}

func (o *importFlags) send(cmd *cobra.Command, client *hac.HACClient, file string) (
	*hac.ImpexResult, error) {
	data, err := readImpexFile(file)
	if err != nil {
		return nil, err
	}

	if isZipFile(data) {
		if o.dryRun {
			return nil, fmt.Errorf("HAC cannot validate a zip; unzip it to use --dry-run")
		}
		return client.Impex.UploadZipResult(cmd.Context(), hac.UploadFileRequest{
			Encoding:            o.encoding,
			Validation:          string(o.validationEnum()),
			MaxThreads:          strconv.Itoa(o.threadCount),
			LegacyMode:          strconv.FormatBool(o.legacyMode),
			EnableCodeExecution: strconv.FormatBool(o.enableCodeExecution),
		}, file, data)
	}

	request := hac.ImpexImportRequest{
		ScriptContent:       string(data),
		ValidationEnum:      o.validationEnum(),
		MaxThreads:          o.threadCount,
		Encoding:            o.encoding,
		LegacyMode:          o.legacyMode,
		EnableCodeExecution: o.enableCodeExecution,
		DistributedMode:     o.distributedMode,
		SldEnabled:          o.sldEnabled,
	}
	if o.dryRun {
		return client.Impex.Validate(cmd.Context(), request)
	}
	return client.Impex.ImportResult(cmd.Context(), request)
}

func printSummary(results []fileResult, format internal.OutputFormat) error {
	if format == internal.OutputJSON {
		encoded, err := json.MarshalIndent(results, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(encoded))
		return nil
	}

	writer := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(writer, "FILE\tSTATUS\tSECONDS\tMESSAGE")
	for _, result := range results {
		fmt.Fprintf(writer, "%s\t%s\t%.1f\t%s\n", result.File, result.Status, result.Seconds,
			result.Message)
	}
	if err := writer.Flush(); err != nil {
		return err
	}
	for _, result := range results {
		if result.Details != "" {
			fmt.Printf("\n--- %s: lines HAC could not import\n%s\n", result.File, result.Details)
		}
	}
	return nil
}

// batchError makes the command exit non-zero when any file failed or was skipped.
func batchError(results []fileResult) error {
	failedCount := 0
	skippedCount := 0
	for _, result := range results {
		switch result.Status {
		case statusFailed:
			failedCount++
		case statusSkipped:
			skippedCount++
		}
	}
	if failedCount == 0 {
		return nil
	}
	return fmt.Errorf("%d of %d file(s) failed, %d skipped", failedCount, len(results),
		skippedCount)
}

var (
	exportFile string
	exportOut  string
)

var exportCmd = &cobra.Command{
	Use:   "export",
	Short: "Export Impex",
	RunE: func(cmd *cobra.Command, args []string) error {
		if exportFile == "" {
			return fmt.Errorf("--file is required")
		}

		data, err := os.ReadFile(exportFile)
		if err != nil {
			return err
		}

		c, _, err := connect(cmd, 0)
		if err != nil {
			return err
		}

		result, downloadURL, err := c.Impex.Export(cmd.Context(), hac.ImpexExportRequest{
			ScriptContent: string(data),
		})
		if err != nil {
			return err
		}
		fmt.Printf("Export result: %s\n", result)

		if downloadURL == "" {
			return fmt.Errorf("HAC generated no export zip")
		}
		fmt.Println("Download URL:", downloadURL)

		zipBytes, err := c.Impex.DownloadExportZip(downloadURL)
		if err != nil {
			return err
		}
		if err := os.WriteFile(exportOut, zipBytes, 0o644); err != nil {
			return err
		}
		fmt.Println("Export ZIP saved as", exportOut)
		return nil
	},
}

func init() {
	rootCmd.AddCommand(importCmd, validateCmd, exportCmd)

	addImportFlags(importCmd, true)
	addImportFlags(validateCmd, false)

	exportCmd.Flags().StringVarP(&exportFile, "file", "f", "", "File containing Impex export script")
	exportCmd.Flags().StringVarP(&exportOut, "output", "o", "export.zip", "Export ZIP file")
}

// addImportFlags registers the import options on cmd; import and validate share
// them (and the variables behind them, as only one command runs per process).
func addImportFlags(cmd *cobra.Command, withDryRun bool) {
	flags := cmd.Flags()
	flags.StringArrayVarP(&importOptions.files, "file", "f", nil,
		"Impex or zip file (repeatable; positional arguments work too)")
	flags.StringVarP(&importOptions.output, "output", "o", "table", "Summary format: table|json")
	flags.StringVar(&importOptions.validation, "validation", "strict", "strict|relaxed")
	flags.IntVar(&importOptions.threadCount, "max-threads", 8, "Import worker threads")
	flags.StringVar(&importOptions.encoding, "encoding", "UTF-8", "File encoding")
	flags.BoolVar(&importOptions.legacyMode, "legacy-mode", false, "Use the legacy (jalo) importer")
	flags.BoolVar(&importOptions.enableCodeExecution, "enable-code-execution", false,
		"Allow beanshell/groovy in the impex")
	flags.BoolVar(&importOptions.distributedMode, "distributed", false, "Distributed impex")
	flags.BoolVar(&importOptions.sldEnabled, "sld", false, "Direct persistence (SLD)")
	if withDryRun {
		flags.BoolVar(&importOptions.dryRun, "dry-run", false, "Validate instead of importing")
	}
	flags.BoolVar(&importOptions.continueOnError, "continue-on-error", false,
		"Keep importing after a file fails")
	flags.BoolVarP(&importOptions.recursive, "recursive", "r", false,
		"Include sub-directories of directory arguments")
	flags.DurationVar(&importOptions.timeout, "timeout", 2*time.Hour,
		"Per-file request timeout")
	cmd.RegisterFlagCompletionFunc("output", utils.CompleteOutputFormat)
	cmd.RegisterFlagCompletionFunc("validation", func(*cobra.Command, []string, string) (
		[]string, cobra.ShellCompDirective) {
		return []string{"strict", "relaxed"}, cobra.ShellCompDirectiveNoFileComp
	})
}
