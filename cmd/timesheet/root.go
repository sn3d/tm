package timesheet

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/fatih/color"
	"github.com/sn3d/tm/internal/app"
	"github.com/sn3d/tm/internal/client"
	"github.com/urfave/cli/v3"
)

// dateOnly is the accepted bare-date form for --since / --until.
const dateOnly = "2006-01-02"

var Cmd = &cli.Command{
	Name:  "timesheet",
	Usage: "Weekly activity log from the journal (task create/start/finish + comments)",
	Description: "Reports create/start/finish milestones and comments in a date window, " +
		"resolved to task subjects. Defaults to the current Mon-Sun week. " +
		"Use --format json for machine consumption.",
	Flags: []cli.Flag{
		&cli.StringFlag{Name: "since", Usage: "Start of the window (RFC3339 or YYYY-MM-DD). Overrides the default week."},
		&cli.StringFlag{Name: "until", Usage: "End of the window, exclusive (RFC3339 or YYYY-MM-DD; a bare date covers the whole day). Overrides the default week."},
		&cli.BoolFlag{Name: "last-week", Usage: "Use the previous Mon-Sun week instead of the current one."},
		&cli.StringFlag{Name: "actor", Usage: "Filter to one actor. Omit for all actors."},
		&cli.StringFlag{Name: "format", Usage: "Output format: text|json.", Value: "text"},
		&cli.BoolFlag{Name: "all", Usage: "Report across every project in the instance."},
	},
	Action: func(ctx context.Context, command *cli.Command) error {
		cfg := ctx.Value(client.CfgKey).(*client.Config)
		all := command.Bool("all")
		var c *client.Client
		var err error
		if all {
			c, err = app.NewInstanceClient(cfg)
		} else {
			c, err = app.NewClient(cfg)
		}
		if err != nil {
			return err
		}

		from, to, err := resolveRange(command, time.Now())
		if err != nil {
			return err
		}

		var entries []client.TimesheetEntry
		if all {
			entries, err = c.TimesheetAll(from, to, command.String("actor"))
		} else {
			entries, err = c.Timesheet(from, to, command.String("actor"))
		}
		if err != nil {
			return err
		}

		switch command.String("format") {
		case "json":
			return renderJSON(from, to, entries)
		case "text", "":
			renderText(entries)
			return nil
		default:
			return fmt.Errorf("--format: unknown value %q (want text|json)", command.String("format"))
		}
	},
}

// resolveRange returns the [from, to) window. --since and --until override
// the default week.
func resolveRange(command *cli.Command, now time.Time) (from, to time.Time, err error) {
	var since, until *time.Time
	if s := command.String("since"); s != "" {
		ts, _, perr := parseBound(s)
		if perr != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("--since: %w", perr)
		}
		since = &ts
	}
	if s := command.String("until"); s != "" {
		ts, bare, perr := parseBound(s)
		if perr != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("--until: %w", perr)
		}
		if bare {
			ts = ts.AddDate(0, 0, 1) // cover the whole named day
		}
		until = &ts
	}
	from, to = client.ResolveTimesheetRange(now, command.Bool("last-week"), since, until)
	return from, to, nil
}

// parseBound parses RFC3339 or a bare YYYY-MM-DD in local time. bare is true
// for the date-only form.
func parseBound(s string) (t time.Time, bare bool, err error) {
	if ts, e := time.Parse(time.RFC3339, s); e == nil {
		return ts, false, nil
	}
	if ts, e := time.ParseInLocation(dateOnly, s, time.Local); e == nil {
		return ts, true, nil
	}
	return time.Time{}, false, fmt.Errorf("%q is not RFC3339 or YYYY-MM-DD", s)
}

func renderText(entries []client.TimesheetEntry) {
	if len(entries) == 0 {
		fmt.Println(color.HiBlackString("No activity in range."))
		return
	}
	dim := color.HiBlackString
	for _, e := range entries {
		ts := e.Timestamp.Local().Format("2006-01-02 15:04:05")
		fmt.Printf("%s  %s  %s  %s  %s\n",
			dim(ts),
			color.YellowString(padRight(string(e.Activity), 10)),
			color.CyanString(padRight(e.TaskID.String(), 16)),
			padRight(truncate(e.TaskSubject, 40), 40),
			detail(e),
		)
	}
}

// detail renders the last column: the end state of a finished entry, or the
// comment text.
func detail(e client.TimesheetEntry) string {
	if e.Detail == "" {
		return ""
	}
	if e.Activity == client.ActivityCommented {
		return color.HiBlackString("“" + truncate(e.Detail, 60) + "”")
	}
	return color.HiBlackString(e.Detail)
}

func renderJSON(from, to time.Time, entries []client.TimesheetEntry) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(map[string]any{
		"from":    from.Format(time.RFC3339),
		"to":      to.Format(time.RFC3339),
		"entries": client.ViewTimesheetEntries(entries),
	})
}

// padRight pads s to n runes. It counts runes, not bytes, so accented text
// aligns. Wide CJK runes still misalign.
func padRight(s string, n int) string {
	w := utf8.RuneCountInString(s)
	if w >= n {
		return s
	}
	return s + strings.Repeat(" ", n-w)
}

// truncate cuts s to at most max runes and adds an ellipsis when it cuts.
func truncate(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	if max <= 1 {
		return string(runes[:max])
	}
	return string(runes[:max-1]) + "…"
}
