package fsys

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/Max0n-1027/goft/internal/config"
	"github.com/Max0n-1027/goft/internal/i18n"
)

// netrcEntry is one machine block from a .netrc file.
type netrcEntry struct {
	machine   string
	login     string
	password  string
	isDefault bool
}

// parseNetrc reads the token based format described in ftp(1).
//
// The one construct that cannot be handled by tokens alone is macdef: its body
// runs to the next blank line and must be skipped wholesale, otherwise the
// macro text is parsed as if it were directives.
func parseNetrc(r io.Reader) ([]netrcEntry, error) {
	var (
		entries  []netrcEntry
		cur      *netrcEntry
		pending  string
		inMacdef bool
	)

	flush := func() {
		if cur != nil {
			entries = append(entries, *cur)
			cur = nil
		}
	}

	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := sc.Text()

		if inMacdef {
			if strings.TrimSpace(line) == "" {
				inMacdef = false
			}
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}

		for _, f := range fields {
			if pending != "" {
				switch pending {
				case "machine":
					flush()
					cur = &netrcEntry{machine: f}
				case "login":
					if cur != nil {
						cur.login = f
					}
				case "password":
					if cur != nil {
						cur.password = f
					}
				case "account", "macdef":
					// account is irrelevant here but must still consume its
					// argument; macdef's name is followed by its body.
				}
				if pending == "macdef" {
					inMacdef = true
					pending = ""
					break
				}
				pending = ""
				continue
			}

			switch f {
			case "machine", "login", "password", "account", "macdef":
				pending = f
			case "default":
				flush()
				cur = &netrcEntry{isDefault: true}
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	flush()
	return entries, nil
}

// lookupNetrc returns the entry for host, falling back to the default entry.
//
// When the user is already known, only an entry for that login is taken, or one
// that names no login at all, as curl does. A netrc commonly lists several
// accounts on one server, and the first entry for the host would otherwise
// hand its password to whichever user the job named.
func lookupNetrc(entries []netrcEntry, host, login string) (netrcEntry, string, bool) {
	forLogin := func(e netrcEntry) bool {
		return login == "" || e.login == "" || e.login == login
	}
	for _, e := range entries {
		if !e.isDefault && strings.EqualFold(e.machine, host) && forLogin(e) {
			return e, "machine", true
		}
	}
	for _, e := range entries {
		if e.isDefault && forLogin(e) {
			return e, "default", true
		}
	}
	return netrcEntry{}, "", false
}

// netrcPath returns the file to read.
//
// An explicit job setting wins, then the NETRC environment variable, then the
// user's home directory: %USERPROFILE%\.netrc on Windows and ~/.netrc
// everywhere else. os.UserHomeDir reports %USERPROFILE% on Windows, so those
// two name the same directory.
func netrcPath(r config.Remote) string {
	if r.NetrcFile != "" {
		return r.NetrcFile
	}
	if p := os.Getenv("NETRC"); p != "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return firstExisting(netrcCandidates(home, runtime.GOOS))
}

// netrcCandidates lists the file names to try, in order of preference.
//
// Windows also recognises _netrc, left over from the days when a leading dot
// was awkward to create there. It is still accepted, but only when .netrc is
// absent, so that the name the operator is told to use is the one that wins.
func netrcCandidates(home, goos string) []string {
	names := []string{".netrc"}
	if goos == "windows" {
		names = append(names, "_netrc")
	}
	paths := make([]string, len(names))
	for i, n := range names {
		paths[i] = filepath.Join(home, n)
	}
	return paths
}

func firstExisting(paths []string) string {
	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// resolveFTP merges the job configuration with ~/.netrc, for ftp and ftps
// alike.
//
// Precedence is YAML, then the machine entry, then the default entry. Nothing
// falls back to anonymous access: a job that reaches the server without
// credentials is a configuration mistake, not an invitation to log in as
// somebody else.
func resolveFTP(r config.Remote) (*Resolved, error) {
	res := &Resolved{Host: r.Host, Port: r.Port, User: r.User, Password: r.Password}
	res.record("host", r.Host, SourceYAML)

	if r.Port != 0 {
		res.record("port", strconv.Itoa(r.Port), SourceYAML)
	} else {
		res.Port = r.DefaultPort()
		res.record("port", strconv.Itoa(res.Port), SourceDefault)
	}
	if r.Protocol == config.ProtocolFTPS {
		// Which TLS, and what the certificate is checked against, are what
		// to look at first when the handshake fails.
		if r.ImplicitTLS {
			res.record("implicit_tls", "true", SourceYAML)
		} else {
			res.record("implicit_tls", "false", SourceDefault)
		}
		if r.CAFile != "" {
			res.record("ca_file", r.CAFile, SourceYAML)
		}
	}
	if r.User != "" {
		res.record("user", r.User, SourceYAML)
	}
	if r.Password.IsSet() {
		res.record("password", r.Password.String(), SourceYAML)
	}

	applyCredential(res, r)
	if (res.User != "" && res.Password.IsSet()) || !r.NetrcEnabled() {
		return res, nil
	}

	path := netrcPath(r)
	if path == "" {
		return res, nil
	}

	if warn, ok := checkSecretPerm(path); ok {
		// curl warns and carries on; refusing outright would break working
		// setups for a condition the operator may not control.
		res.Warnings = append(res.Warnings, warn)
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, i18n.Errorf("open netrc %s: %w", path, err)
	}
	defer f.Close()

	entries, err := parseNetrc(f)
	if err != nil {
		return nil, i18n.Errorf("parse netrc %s: %w", path, err)
	}
	entry, kind, ok := lookupNetrc(entries, r.Host, res.User)
	if !ok {
		return res, nil
	}
	if res.User == "" && entry.login != "" {
		res.User = entry.login
		res.record("user", entry.login, SourceNetrc+" ("+kind+")")
	}
	if !res.Password.IsSet() && entry.password != "" {
		res.Password = config.Secret(entry.password)
		res.record("password", res.Password.String(), SourceNetrc+" ("+kind+")")
	}
	return res, nil
}

// checkSecretPerm reports a warning when a credentials file is readable by
// anyone other than its owner. Windows permissions do not map onto this model,
// so the check is skipped there rather than reporting something misleading.
func checkSecretPerm(path string) (i18n.Message, bool) {
	if runtime.GOOS == "windows" {
		return i18n.Message{}, false
	}
	fi, err := os.Stat(path)
	if err != nil {
		return i18n.Message{}, false
	}
	if mode := fi.Mode().Perm(); mode&0o077 != 0 {
		return i18n.Msg("%s is readable by other users (mode %04o); chmod 600 it", path, mode), true
	}
	return i18n.Message{}, false
}
