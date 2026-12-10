package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"text/tabwriter"
	"time"

	"github.com/Salvadego/hac/hac"
	"github.com/spf13/cobra"
)

const (
	// followIntervalMin keeps --follow from hammering the server.
	followIntervalMin = 500 * time.Millisecond
	logFilesLimitMax  = 10_000
)

var (
	listOutput  string
	filesLimit  int
	filesOutput string
)

var listCmd = &cobra.Command{
	Use:     "ls [PREFIX]",
	Aliases: []string{"list"},
	Short:   "List configured loggers and their effective level",
	Args:    cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := checkOutput(listOutput); err != nil {
			return err
		}
		client, _, err := connect(cmd, 0)
		if err != nil {
			return err
		}
		prefix := ""
		if len(args) == 1 {
			prefix = args[0]
		}
		loggers, err := client.Log.Loggers(cmd.Context(), prefix)
		if err != nil {
			return err
		}
		if listOutput == "json" {
			return printJSON(loggers)
		}
		writer := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(writer, "LOGGER\tLEVEL\tPARENT")
		for _, logger := range loggers {
			fmt.Fprintf(writer, "%s\t%s\t%s\n", logger.Name, logger.Level, logger.Parent)
		}
		return writer.Flush()
	},
}

var filesCmd = &cobra.Command{
	Use:   "files",
	Short: "List the server's *.log files, newest first",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := checkOutput(filesOutput); err != nil {
			return err
		}
		client, _, err := connect(cmd, 0)
		if err != nil {
			return err
		}
		files, err := client.Log.Files(cmd.Context(), filesLimit)
		if err != nil {
			return err
		}
		if filesOutput == "json" {
			return printJSON(files)
		}
		fmt.Fprintf(os.Stderr, "in %s\n", files.Dir)
		writer := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(writer, "PATH\tSIZE\tMODIFIED")
		for _, file := range files.Files {
			fmt.Fprintf(writer, "%s\t%s\t%s\n", file.Path, humanSize(file.Size),
				shortTime(file.Modified))
		}
		return writer.Flush()
	},
}

var (
	tailLines    int
	tailFollow   bool
	tailGrep     string
	tailInterval time.Duration
	tailColor    string
	tailFile     bool
)

var tailCmd = &cobra.Command{
	Use:   "tail [FILE]",
	Short: "Print recent log events; -f keeps printing new ones",
	Long: `Print the log events of the server, on any installation (CCv2 included).

By default this captures log events in memory on the server: the first call adds
a temporary Log4j2 appender with a bounded buffer, which removes itself after
--ttl without reads (or "hycli log capture stop"). It only sees events logged
after it started; run "hycli log capture start" ahead of time to collect some.
On production-looking clients it asks for --yes before starting.

On a cluster it reads the node that answers each request; the node's host is
shown, and every node keeps its own buffer and position.

--file (or a FILE argument) tails a log file in the server's log directory
instead, which has history but only exists on installations that write log
files (not CCv2). See "hycli log files".`,
	Example: `  hycli log tail -f                              # capture, follow
  hycli log tail -f --level WARN --grep 'Exception'
  hycli log tail -f -o json | jq .message
  hycli log tail --file -n 200                   # newest tomcat/console-*.log
  hycli log tail tomcat/access..2026-12-09.log`,
	Args:              cobra.MaximumNArgs(1),
	ValidArgsFunction: completeLogFiles,
	RunE: func(cmd *cobra.Command, args []string) error {
		if tailFile || len(args) == 1 {
			return runFileTail(cmd, args)
		}
		return runCaptureTail(cmd)
	},
}

// runFileTail tails a log file in the server's log directory.
func runFileTail(cmd *cobra.Command, args []string) error {
	if tailInterval < followIntervalMin {
		return fmt.Errorf("--interval must be at least %s", followIntervalMin)
	}
	var pattern *regexp.Regexp
	if tailGrep != "" {
		compiled, err := regexp.Compile(tailGrep)
		if err != nil {
			return fmt.Errorf("--grep: %w", err)
		}
		pattern = compiled
	}
	color, err := wantColor(tailColor)
	if err != nil {
		return err
	}

	client, _, err := connect(cmd, 0)
	if err != nil {
		return err
	}
	if tailLines < 0 || tailLines > 5000 {
		return fmt.Errorf("--lines must be between 0 and 5000, got %d", tailLines)
	}
	// The server wants at least one line; -n 0 asks for one and prints none.
	request := hac.LogTailRequest{Lines: max(tailLines, 1)}
	if len(args) == 1 {
		request.File = args[0]
	}

	tail, err := client.Log.Tail(cmd.Context(), request)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "==> %s <==\n", tail.File)
	if tailLines > 0 {
		printLines(tail.Lines, pattern, color)
	}
	if !tailFollow {
		return nil
	}

	// Pin the file: without it the default (newest console log) could switch to
	// another file while the offset still belongs to the first one.
	request.File = tail.File
	for {
		if !tail.More {
			select {
			case <-cmd.Context().Done():
				return nil
			case <-time.After(tailInterval):
			}
		}
		offset := tail.Offset
		request.Offset = &offset
		tail, err = client.Log.Tail(cmd.Context(), request)
		if err != nil {
			if cmd.Context().Err() != nil {
				return nil // Ctrl-C while a request was in flight
			}
			return err
		}
		if tail.Reset {
			fmt.Fprintf(os.Stderr, "==> %s was truncated or rotated <==\n", tail.File)
		}
		printLines(tail.Lines, pattern, color)
	}
}

