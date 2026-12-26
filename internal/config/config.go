/*
Package config loads and validates a goft configuration: the settings of the
service itself, and the jobs it runs.

One process runs every job in its configuration. Each job names the direction it
moves files in, so the same file serves a watching service and a single run.

	service:
	  log:
	    path: /var/log/goft/goft.log
	job_files:
	  - jobs.d/*.yaml
	jobs:
	  - name: invoice-upload
	    direction: send
	    local:
	      path: /data/out/invoice
	    remote:
	      protocol: sftp
	      host: invoice-sftp
	      path: /upload/invoice
	    include: ["*.csv"]
	    post_action: move
	    move_to: /data/done/invoice

[Load] reads the main file and every job file it names, checks each against the
JSON Schema in [github.com/Max0n-1027/goft/schema], replaces ${NAME} in their
values from the environment, fills in the defaults and resolves relative paths
against the file each was written in. A file that breaks the schema is reported whole, every
problem on its line. [Validate] then reports everything wrong with the result
that a schema cannot see, all at once: values that came from the environment,
directories that must exist, and the jobs against each other.
Credentials are deliberately not checked here, because the Windows Credential
Manager, ~/.netrc or ~/.ssh/config may still supply them.

docs/configuration.md documents every setting, and goft.example.yaml shows them in use.
*/
package config

import (
	"math"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/viper"
)

// Protocol identifies a remote transport.
type Protocol string

// Supported remote protocols.
//
// ProtocolFTPS is FTP with both the control and the data connections
// encrypted by TLS, asked for with AUTH TLS on the usual FTP port unless
// [Remote.ImplicitTLS] is set.
//
// ProtocolLocal is not remote at all: it names a second directory on this
// machine, which is what makes a copy between two local directories a job like
// any other rather than a special case in the engine.
const (
	ProtocolFTP   Protocol = "ftp"
	ProtocolFTPS  Protocol = "ftps"
	ProtocolSFTP  Protocol = "sftp"
	ProtocolSMB   Protocol = "smb"
	ProtocolLocal Protocol = "local"
)

// ImplicitFTPSPort is where a server speaking TLS from the first byte listens,
// the port of [Remote.ImplicitTLS].
const ImplicitFTPSPort = 990

// DefaultPort is the port the protocol is reached on when remote.port is not
// set, and 0 for a directory on this machine, which has none. An ftps server
// using implicit TLS listens elsewhere: [Remote.DefaultPort] knows that.
func (p Protocol) DefaultPort() int {
	switch p {
	case ProtocolFTP, ProtocolFTPS:
		return 21
	case ProtocolSFTP:
		return 22
	case ProtocolSMB:
		return 445
	default:
		return 0
	}
}

// Verify selects how a transferred file is checked.
type Verify string

// Verification methods.
const (
	VerifyHash   Verify = "hash"
	VerifyLength Verify = "length"
	VerifyNone   Verify = "none"
)

// PostAction selects what happens to the source file after a transfer.
type PostAction string

// Post-transfer actions.
const (
	PostNone   PostAction = "none"
	PostDelete PostAction = "delete"
	PostMove   PostAction = "move"
)

// ConsumesSource reports whether the action takes the source away once it has
// been sent. That is when a source that changed meanwhile has data to lose,
// when another job reading the same place would miss files, and when a
// directory can be left empty.
func (a PostAction) ConsumesSource() bool { return a == PostDelete || a == PostMove }

// OnExists selects what happens when the destination file already exists.
type OnExists string

// Destination collision handling.
//
// OnExistsUpdate keeps the destination a copy of the source, the way rsync
// does: a file is sent again when its size or modification time differs from
// the copy's, and every file it sends is given the source's modification time,
// so that the next cycle can tell an unchanged file by those two alone.
const (
	OnExistsSkip      OnExists = "skip"
	OnExistsOverwrite OnExists = "overwrite"
	OnExistsUpdate    OnExists = "update"
)

