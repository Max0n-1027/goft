package cmd

import (
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/Max0n-1027/goft/internal/config"
	"github.com/Max0n-1027/goft/internal/console"
	"github.com/Max0n-1027/goft/internal/i18n"
	"github.com/Max0n-1027/goft/internal/schedule"
)

var jobsCmd = &cobra.Command{
	Use:   "jobs",
	Short: i18n.N("List the jobs in the configuration"),
	Long: i18n.N("List the jobs in the configuration: each one's name, direction, whether the\n" +
		"service runs it, how often or when it does, when the next scheduled run is, and\n" +
		"where it moves files from and to. The configuration is checked first, as the\n" +
		"service would check it."),
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		cfg, err := loadConfig()
		if err != nil {
			return startupError(err)
		}
		listJobs(cmd.OutOrStdout(), cfg, time.Now())
		return nil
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
