package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/Salvadego/hac/hac"
	"github.com/Salvadego/hac/hac/profile"
	"github.com/spf13/cobra"
)

// captureReadMax is the most events one poll asks for; with More set, the
// next poll follows at once.
const captureReadMax = 1000

// captureInitialFilteredMax is how deep the first read looks when a filter is set.
const captureInitialFilteredMax = 5000

var (
	captureTTL    time.Duration
	captureBuffer int
	captureYes    bool

	tailLevel   string
	tailLogger  string
	tailOutput  string
	tailShowOwn bool
)

// levelRank orders Log4j levels; an event passes --level when its rank is at
// least the flag's.
var levelRank = map[string]int{"TRACE": 1, "DEBUG": 2, "INFO": 3, "WARN": 4, "ERROR": 5,
	"FATAL": 6}

func addCaptureFlags(cmd *cobra.Command) {
	cmd.Flags().DurationVar(&captureTTL, "ttl", 15*time.Minute,
		"Capture: remove it after this long without reads (1m..24h), when starting it")
	cmd.Flags().IntVar(&captureBuffer, "buffer", 8*1024*1024,
		"Capture: buffer size in characters (64Ki..64Mi), when starting it")
	cmd.Flags().BoolVarP(&captureYes, "yes", "y", false,
		"Capture: allow starting it on a production-looking client")
}

// guardProduction refuses to start a capture on a production-looking client
// without --yes. An already running capture is fine: reading changes nothing.
func guardProduction(cmd *cobra.Command, client *hac.HACClient, selected *profile.Profile) error {
	if captureYes || !selected.LooksLikeProduction() {
		return nil
	}
	status, err := client.Log.CaptureStatus(cmd.Context())
	if err != nil {
		return err
	}
	if status.Active {
		return nil
	}
	return fmt.Errorf("%s looks like production: capturing adds a temporary Log4j appender to "+
		"the running server (removed after --ttl without reads). Re-run with --yes, or set "+
		"`production: false` for this client in the hycli config", selected.Name)
}

// eventFilter applies --level, --logger and --grep on this side.
type eventFilter struct {
	rank    int
	logger  string
	pattern *regexp.Regexp
}

func newEventFilter() (*eventFilter, error) {
	filter := &eventFilter{logger: tailLogger}
	if tailLevel != "" {
		rank, ok := levelRank[strings.ToUpper(tailLevel)]
		if !ok {
			return nil, fmt.Errorf("--level must be TRACE, DEBUG, INFO, WARN, ERROR or FATAL")
		}
		filter.rank = rank
	}
	if tailGrep != "" {
		pattern, err := regexp.Compile(tailGrep)
		if err != nil {
			return nil, fmt.Errorf("--grep: %w", err)
		}
		filter.pattern = pattern
	}
	return filter, nil
}

func (f *eventFilter) active() bool {
	return f.rank > 0 || f.logger != "" || f.pattern != nil
}

func (f *eventFilter) apply(events []hac.LogEvent) []hac.LogEvent {
	kept := events[:0:0]
	for _, event := range events {
		if f.keep(event) {
			kept = append(kept, event)
		}
	}
	return kept
}

func (f *eventFilter) keep(event hac.LogEvent) bool {
	if f.rank > 0 && levelRank[event.Level] < f.rank {
		return false
	}
	if f.logger != "" && !strings.HasPrefix(event.Logger, f.logger) {
		return false
	}
	if f.pattern != nil && !f.pattern.MatchString(event.Message) &&
		!f.pattern.MatchString(event.Logger) {
		return false
	}
	return true
}

var levelColors = map[string]string{"FATAL": "\x1b[1;31m", "ERROR": "\x1b[31m",
	"WARN": "\x1b[33m", "INFO": "\x1b[32m", "DEBUG": "\x1b[36m", "TRACE": "\x1b[2m"}

// printEvent writes "2026-12-09 21:57:00.985 WARN  [thread] [Logger] message".
func printEvent(event hac.LogEvent, color, asJSON bool) {
	if asJSON {
		line, _ := json.Marshal(event)
		fmt.Println(string(line))
		return
	}
	stamp := strings.Replace(strings.TrimSuffix(event.Time, "Z"), "T", " ", 1)
	logger := event.Logger
	if dot := strings.LastIndexByte(logger, '.'); dot >= 0 {
		logger = logger[dot+1:]
	}
	level := fmt.Sprintf("%-5s", event.Level)
	if color {
		level = levelColors[event.Level] + level + "\x1b[0m"
	}
	fmt.Printf("%s %s [%s] [%s] %s\n", stamp, level, event.Thread, logger, event.Message)
}