// ansiPattern matches terminal color sequences, which the console log contains.
var ansiPattern = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func printLines(lines []string, pattern *regexp.Regexp, color bool) {
	for _, line := range lines {
		plain := ansiPattern.ReplaceAllString(line, "")
		if pattern != nil && !pattern.MatchString(plain) {
			continue
		}
		if color {
			fmt.Println(line + "\x1b[0m")
		} else {
			fmt.Println(plain)
		}
	}
}

// wantColor resolves --color: auto keeps colors only when stdout is a terminal.
func wantColor(mode string) (bool, error) {
	switch mode {
	case "always":
		return true, nil
	case "never":
		return false, nil
	case "auto":
		info, err := os.Stdout.Stat()
		return err == nil && info.Mode()&os.ModeCharDevice != 0, nil
	default:
		return false, fmt.Errorf("--color must be auto, always or never, got %q", mode)
	}
}

func completeLogFiles(cmd *cobra.Command, args []string, toComplete string) ([]string,
	cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	client, _, err := connect(cmd, 10*time.Second)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	files, err := client.Log.Files(cmd.Context(), 500)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	paths := make([]string, 0, len(files.Files))
	for _, file := range files.Files {
		paths = append(paths, file.Path)
	}
	return paths, cobra.ShellCompDirectiveNoFileComp
}

func checkOutput(format string) error {
	if format != "table" && format != "json" {
		return fmt.Errorf("unknown output format %q (use table or json)", format)
	}
	return nil
}

func printJSON(v any) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(v)
}

func humanSize(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return strconv.FormatInt(bytes, 10) + " B"
	}
	value, suffix := float64(bytes), ""
	for _, s := range []string{"KiB", "MiB", "GiB", "TiB"} {
		value /= unit
		suffix = s
		if value < unit {
			break
		}
	}
	return fmt.Sprintf("%.1f %s", value, suffix)
}

// shortTime turns "2026-12-09T10:00:00.123Z" into "2026-12-09 10:00:00".
func shortTime(iso string) string {
	if len(iso) < 19 {
		return iso
	}
	return iso[:10] + " " + iso[11:19]
}

func init() {
	listCmd.Flags().StringVarP(&listOutput, "output", "o", "table", "table|json")

	filesCmd.Flags().IntVarP(&filesLimit, "limit", "n", 50,
		"Most files shown (max "+strconv.Itoa(logFilesLimitMax)+")")
	filesCmd.Flags().StringVarP(&filesOutput, "output", "o", "table", "table|json")

	tailCmd.Flags().IntVarP(&tailLines, "lines", "n", 100, "Lines/events to show first (0..5000)")
	tailCmd.Flags().BoolVarP(&tailFollow, "follow", "f", false, "Keep printing new lines")
	tailCmd.Flags().StringVarP(&tailGrep, "grep", "g", "", "Only lines matching this Go regex")
	tailCmd.Flags().DurationVar(&tailInterval, "interval", 2*time.Second,
		"Polling interval while following")
	tailCmd.Flags().StringVar(&tailColor, "color", "auto", "auto|always|never")
	tailCmd.Flags().BoolVar(&tailFile, "file", false,
		"Tail a log file instead of capturing (FILE, or the newest tomcat/console-*.log)")
	addCaptureFlags(tailCmd)
	tailCmd.Flags().StringVar(&tailLevel, "level", "",
		"Capture: only events at this level or above (TRACE, DEBUG, INFO, WARN, ERROR, FATAL)")
	tailCmd.Flags().StringVar(&tailLogger, "logger", "", "Capture: only loggers starting with this")
	tailCmd.Flags().StringVarP(&tailOutput, "output", "o", "text", "Capture: text|json (one event per line)")
	tailCmd.Flags().BoolVar(&tailShowOwn, "show-own", false,
		"Capture: keep the audit line HAC logs for each of hycli's own requests")

	rootCmd.AddCommand(listCmd, filesCmd, tailCmd, captureCmd)
}