// Rotation selects how the log file is split.
type Rotation string

// Log rotation modes.
const (
	RotationSize    Rotation = "size"
	RotationDaily   Rotation = "daily"
	RotationMonthly Rotation = "monthly"
)

// Local describes the local side of a job.
type Local struct {
	// Path is the directory goft reads from or writes to. It must exist.
	Path string `mapstructure:"path"`
}

// Remote describes the other side of a job — a server and its credentials, or
// with protocol local a second directory on this machine.
//
// Anything left out may be filled in from somewhere the platform already keeps
// it: ~/.ssh/config for sftp, ~/.netrc for ftp and ftps, and on Windows a
// generic Credential Manager entry registered for goft, whatever the protocol.
// What is set here always wins over all of them.
type Remote struct {
	// Protocol is ftp, ftps, sftp, smb or local.
	Protocol Protocol `mapstructure:"protocol"`
	// Host is the server. For sftp it may be a ~/.ssh/config Host alias, in
	// which case the real name comes from that file's HostName. For ftps it is
	// also the name the server's certificate must carry.
	Host string `mapstructure:"host"`
	// Port defaults to the protocol's own, as [Remote.DefaultPort] gives it.
	Port int `mapstructure:"port"`
	// Path is the directory on the server. For smb it is relative to Share and
	// must not repeat it; for local it is a directory on this machine.
	Path string `mapstructure:"path"`
	// User and Password authenticate the connection.
	User     string `mapstructure:"user"`
	Password Secret `mapstructure:"password"`

	// PrivateKey is the sftp key file, and PrivateKeyPassphrase unlocks it if
	// it has one. A key the ssh-agent holds needs no passphrase, and naming a
	// key here limits the agent to that one key.
	PrivateKey           string `mapstructure:"private_key"`
	PrivateKeyPassphrase Secret `mapstructure:"private_key_passphrase"`
	// UseSSHAgent turns off asking the ssh-agent for sftp keys, and SSHAgent
	// names the agent to ask: a Unix socket, or on Windows a named pipe. Left
	// empty, it is found as ssh finds it, through IdentityAgent in ssh_config,
	// then SSH_AUTH_SOCK, then on Windows the OpenSSH agent service's pipe.
	// Nil means enabled.
	UseSSHAgent *bool  `mapstructure:"use_ssh_agent"`
	SSHAgent    string `mapstructure:"ssh_agent"`
	// KnownHosts verifies the sftp host key. Connecting without it requires
	// InsecureSkipHostKeyCheck, which is never assumed.
	KnownHosts               string `mapstructure:"known_hosts"`
	InsecureSkipHostKeyCheck bool   `mapstructure:"insecure_skip_host_key_check"`
	// UseSSHConfig turns the ~/.ssh/config lookup off, and SSHConfigFile
	// replaces the usual search with one named file. Nil means enabled.
	UseSSHConfig  *bool  `mapstructure:"use_ssh_config"`
	SSHConfigFile string `mapstructure:"ssh_config_file"`

	// UseNetrc and NetrcFile do the same for the ftp and ftps credentials
	// lookup.
	UseNetrc  *bool  `mapstructure:"use_netrc"`
	NetrcFile string `mapstructure:"netrc_file"`

	// ImplicitTLS has an ftps connection speak TLS from its first byte, on
	// port 990 unless Port says otherwise, for a server that does not take
	// AUTH TLS on the usual FTP port.
	ImplicitTLS bool `mapstructure:"implicit_tls"`
	// CAFile is a PEM file of the certificate authorities that an ftps
	// server's certificate is verified against, in place of the ones this
	// system trusts: for a server whose certificate a private CA signed.
	CAFile string `mapstructure:"ca_file"`

	// UseCredentialManager turns off the Windows Credential Manager lookup,
	// and CredentialTarget names the entry to read instead of the default
	// goft:<protocol>://<host>. Nil means enabled, and the lookup finds
	// nothing on other platforms.
	UseCredentialManager *bool  `mapstructure:"use_credential_manager"`
	CredentialTarget     string `mapstructure:"credential_target"`

	// Share is the smb share to mount, and Domain the NTLM domain.
	Share  string `mapstructure:"share"`
	Domain string `mapstructure:"domain"`

	// CaseInsensitive declares whether this side treats names that differ only
	// in case, A.csv and a.csv, as one name. Nil leaves it to what goft knows:
	// a directory on Windows or macOS and an SMB share do, an sftp or ftp
	// server is taken not to, since neither protocol has a way to ask. Set it
	// for a server that does — OpenSSH on Windows, say — so that two such files
	// are not sent onto one name.
	CaseInsensitive *bool `mapstructure:"case_insensitive"`

	// ConnectTimeout bounds how long opening a connection may take, from
	// asking the ssh-agent for keys and the TCP connection through the
	// handshake and login to mounting the share. A server that accepts the
	// connection and then says nothing would otherwise hold the job there for
	// good.
	ConnectTimeout time.Duration `mapstructure:"connect_timeout"`
	// IOTimeout is how long an open connection may go without moving any data
	// while something is waiting on it. Past that the connection is dropped and
	// the file tried again over a new one. It measures silence, not duration,
	// so a large file that keeps moving is never cut off. Zero turns it off.
	IOTimeout time.Duration `mapstructure:"io_timeout"`

	// BandwidthLimitMiBs caps how fast the job moves file data to and from
	// this side, in MiB/s, all of its workers together: what it sends, what it
	// receives, and what it reads back to verify or compare a file. Zero, the
	// default, means no limit.
	BandwidthLimitMiBs float64 `mapstructure:"bandwidth_limit_mibs"`
}

