package cmd

import (
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"

	"github.com/Max0n-1027/goft/internal/config"
	"github.com/Max0n-1027/goft/internal/console"
	"github.com/Max0n-1027/goft/internal/i18n"
	"github.com/Max0n-1027/goft/internal/schedule"
)

var jobsCmd = &cobra.Command{
	Use:   "jobs [job...]",
	Short: i18n.N("List the jobs in the configuration, or show the settings of the named ones"),
	Long: i18n.N("List the jobs in the configuration: each one's name, direction, whether the\n" +
		"service runs it, how often or when it does, when the next scheduled run is, and\n" +
		"where it moves files from and to.\n\n" +
		"With jobs named, show every setting they run with instead, as it would be\n" +
		"written in the configuration, the defaults included. Passwords are not shown.\n\n" +
		"The configuration is checked first, as the service would check it."),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := loadConfig()
		if err != nil {
			return startupError(err)
		}
		if len(args) == 0 {
			listJobs(cmd.OutOrStdout(), cfg, time.Now())
			return nil
		}
		jobs, err := pick(cfg, args)
		if err != nil {
			return startupError(err)
		}
		return showJobs(cmd.OutOrStdout(), jobs, time.Now())
	},
}

func init() { rootCmd.AddCommand(jobsCmd) }

// listJobs prints one row per job, in the order the configuration gives them,
// with its next run after now.
func listJobs(out io.Writer, cfg *config.Config, now time.Time) {
	var t console.Table
	t.Row(tr.Text(i18n.N("NAME")), tr.Text(i18n.N("DIRECTION")), tr.Text(i18n.N("STATE")),
		tr.Text(i18n.N("SCHEDULE")), tr.Text(i18n.N("NEXT RUN")), tr.Text(i18n.N("FROM -> TO")))
	for _, j := range cfg.Jobs {
		state := tr.Text(i18n.N("enabled"))
		if !j.Enabled {
			state = tr.Text(i18n.N("disabled"))
		}
		from, to := j.Local.Path, j.Remote.Describe()
		if j.Direction == config.DirRecv {
			from, to = to, from
		}
		runs, next := jobRuns(j, now)
		t.Row(j.Name, string(j.Direction), state, runs, next, from+" -> "+to)
	}
	_, _ = t.WriteTo(out)
}

// jobRuns says how often or when the service runs a job, and the time of its
// next run after now. That is "-" for a job that goes by poll_interval, whose
// runs depend on when the service was started, and for one it does not run.
func jobRuns(j *config.Job, now time.Time) (runs, next string) {
	if j.Schedule == "" {
		return j.PollInterval.String(), "-"
	}
	s, err := schedule.Parse(j.Schedule)
	if err != nil || !j.Enabled {
		// The schedule was checked with the rest of the configuration.
		return j.Schedule, "-"
	}
	return s.String(), s.Next(now).Format("2006-01-02 15:04")
}

// showJobs prints the settings of jobs as a jobs list of the configuration, each
// under the file it was read from and the time of its next run after now.
// Settings the file leaves out are marked as defaults.
func showJobs(out io.Writer, jobs []*config.Job, now time.Time) error {
	var t console.Table
	t.Row("jobs:")
	for _, j := range jobs {
		t.Row("  # " + j.SourceFile)
		if _, next := jobRuns(j, now); next != "-" {
			t.Row("  # " + tr.Sprintf("next run: %s", next))
		}
		indent := "  - "
		if err := settingRows(&t, &indent, "", j.Settings()); err != nil {
			return err
		}
	}
	_, err := t.WriteTo(out)
	return err
}

// settingRows adds a row for each of settings, which are in the section whose
// name prefix ends in a dot, or is empty for the job itself. indent goes before
// the next row; the one of a job's first setting begins an item of the list.
func settingRows(t *console.Table, indent *string, prefix string, settings []config.Setting) error {
	for _, s := range settings {
		row := *indent + s.Key + ":"
		*indent = strings.Repeat(" ", len(*indent))
		if s.Section != nil {
			t.Row(row)
			inner := *indent + "  "
			if err := settingRows(t, &inner, prefix+s.Key+".", s.Section); err != nil {
				return err
			}
			continue
		}
		value, err := yamlValue(s.Value)
		if err != nil {
			return err
		}
		note := ""
		switch {
		case prefix+s.Key == "log.level" && flagLogLevel != "":
			note = "# --log-level"
		case s.Default:
			note = "# " + tr.Text(i18n.N("default"))
		}
		t.Row(row+" "+value, note)
	}
	return nil
}

// yamlValue writes the value of a setting as it would stand in the
// configuration, on one line.
func yamlValue(v any) (string, error) {
	var n yaml.Node
	if err := n.Encode(v); err != nil {
		return "", err
	}
	switch s, _ := v.(string); {
	case n.Kind == yaml.SequenceNode:
		n.Style = yaml.FlowStyle
	case strings.Contains(s, "\n"):
		n.Style = yaml.DoubleQuotedStyle
	}
	b, err := yaml.Marshal(&n)
	return strings.TrimSuffix(string(b), "\n"), err
}
