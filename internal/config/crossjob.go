package config

import (
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Max0n-1027/goft/internal/i18n"
)

// validateAcrossJobs checks the jobs against each other.
//
// Each check is about something one process running all of them would get
// wrong, and none of them can be seen by looking at a job on its own:
//
//   - two jobs with the same name, which the command line, the log and the
//     job's lock could not tell apart;
//   - two jobs reading the same place where one of them deletes or moves what
//     it sends, so the other misses files or sends them half gone;
//   - two jobs writing to the same place where one of them deletes what its
//     own source does not have, which is everything the other one writes, and
//     the same for a directory another job moves its sent files to;
//   - jobs that pass files round in a loop, each one's destination another's
//     source until the files come back to where they started;
//   - a log file that a job would delete or move along with everything else
//     where it is kept;
//   - one log file written with two different rotation settings, which would
//     have two writers rotating it under each other.
//
// Only enabled jobs are checked for all but the first and the last two: a job
// the service does not run cannot race the ones it does. A job passing files on to another
// — recv into a staging directory that a send job takes from — is a relay, not
// a loop, and is left alone.
func validateAcrossJobs(c *Config, add addFunc) {
	seen := map[string]*Job{}
	for _, j := range c.Jobs {
		if strings.TrimSpace(j.Name) == "" {
			continue
		}
		folded := strings.ToLower(j.Name)
		if first, ok := seen[folded]; ok {
			add(i18n.Errorf("job %q in %s has the same name as job %q in %s (names that differ only in case count as the same)",
				j.Name, j.SourceFile, first.Name, first.SourceFile))
			continue
		}
		seen[folded] = j
	}

	enabled := c.Enabled()
	for i, a := range enabled {
		for _, b := range enabled[i+1:] {
			if (a.PostAction.ConsumesSource() || b.PostAction.ConsumesSource()) && source(a).overlaps(source(b)) {
				add(i18n.Errorf("jobs %q and %q both take files from %s, and one of them deletes or moves what it sends, so the other would miss files or send them half gone",
					a.Name, b.Name, source(a)))
			}
			if (a.DeleteExtraneous || b.DeleteExtraneous) && destination(a).overlaps(destination(b)) {
				add(i18n.Errorf("jobs %q and %q both write to %s, and one of them deletes what its own source does not have there, which includes everything the other one writes",
					a.Name, b.Name, destination(a)))
			}
		}
	}
	validateArchives(enabled, add)

	for _, loop := range loops(enabled) {
		add(i18n.Errorf("jobs pass files round in a loop: %s", strings.Join(loop, " -> ")))
	}

	validateLogsKept(c, add)
	validateSharedLogs(c, add)
}

// validateArchives checks that no job deletes what another has put away: a
// directory post_action: move fills holds nothing that a job keeping it a copy
// of something else would find at its own source.
func validateArchives(enabled []*Job, add addFunc) {
	for _, a := range enabled {
		if a.PostAction != PostMove || a.MoveTo == "" {
			continue
		}
		for _, b := range enabled {
			dir, ok := b.clears()
			if !ok || !b.DeleteExtraneous {
				continue
			}
			if above, _ := isInside(a.MoveTo, dir); above || b.goesInto(dir, a.MoveTo) {
				add(i18n.Errorf("job %q moves what it has sent to %s, where job %q deletes everything its own source does not have",
					a.Name, a.MoveTo, b.Name))
			}
		}
	}
}

// validateLogsKept checks that no job deletes or moves a log goft writes.
//
// A log kept in a directory a job sends from or receives into is an ordinary
// thing to have, and the job's own patterns usually leave it alone. When they do
// not, delete_extraneous takes the log for a file the source does not have, and
// on Linux goft goes on writing to a file nobody will ever see.
//
// The files a log has been rotated into count for delete_extraneous, which
// destroys them, and not for a job that sends its files away, which may be just
// what it is for. The file being written counts for both.
func validateLogsKept(c *Config, add addFunc) {
	now := time.Now()
	check := func(j *Job, l Log) {
		dir, ok := j.clears()
		if !ok || l.Path == "" {
			return
		}
		files := []string{l.File(now)}
		if j.DeleteExtraneous {
			files = append(files, l.backup(now))
		}
		for _, file := range files {
			if j.selects(dir, file) {
				add(i18n.Errorf("log file %s is among the files job %q deletes or moves from %s: keep the log somewhere else, or leave it out with exclude (one of its names is %s)",
					l.Path, j.Name, dir, filepath.Base(file)))
				return
			}
		}
	}
	for _, j := range c.Jobs {
		check(j, j.Log)
		if !j.Enabled {
			// It is only ever run on its own, which leaves its own log to lose.
			continue
		}
		check(j, c.Service.Log)
		for _, other := range c.Jobs {
			if other != j {
				check(j, other.Log)
			}
		}
	}
}

// clears is the directory on this machine that j takes files out of: the one
// it deletes from to keep it a copy, or the one whose files it deletes or moves
// once they are sent. A job that takes files from a server, or from nowhere, has
// none.
func (j *Job) clears() (string, bool) {
	var at location
	switch {
	case j.DeleteExtraneous:
		at = destination(j)
	case j.PostAction.ConsumesSource():
		at = source(j)
	default:
		return "", false
	}
	return at.dir, at.host == ""
}

// goesInto reports whether j, walking root, looks into dir, which is root or
// lies below it.
func (j *Job) goesInto(root, dir string) bool {
	below, ok := namesBelow(root, dir)
	if !ok || (len(below) > 0 && !j.Recursive) {
		return false
	}
	return !slices.ContainsFunc(below, func(name string) bool { return MatchesAny(j.Exclude, name) })
}