// Defaults for a connection's timeouts, also used for a Remote built in code
// rather than loaded, where the fields are simply left at zero.
const (
	DefaultConnectTimeout = 30 * time.Second
	DefaultIOTimeout      = 5 * time.Minute
)

// MinBandwidthLimitMiBs is the slowest remote.bandwidth_limit_mibs accepted,
// about 1 KiB/s. Below it data would pass a few bytes at a time, so a value
// that small is refused as the mistake it almost certainly is.
const MinBandwidthLimitMiBs = 0.001

// ConnectTimeoutOrDefault returns ConnectTimeout, or the default when it was
// never set.
func (r Remote) ConnectTimeoutOrDefault() time.Duration {
	if r.ConnectTimeout > 0 {
		return r.ConnectTimeout
	}
	return DefaultConnectTimeout
}

// DefaultPort is the port the remote is reached on when Port is not set: the
// protocol's own, or for ftps with ImplicitTLS [ImplicitFTPSPort].
func (r Remote) DefaultPort() int {
	if r.Protocol == ProtocolFTPS && r.ImplicitTLS {
		return ImplicitFTPSPort
	}
	return r.Protocol.DefaultPort()
}

// IsLocal reports whether the far side is another directory on this machine.
func (r Remote) IsLocal() bool { return r.Protocol == ProtocolLocal }

// Describe returns the remote location for logs and console output, without
// opening a connection. The share is part of an SMB location, so leaving it out
// would point at the wrong place.
func (r Remote) Describe() string {
	if r.IsLocal() {
		// A path on this machine is clearer as itself than dressed up as a URL.
		return absPath(r.Path)
	}
	loc := string(r.Protocol) + "://" + r.Host
	if r.Protocol == ProtocolSMB && r.Share != "" {
		loc += "/" + r.Share
	}
	if r.Path != "" && r.Path != "/" {
		loc += path.Join("/", r.Path)
	}
	return loc
}

// SSHConfigEnabled reports whether ~/.ssh/config should be consulted.
func (r Remote) SSHConfigEnabled() bool { return r.UseSSHConfig == nil || *r.UseSSHConfig }