func runCaptureTail(cmd *cobra.Command) error {
	if tailInterval < followIntervalMin {
		return fmt.Errorf("--interval must be at least %s", followIntervalMin)
	}
	if tailLines < 0 || tailLines > 5000 {
		return fmt.Errorf("--lines must be between 0 and 5000, got %d", tailLines)
	}
	if tailOutput != "text" && tailOutput != "json" {
		return fmt.Errorf("--output must be text or json, got %q", tailOutput)
	}
	filter, err := newEventFilter()
	if err != nil {
		return err
	}
	color, err := wantColor(tailColor)
	if err != nil {
		return err
	}
	asJSON := tailOutput == "json"

	client, selected, err := connect(cmd, 0)
	if err != nil {
		return err
	}
	if err := guardProduction(cmd, client, selected); err != nil {
		return err
	}

	// With a filter, -n counts matching events: read deeper, filter, keep the last n.
	initial := max(tailLines, 1)
	if filter.active() {
		initial = captureInitialFilteredMax
	}
	request := hac.LogCaptureRequest{Max: initial, TTL: captureTTL,
		BufferChars: captureBuffer, ShowOwn: tailShowOwn}
	capture, err := client.Log.Capture(cmd.Context(), request)
	if err != nil {
		return err
	}
	announceCapture(capture)
	if tailLines > 0 {
		matching := filter.apply(capture.Events)
		printEvents(matching[max(len(matching)-tailLines, 0):], filter, color, asJSON)
	}
	if !tailFollow {
		return nil
	}

	// One position per host: each cluster node has its own buffer.
	cursors := map[string]int64{capture.Host: capture.Next}
	lastHost := capture.Host
	request.Max = captureReadMax
	for {
		if !capture.More {
			select {
			case <-cmd.Context().Done():
				return nil
			case <-time.After(tailInterval):
			}
		}
		request.Cursors = cursors
		capture, err = client.Log.Capture(cmd.Context(), request)
		if err != nil {
			if cmd.Context().Err() != nil {
				return nil // Ctrl-C while a request was in flight
			}
			return err
		}
		if capture.Host != lastHost {
			note("==> now reading node %d (%s); each node has its own capture <==", capture.Node,
				capture.Host)
			lastHost = capture.Host
		}
		if capture.Started {
			note("==> capture restarted on %s (it had expired or Log4j was reconfigured); "+
				"events in between are lost <==", capture.Host)
		}
		if capture.Dropped > 0 {
			note("==> %d event(s) dropped: the buffer filled up between reads; lower --interval "+
				"or restart the capture with a larger --buffer <==", capture.Dropped)
		}
		printEvents(capture.Events, filter, color, asJSON)
		cursors[capture.Host] = capture.Next
	}
}

func announceCapture(capture *hac.LogCapture) {
	if capture.Started {
		note("==> capture started on node %d (%s): showing events from now on; it stops %s "+
			"after the last read, or with `hycli log capture stop` <==", capture.Node, capture.Host,
			time.Duration(capture.TTLSeconds)*time.Second)
		return
	}
	note("==> capture on node %d (%s), running since %s <==", capture.Node, capture.Host,
		capture.StartedAt)
}

func printEvents(events []hac.LogEvent, filter *eventFilter, color, asJSON bool) {
	for _, event := range events {
		if filter.keep(event) {
			printEvent(event, color, asJSON)
		}
	}
}

func note(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
}

var captureCmd = &cobra.Command{
	Use:   "capture",
	Short: "Start, inspect or stop the in-memory log capture on the server",
}

var captureStartCmd = &cobra.Command{
	Use:   "start",
	Short: "Start capturing now, so a later tail has events to show",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		client, selected, err := connect(cmd, 0)
		if err != nil {
			return err
		}
		if err := guardProduction(cmd, client, selected); err != nil {
			return err
		}
		capture, err := client.Log.Capture(cmd.Context(), hac.LogCaptureRequest{Max: 1,
			TTL: captureTTL, BufferChars: captureBuffer})
		if err != nil {
			return err
		}
		announceCapture(capture)
		return nil
	},
}

var captureStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show the capture on the node that answers",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		client, _, err := connect(cmd, 0)
		if err != nil {
			return err
		}
		status, err := client.Log.CaptureStatus(cmd.Context())
		if err != nil {
			return err
		}
		if !status.Active {
			fmt.Printf("no capture on node %d (%s)\n", status.Node, status.Host)
			return nil
		}
		fmt.Printf("capture on node %d (%s): %d events, %s, since %s, last read %s, "+
			"stops %s after the last read\n", status.Node, status.Host, status.Events,
			humanSize(status.Chars), status.StartedAt, status.LastReadAt,
			time.Duration(status.TTLSeconds)*time.Second)
		return nil
	},
}

var captureStopCmd = &cobra.Command{
	Use:   "stop",
	Short: "Remove the capture from the node that answers",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		client, _, err := connect(cmd, 0)
		if err != nil {
			return err
		}
		stopped, err := client.Log.CaptureStop(cmd.Context())
		if err != nil {
			return err
		}
		if stopped {
			fmt.Println("capture stopped")
		} else {
			fmt.Println("no capture was running")
		}
		return nil
	},
}

func init() {
	addCaptureFlags(captureStartCmd)
	captureCmd.AddCommand(captureStartCmd, captureStatusCmd, captureStopCmd)
}