// selects reports whether j, walking root, takes the file at path for one of
// its own.
func (j *Job) selects(root, path string) bool {
	name := filepath.Base(path)
	return j.goesInto(root, filepath.Dir(path)) &&
		(len(j.Include) == 0 || MatchesAny(j.Include, name)) && !MatchesAny(j.Exclude, name)
}

// location is a place files are read from or written to: a directory on this
// machine, or a directory on a server.
type location struct {
	// host is empty for a directory on this machine, and otherwise names the
	// server the way the configuration does: protocol, host, port and share.
	host string
	dir  string
	// fold is set where names that differ only in case are one name, as far as
	// the configuration says or the protocol settles it.
	fold bool
}

func (l location) String() string {
	if l.host == "" {
		return l.dir
	}
	return l.host + l.dir
}

// overlaps reports whether one location is the other or lies within it.
func (l location) overlaps(o location) bool {
	if l.host != o.host {
		return false
	}
	a, b := l.dir, o.dir
	if l.fold || o.fold {
		a, b = strings.ToLower(a), strings.ToLower(b)
	}
	if l.host == "" {
		in, _ := isInside(a, b)
		out, _ := isInside(b, a)
		return in || out
	}
	return remoteInside(a, b) || remoteInside(b, a)
}

func remoteInside(parent, child string) bool {
	return parent == "/" || child == parent || strings.HasPrefix(child, parent+"/")
}

// source and destination are where a job reads its files and where it writes
// them.
func source(j *Job) location {
	if j.Direction == DirRecv {
		return remoteLocation(j.Remote)
	}
	return location{dir: filepath.Clean(j.Local.Path)}
}

func destination(j *Job) location {
	if j.Direction == DirRecv {
		return location{dir: filepath.Clean(j.Local.Path)}
	}
	return remoteLocation(j.Remote)
}

// remoteLocation names the remote side of a job. A server is known only by the
// name the configuration gives it, so one reached by two different names, an
// ssh_config alias and its address, say, counts as two servers.
//
// ftp and ftps on one port are one server, with and without encryption, so
// they share a name.
func remoteLocation(r Remote) location {
	fold := r.Protocol == ProtocolSMB
	if r.CaseInsensitive != nil {
		fold = *r.CaseInsensitive
	}
	if r.IsLocal() {
		return location{dir: filepath.Clean(r.Path), fold: fold}
	}
	port := r.Port
	if port == 0 {
		port = r.DefaultPort()
	}
	scheme := r.Protocol
	if scheme == ProtocolFTPS {
		scheme = ProtocolFTP
	}
	host := string(scheme) + "://" + strings.ToLower(r.Host) + ":" + strconv.Itoa(port)
	if r.Protocol == ProtocolSMB {
		host += "/" + strings.ToLower(r.Share)
	}
	return location{host: host, dir: path.Clean("/" + r.Path), fold: fold}
}

// loops finds the cycles among jobs, where one job's destination is another's
// source, each reported once, starting from its first job in the
// configuration.
func loops(jobs []*Job) [][]string {
	next := make([][]int, len(jobs))
	for i, a := range jobs {
		for k, b := range jobs {
			if i != k && destination(a).overlaps(source(b)) {
				next[i] = append(next[i], k)
			}
		}
	}

	var found [][]string
	for start := range jobs {
		// A walk from start that comes back to it is a loop. Walking only to
		// jobs after start finds each loop once, from its first member, and a
		// job that did not lead back to start once will not the next time.
		visited := make([]bool, len(jobs))
		var walk func(at int, trail []string) []string
		walk = func(at int, trail []string) []string {
			trail = append(trail, jobs[at].Name)
			for _, k := range next[at] {
				if k == start {
					return append(trail, jobs[start].Name)
				}
				if k > start && !visited[k] {
					visited[k] = true
					if loop := walk(k, trail); loop != nil {
						return loop
					}
				}
			}
			return nil
		}
		if loop := walk(start, nil); loop != nil {
			found = append(found, loop)
		}
	}
	return found
}

// validateSharedLogs checks that everything writing one log file agrees on how
// it is rotated. One process opens the file once and every writer shares it,
// so the settings that decide its rotation can only have one value.
func validateSharedLogs(c *Config, add addFunc) {
	type writer struct {
		who string
		log Log
	}
	// Two spellings of one file are one file, as the process opening it will
	// find; the first spelling is the one reported.
	byKey := map[string][]writer{}
	shown := map[string]string{}
	note := func(who string, l Log) {
		if l.Path == "" {
			return
		}
		key := PathKey(l.Path)
		if _, ok := shown[key]; !ok {
			shown[key] = filepath.Clean(l.Path)
		}
		byKey[key] = append(byKey[key], writer{who, l})
	}
	note("service", c.Service.Log)
	for _, j := range c.Jobs {
		note(fmt.Sprintf("%q", j.Name), j.Log)
	}

	for _, k := range slices.Sorted(maps.Keys(byKey)) {
		ws := byKey[k]
		first := ws[0]
		for _, w := range ws[1:] {
			if !sameRotation(first.log, w.log) {
				add(i18n.Errorf("log file %s is written by %s and %s with different rotation settings; one file is rotated one way", shown[k], first.who, w.who))
			}
		}
	}
}

func sameRotation(a, b Log) bool {
	return a.Rotation == b.Rotation && a.MaxSizeMB == b.MaxSizeMB &&
		a.MaxBackups == b.MaxBackups && a.MaxAgeDays == b.MaxAgeDays && a.Compress == b.Compress
}