// SSHAgentEnabled reports whether the ssh-agent should be asked for keys.
func (r Remote) SSHAgentEnabled() bool { return r.UseSSHAgent == nil || *r.UseSSHAgent }

// NetrcEnabled reports whether ~/.netrc should be consulted.
func (r Remote) NetrcEnabled() bool { return r.UseNetrc == nil || *r.UseNetrc }

// CredentialManagerEnabled reports whether the Windows Credential Manager
// should be consulted.
func (r Remote) CredentialManagerEnabled() bool {
	return r.UseCredentialManager == nil || *r.UseCredentialManager
}

// Retry controls how often a failed file is attempted again within one cycle.
//
// A retry only happens when the error looks like something that could succeed
// next time; see engine.Retryable. Between attempts the connection is rebuilt,
// because a dropped connection is the most common reason to be here and
// retrying over the dead one would fail identically.
type Retry struct {
	// MaxAttempts counts the first try, so 1 disables retrying.
	MaxAttempts int `mapstructure:"max_attempts"`
	// Interval is the wait before the first retry.
	Interval time.Duration `mapstructure:"interval"`
	// Backoff multiplies the wait after each attempt. 1 keeps it constant.
	Backoff float64 `mapstructure:"backoff"`
}

// Wait returns how long to pause before the given attempt (1 is the first
// retry).
//
// A wait too long for a [time.Duration] is held at the longest one there is.
// Converting it as it was turned it negative — a backoff of 2 from an interval
// of 5s gets there by the 32nd attempt — and a negative wait is no wait at all,
// so the retries that were meant to be furthest apart came back to back.
func (r Retry) Wait(attempt int) time.Duration {
	const longest = float64(math.MaxInt64)
	d := float64(r.Interval)
	for i := 1; i < attempt && d < longest; i++ {
		d *= r.Backoff
	}
	if !(d < longest) {
		return math.MaxInt64
	}
	return time.Duration(d)
}

// Log describes where the record goes, how much of it is written, and how the
// file is split up over time.
type Log struct {
	// Path is the log file. When empty the log goes to stdout, or to stderr if
	// the human readable console output is using stdout.
	Path string `mapstructure:"path"`
	// Level is debug, info, warn or error. It decides which records are
	// written; Fields decides what each transfer record carries.
	Level string `mapstructure:"level"`
	// Fields selects the parameters written for each transferred file. A nil
	// slice means the default set; an empty one means none of them.
	Fields []string `mapstructure:"fields"`
	// Rotation splits the file by size, by day or by month.
	Rotation Rotation `mapstructure:"rotation"`
	// MaxSizeMB starts a new file once the current one grows past it. It
	// applies to every rotation mode.
	MaxSizeMB int `mapstructure:"max_size_mb"`
	// MaxBackups and MaxAgeDays bound how many old files are kept and how long.
	MaxBackups int `mapstructure:"max_backups"`
	MaxAgeDays int `mapstructure:"max_age_days"`
	// Compress gzips the files that have been rotated away.
	Compress bool `mapstructure:"compress"`
}

// Layouts of the date in the name of a log rotated by date. Free-form layouts
// are deliberately not accepted: a layout containing "/" or ":" would produce
// file names that are illegal on Windows.
const (
	layoutDaily   = "2006-01-02"
	layoutMonthly = "2006-01"
	// layoutBackup is what a file rotated out for its size is stamped with, by
	// the library that does it.
	layoutBackup = "2006-01-02T15-04-05.000"
)

// File is the file the log is written to at now: Path itself, or with a
// rotation by date Path with the date before its extension.
func (l Log) File(now time.Time) string {
	switch l.Rotation {
	case RotationDaily:
		return stamped(l.Path, now.Format(layoutDaily))
	case RotationMonthly:
		return stamped(l.Path, now.Format(layoutMonthly))
	default:
		return l.Path
	}
}

// backup is the name a file rotated out for its size at now is kept under.
func (l Log) backup(now time.Time) string {
	name := stamped(l.File(now), now.Format(layoutBackup))
	if l.Compress {
		name += ".gz"
	}
	return name
}

// stamped puts stamp before the extension of path.
func stamped(path, stamp string) string {
	ext := filepath.Ext(path)
	return strings.TrimSuffix(path, ext) + "-" + stamp + ext
}

// Config is everything one goft process runs: the settings of the service
// itself, and its jobs.
type Config struct {
	// Service is what belongs to the process rather than to any one job.
	Service Service
	// Jobs are every job the configuration names, enabled or not, in the
	// order they were read: the main file's first, then each job file's.
	Jobs []*Job
	// SourceFile is the main file, and JobFiles the job files it named that
	// were read. Both are absolute.
	SourceFile string
	JobFiles   []string
}

// Service is what belongs to the process rather than to any one job.
type Service struct {
	// Log is where the service writes what happens to it — starting,
	// stopping, a job that could not start — as opposed to what its jobs do,
	// which each job's own log records.
	Log Log `mapstructure:"log"`
	// LockDir holds a lock for each running job and each open log file, so
	// that no two processes run the same job or write the same log at once. It
	// defaults to goft\locks under ProgramData on Windows, shared by every
	// account, and elsewhere to a goft-<uid> directory of the account's own
	// under the temporary directory.
	LockDir string `mapstructure:"lock_dir"`
}

// Job looks a job up by name.
func (c *Config) Job(name string) (*Job, bool) {
	// Names that differ only in case are one name: Validate refuses a second
	// job under it, and asking for it under either spelling finds the job.
	for _, j := range c.Jobs {
		if strings.EqualFold(j.Name, name) {
			return j, true
		}
	}
	return nil, false
}

// Enabled returns the jobs a service runs: those not switched off.
func (c *Config) Enabled() []*Job {
	var out []*Job
	for _, j := range c.Jobs {
		if j.Enabled {
			out = append(out, j)
		}
	}
	return out
}

// Job is one transfer: which files, between where and where, in which
// direction, and what happens to them afterwards.
//
// The filtering and timing fields — Recursive through Workers — apply to
// whichever side is sending.
type Job struct {
	// Name identifies the job in every log record, on the command line and in
	// its lock. It is required and must be unique.
	Name string `mapstructure:"name"`
	// Direction is send, from the local side to the remote, or recv, the
	// other way.
	Direction Direction `mapstructure:"direction"`
	// Enabled is false for a job the service leaves alone. It can still be
	// run by name with --run-once. It defaults to true.
	Enabled bool `mapstructure:"enabled"`
	// Local is the source for send and the destination for recv.
	Local Local `mapstructure:"local"`
	// Remote is the other end, whichever direction is being run.
	Remote Remote `mapstructure:"remote"`

	// Recursive descends into subdirectories, recreating the tree on the
	// receiving side.
	Recursive bool `mapstructure:"recursive"`
	// Include and Exclude are glob patterns matched against the file name. A
	// file must match one of Include and none of Exclude; Exclude also prunes
	// directories when Recursive is set.
	Include []string `mapstructure:"include"`
	Exclude []string `mapstructure:"exclude"`
	// MaxFileSizeMB skips anything larger. Zero means no limit.
	MaxFileSizeMB int64 `mapstructure:"max_file_size_mb"`
	// PollInterval is the pause between cycles; it only affects the service.
	PollInterval time.Duration `mapstructure:"poll_interval"`
	// Schedule is a cron expression for when the service runs a cycle, in
	// place of PollInterval. Empty means that the job goes by the interval.
	Schedule string `mapstructure:"schedule"`
	// StableDuration is how long a file's size and modification time must stay
	// unchanged before it counts as finished being written.
	StableDuration time.Duration `mapstructure:"stable_duration"`
	// Workers is how many files move at once, and therefore how many
	// connections a cycle opens to each side.
	Workers int `mapstructure:"workers"`

	// Verify is how a transferred file is checked: hash, length or none.
	Verify Verify `mapstructure:"verify"`
	// OnExists decides what to do about a destination file that is already
	// there: leave it alone, replace it unless the two already match, or with
	// update replace it when its size or modification time differs.
	OnExists OnExists `mapstructure:"on_exists"`
	// PostAction is what becomes of the source file once it has arrived.
	PostAction PostAction `mapstructure:"post_action"`
	// MoveTo receives the source file when PostAction is move. It must not be
	// inside Local.Path, or the moved files would be transferred again.
	MoveTo string `mapstructure:"move_to"`
	// RemoveEmptyDirs deletes a subdirectory of the sending side once the
	// transfer has taken the last file out of it. The sending root itself is
	// never removed, and neither is a directory goft did not empty.
	RemoveEmptyDirs bool `mapstructure:"remove_empty_dirs"`

	// DeleteExtraneous deletes from the receiving side, once a cycle's
	// transfers are done, the files the sending side does not have, and then
	// the directories that leaves empty that it does not have either. Only
	// what the filters select is ever deleted, and only where the scan goes:
	// a file that Include or Exclude leaves out is kept, as is everything
	// under a directory Exclude prunes. It needs PostAction none.
	DeleteExtraneous bool `mapstructure:"delete_extraneous"`
	// MaxDelete is the most files DeleteExtraneous may delete in one cycle.
	// A cycle that finds more deletes none of them and reports it, since a
	// source that only looks empty — an unmounted disk, say — would otherwise
	// empty the destination as well. Zero means no limit.
	MaxDelete int `mapstructure:"max_delete"`

	// Retry decides how a failed file is attempted again.
	Retry Retry `mapstructure:"retry"`
	// Log decides where the record goes, how detailed it is and what each
	// transfer record carries.
	Log Log `mapstructure:"log"`

	// SourceFile is the file the job was read from, absolute. It is filled in
	// by [Load] rather than read from the file.
	SourceFile string
	// written names the settings the file gives a value for, in full, as
	// remote.port. The rest hold their defaults, or nothing.
	written map[string]bool
}

// jobDefaults are applied to every key a job does not set.
func jobDefaults(v *viper.Viper) {
	v.SetDefault("enabled", true)
	v.SetDefault("recursive", false)
	v.SetDefault("include", []string{"*"})
	v.SetDefault("exclude", []string{"*.tmp", "*.part", ".*"})
	v.SetDefault("max_file_size_mb", 0)
	v.SetDefault("poll_interval", "5s")
	v.SetDefault("stable_duration", "3s")
	v.SetDefault("workers", 1)
	v.SetDefault("verify", string(VerifyHash))
	v.SetDefault("on_exists", string(OnExistsSkip))
	v.SetDefault("post_action", string(PostNone))
	v.SetDefault("remove_empty_dirs", false)
	v.SetDefault("delete_extraneous", false)
	v.SetDefault("max_delete", 0)
	v.SetDefault("remote.connect_timeout", DefaultConnectTimeout.String())
	v.SetDefault("remote.io_timeout", DefaultIOTimeout.String())
	v.SetDefault("remote.bandwidth_limit_mibs", 0)
	v.SetDefault("retry.max_attempts", 3)
	v.SetDefault("retry.interval", "2s")
	v.SetDefault("retry.backoff", 2.0)
	logDefaults(v)
}

// serviceDefaults are applied to every key the service section does not set.
func serviceDefaults(v *viper.Viper) {
	logDefaults(v)
}

// logDefaults fill in a log section, a job's or the service's.
func logDefaults(v *viper.Viper) {
	v.SetDefault("log.level", "info")
	v.SetDefault("log.rotation", string(RotationSize))
	v.SetDefault("log.max_size_mb", 100)
	v.SetDefault("log.max_backups", 7)
	v.SetDefault("log.max_age_days", 30)
	v.SetDefault("log.compress", true)
}
