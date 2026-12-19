package cmd

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/oklog/ulid/v2"
	"golang.org/x/crypto/ssh"

	"github.com/Max0n-1027/goft/internal/console"
	"github.com/Max0n-1027/goft/internal/i18n"
	"github.com/Max0n-1027/goft/internal/sftptest"
)

// sampleLanguage puts the console samples into the language GOFT_SAMPLE_LANG
// names, so that the Japanese pages quote what goft says in Japanese:
//
//	GOFT_LOG_SAMPLE=/tmp/sample/ja GOFT_SAMPLE_LANG=ja go test ./cmd -run 'TestGenerate(Console|Local|Agent)Sample'
//
// Without it the samples are in English. The logs are in English either way.
func sampleLanguage(t *testing.T) {
	if lang := os.Getenv("GOFT_SAMPLE_LANG"); lang != "" {
		t.Setenv(i18n.EnvLang, lang)
	}
}

// TestGenerateLogSample writes the log files quoted in docs/log-example.md, so
// that the documented output is a real run rather than something typed out by
// hand. It is skipped unless GOFT_LOG_SAMPLE names the directory to write into:
//
//	GOFT_LOG_SAMPLE=/tmp/sample go test ./cmd -run TestGenerateLogSample
//
// The scenario covers a transfer, a file over the size cap, a destination the
// account cannot write to, a second pass over files already delivered, a
// comparison that finds them identical, an unreachable server, and a rename
// that keeps failing until the attempts run out.
func TestGenerateLogSample(t *testing.T) {
	out := os.Getenv("GOFT_LOG_SAMPLE")
	if out == "" {
		t.Skip("set GOFT_LOG_SAMPLE to the output directory")
	}

	localDir := t.TempDir()
	remoteDir := t.TempDir()
	remote := sftptest.Start(t, remoteDir)

	write := func(dir, name, body string) {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	cfgFor := func(local, logPath, level, extra string, port int) string {
		body := fmt.Sprintf(`
name: invoice-upload
local:
  path: %s
remote:
  protocol: sftp
  host: %s
  port: %d
  user: %s
  password: %s
  known_hosts: %s
  path: %s
  use_ssh_config: false
recursive: true
include: ["*.csv", "*.dat"]
max_file_size_mb: 1
stable_duration: 3s
workers: 2
verify: hash
%s
log:
  path: %s
  level: %s
`, local, remote.Host, port, remote.User, string(remote.Password),
			remote.KnownHosts, remoteDir, extra, logPath, level)

		p := filepath.Join(t.TempDir(), "goft.yaml")
		if err := os.WriteFile(p, []byte(jobYAML(body)), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}

	run := func(cfgPath, direction string) {
		resetFlags()
		rootCmd.SetArgs(runJobArgs(t, cfgPath, direction, "--no-console"))
		rootCmd.SetOut(os.Stdout)
		Execute()
	}

	write(localDir, "invoice_202608_01.csv", "id,amount\n1,1200\n")
	write(localDir, "invoice_202608_02.csv", "id,amount\n2,980\n")
	write(localDir, "archive.dat", strings.Repeat("x", 2<<20)) // over max_file_size_mb
	write(localDir, "restricted/invoice_202608_03.csv", "id,amount\n3,1100\n")

	// A destination directory the account cannot write to, so that one file
	// fails while the others go through.
	if err := os.MkdirAll(filepath.Join(remoteDir, "restricted"), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Join(remoteDir, "restricted"), 0o700) })

	info := filepath.Join(out, "goft-info.log")
	os.Remove(info)
	run(cfgFor(localDir, info, "info", "on_exists: skip", remote.Port), "send")
	// A second pass, with everything already at the far end.
	run(cfgFor(localDir, info, "info", "on_exists: skip", remote.Port), "send")
	// And one that compares before deciding.
	run(cfgFor(localDir, info, "info", "on_exists: overwrite", remote.Port), "send")

	// An unreachable server, to show what an outage and its retries look like.
	outage := t.TempDir()
	write(outage, "invoice_202608_04.csv", "id,amount\n4,1400\n")
	run(cfgFor(outage, info, "info",
		"on_exists: skip\nretry:\n  max_attempts: 3\n  interval: 1s\n  backoff: 2",
		deadPort(t)), "send")

	// A destination that cannot be replaced, to show a retry and its backoff.
	blocked := t.TempDir()
	write(blocked, "invoice_202608_05.csv", "id,amount\n5,1500\n")
	write(remoteDir, "invoice_202608_05.csv/held-open", "in the way")
	run(cfgFor(blocked, info, "info",
		"on_exists: overwrite\nretry:\n  max_attempts: 3\n  interval: 1s\n  backoff: 2",
		remote.Port), "send")

	debug := filepath.Join(out, "goft-debug.log")
	os.Remove(debug)
	run(cfgFor(localDir, debug, "debug", "on_exists: overwrite", remote.Port), "send")

	for _, p := range []string{info, debug} {
		sanitize(t, p, localDir, outage, blocked, remoteDir, remote.Host, remote.Port)
	}
}

// sanitize rewrites the throwaway details of the test rig into the job the
// documentation describes. Only paths, the host and the port are touched: the
// records themselves, their order and their measurements are as goft wrote
// them.
func sanitize(t *testing.T, path string, local, outage, blocked, remote, host string, port int) {
	t.Helper()

	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)

	for _, dir := range []string{local, outage, blocked} {
		text = strings.ReplaceAll(text, dir, "/data/out/invoice")
	}
	text = strings.ReplaceAll(text, remote, "/upload/invoice")
	text = strings.ReplaceAll(text, host, "invoice-sftp")
	text = strings.ReplaceAll(text, "\"tester\"", "\"uploader\"")
	text = regexp.MustCompile(`"port":\d+`).ReplaceAllString(text, `"port":22`)
	text = regexp.MustCompile(`"field":"port","value":"\d+"`).
		ReplaceAllString(text, `"field":"port","value":"22"`)
	// The identity files come from the home directory of whoever ran the test.
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		text = strings.ReplaceAll(text, home, "/home/svc-transfer")
	}
	text = regexp.MustCompile(`/tmp/[^"]*?/known_hosts`).
		ReplaceAllString(text, "/home/svc-transfer/.ssh/known_hosts")
	text = regexp.MustCompile(`/tmp/[^"]*?/goft\.yaml`).
		ReplaceAllString(text, "/etc/goft/goft.yaml")
	text = regexp.MustCompile(`"path":"[^"]*?goft-(info|debug)\.log"`).
		ReplaceAllString(text, `"path":"/var/log/goft/invoice-upload.log"`)
	text = regexp.MustCompile(`dial invoice-sftp:\d+: dial tcp invoice-sftp:\d+:`).
		ReplaceAllString(text, "dial invoice-sftp:22: dial tcp 10.0.4.12:22:")

	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// deadPort returns a port nothing is listening on.
func deadPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return port
}

// TestGenerateConsoleSample writes the console output quoted in
// docs/console-output.md, and the mid-transfer listing quoted in
// docs/transfer-lifecycle.md. Like the log sample it is skipped unless
// GOFT_LOG_SAMPLE names an output directory.
func TestGenerateConsoleSample(t *testing.T) {
	out := os.Getenv("GOFT_LOG_SAMPLE")
	if out == "" {
		t.Skip("set GOFT_LOG_SAMPLE to the output directory")
	}
	sampleLanguage(t)

	localDir := t.TempDir()
	remoteDir := t.TempDir()
	remote := sftptest.Start(t, remoteDir)

	write := func(name, body string) {
		p := filepath.Join(localDir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	cfgPath := func(local string, capMB int, extra string) string {
		body := fmt.Sprintf(`
name: invoice-upload
local:
  path: %s
remote:
  protocol: sftp
  host: %s
  port: %d
  user: %s
  password: %s
  known_hosts: %s
  path: %s
  use_ssh_config: false
recursive: true
include: ["*.csv", "*.dat"]
max_file_size_mb: %d
stable_duration: 3s
workers: 2
verify: hash
%s
log:
  level: info
`, local, remote.Host, remote.Port, remote.User, string(remote.Password),
			remote.KnownHosts, remoteDir, capMB, extra)

		p := filepath.Join(t.TempDir(), "goft.yaml")
		if err := os.WriteFile(p, []byte(jobYAML(body)), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// The console writes to os.Stdout, which is what a person sees, so it is
	// captured the way it is produced rather than through an injected writer.
	capture := func(fn func()) string {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		saved := os.Stdout
		os.Stdout = w
		done := make(chan string, 1)
		go func() {
			b, _ := io.ReadAll(r)
			done <- string(b)
		}()
		fn()
		w.Close()
		os.Stdout = saved
		return <-done
	}

	save := func(name, body string, align bool) {
		p := filepath.Join(out, name)
		body = strings.ReplaceAll(body, localDir, "/data/out/invoice")
		body = strings.ReplaceAll(body, remoteDir, "/upload/invoice")
		body = strings.ReplaceAll(body, remote.Host, "invoice-sftp")
		body = regexp.MustCompile(`invoice-sftp:\d+`).ReplaceAllString(body, "invoice-sftp:22")
		body = regexp.MustCompile(`(?m)^(port +)\d+`).ReplaceAllString(body, "${1}22")
		body = strings.ReplaceAll(body, "tester", "uploader")
		body = regexp.MustCompile(`port = \d+`).ReplaceAllString(body, "port = 22")
		body = regexp.MustCompile(`/tmp/[^\s]*?/known_hosts`).
			ReplaceAllString(body, "/home/svc-transfer/.ssh/known_hosts")
		body = regexp.MustCompile(`/tmp/[^\s]*?/goft\.yaml`).
			ReplaceAllString(body, "/etc/goft/goft.yaml")
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			body = strings.ReplaceAll(body, home, "/home/svc-transfer")
		}
		if align {
			body = realign(body)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	write("invoice_202608_01.csv", strings.Repeat("id,amount\n1,1200\n", 50000))
	write("invoice_202608_02.csv", strings.Repeat("id,amount\n2,980\n", 40000))
	write("archive.dat", strings.Repeat("x", 2<<20))
	write("2026-08/invoice_202608_03.csv", "id,amount\n3,1100\n")

	// What `goft test` reports before anything has been transferred.
	var testOut bytes.Buffer
	resetFlags()
	rootCmd.SetArgs([]string{"test", "-c", cfgPath(localDir, 1, "")})
	rootCmd.SetOut(&testOut)
	Execute()
	save("goft-test.txt", testOut.String(), true)

	save("console-dry-run.txt", capture(func() {
		resetFlags()
		rootCmd.SetArgs(runJobArgs(t, cfgPath(localDir, 1, ""), "send", "--dry-run"))
		rootCmd.SetOut(os.Stdout)
		Execute()
	}), false)

	save("console-send.txt", capture(func() {
		resetFlags()
		rootCmd.SetArgs(runJobArgs(t, cfgPath(localDir, 1, "on_exists: skip"), "send", "--console"))
		rootCmd.SetOut(os.Stdout)
		Execute()
	}), false)

	// The same command again, with everything already delivered.
	save("console-send-again.txt", capture(func() {
		resetFlags()
		rootCmd.SetArgs(runJobArgs(t, cfgPath(localDir, 1, "on_exists: skip"), "send", "--console"))
		rootCmd.SetOut(os.Stdout)
		Execute()
	}), false)

	// A file big enough that the destination can be listed while it is still
	// being written, which is how the temporary name is shown rather than
	// described.
	bigDir := t.TempDir()
	big := filepath.Join(bigDir, "statement_202608.dat")
	if err := os.WriteFile(big, bytes.Repeat([]byte("statement line\n"), 4<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	bigCfg := cfgPath(bigDir, 0, "on_exists: overwrite")

	save("mid-transfer.txt", midTransferListing(t, remoteDir, func() {
		resetFlags()
		rootCmd.SetArgs(runJobArgs(t, bigCfg, "send", "--no-console"))
		rootCmd.SetOut(os.Stdout)
		Execute()
	}), false)
}

// midTransferListing runs a transfer and reports what the destination
// directory held while it was in progress, alongside what it holds once the
// transfer is over. This is how the temporary name is shown to be real rather
// than described.
func midTransferListing(t *testing.T, dir string, transfer func()) string {
	t.Helper()

	found := make(chan []string, 1)
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case <-stop:
				close(found)
				return
			default:
			}
			if names := listNames(dir); containsTemp(names) {
				found <- names
				close(found)
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()

	transfer()
	close(stop)

	var b strings.Builder
	b.WriteString("$ ls -1 /upload/invoice        # while the transfer is running\n")
	if names, ok := <-found; ok {
		for _, n := range names {
			b.WriteString(n + "\n")
		}
	}
	b.WriteString("\n$ ls -1 /upload/invoice        # once it has finished\n")
	for _, n := range listNames(dir) {
		b.WriteString(n + "\n")
	}
	return b.String()
}

// realign re-pads the columns of a table whose values were rewritten, so that
// the sample reads the way the command's own output does. It lays the cells
// out again through console.Table, which goft test itself prints through, so
// a Japanese sample lines up the way the real output does.
func realign(text string) string {
	sep := regexp.MustCompile(` {2,}`)
	var tab console.Table
	for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		tab.Row(sep.Split(strings.TrimRight(line, " "), -1)...)
	}
	var b strings.Builder
	_, _ = tab.WriteTo(&b)
	return b.String()
}

func listNames(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

func containsTemp(names []string) bool {
	for _, n := range names {
		if strings.HasSuffix(n, ".goft.tmp") {
			return true
		}
	}
	return false
}

// TestGenerateLocalSample writes the output quoted in docs/local-copy.md: a
// copy between two directories on this machine, which needs no server at all.
func TestGenerateLocalSample(t *testing.T) {
	out := os.Getenv("GOFT_LOG_SAMPLE")
	if out == "" {
		t.Skip("set GOFT_LOG_SAMPLE to the output directory")
	}
	sampleLanguage(t)

	src := t.TempDir()
	dst := t.TempDir()
	logFile := filepath.Join(t.TempDir(), "local-copy.log")

	for name, body := range map[string]string{
		"invoice_202608_01.csv":         strings.Repeat("id,amount\n1,1200\n", 50000),
		"2026-08/invoice_202608_02.csv": "id,amount\n2,980\n",
	} {
		p := filepath.Join(src, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	cfg := filepath.Join(t.TempDir(), "goft.yaml")
	body := fmt.Sprintf(`
name: invoice-archive
local:
  path: %s
remote:
  protocol: local
  path: %s
recursive: true
include: ["*.csv"]
stable_duration: 3s
workers: 2
verify: hash
on_exists: skip
log:
  path: %s
  level: info
`, src, dst, logFile)
	if err := os.WriteFile(cfg, []byte(jobYAML(body)), 0o600); err != nil {
		t.Fatal(err)
	}

	clean := func(s string) string {
		s = strings.ReplaceAll(s, src, "/data/out/invoice")
		s = strings.ReplaceAll(s, dst, "/backup/invoice")
		s = strings.ReplaceAll(s, cfg, "/etc/goft/goft.yaml")
		s = strings.ReplaceAll(s, logFile, "/var/log/goft/invoice-archive.log")
		return s
	}
	save := func(name, body string, align bool) {
		body = clean(body)
		if align {
			body = realign(body)
		}
		if err := os.WriteFile(filepath.Join(out, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var testOut bytes.Buffer
	resetFlags()
	rootCmd.SetArgs([]string{"test", "-c", cfg})
	rootCmd.SetOut(&testOut)
	Execute()
	save("local-test.txt", testOut.String(), true)

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	saved := os.Stdout
	os.Stdout = w
	done := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	resetFlags()
	rootCmd.SetArgs(runJobArgs(t, cfg, "send", "--console"))
	rootCmd.SetOut(os.Stdout)
	Execute()
	w.Close()
	os.Stdout = saved
	save("local-send.txt", <-done, false)

	log, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	save("local-copy.log", string(log), false)
}

// TestGeneratePruningSample writes the records quoted in the empty-directory
// section of docs/transfer-lifecycle.md.
func TestGeneratePruningSample(t *testing.T) {
	out := os.Getenv("GOFT_LOG_SAMPLE")
	if out == "" {
		t.Skip("set GOFT_LOG_SAMPLE to the output directory")
	}

	src := t.TempDir()
	dst := t.TempDir()
	logFile := filepath.Join(t.TempDir(), "invoice-archive.log")

	for _, name := range []string{"2026-08/day-01/invoice_01.csv", "2026-08/day-01/invoice_02.csv"} {
		p := filepath.Join(src, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("id,amount\n1,1200\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	cfg := filepath.Join(t.TempDir(), "goft.yaml")
	body := fmt.Sprintf(`
name: invoice-archive
local:
  path: %s
remote:
  protocol: local
  path: %s
recursive: true
include: ["*.csv"]
stable_duration: 1s
workers: 1
verify: hash
on_exists: skip
post_action: delete
remove_empty_dirs: true
log:
  path: %s
  level: info
`, src, dst, logFile)
	if err := os.WriteFile(cfg, []byte(jobYAML(body)), 0o600); err != nil {
		t.Fatal(err)
	}

	resetFlags()
	rootCmd.SetArgs(runJobArgs(t, cfg, "send", "--no-console"))
	rootCmd.SetOut(os.Stdout)
	Execute()

	log, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(log), src, "/data/out/invoice")
	text = strings.ReplaceAll(text, dst, "/backup/invoice")
	text = strings.ReplaceAll(text, cfg, "/etc/goft/goft.yaml")
	text = strings.ReplaceAll(text, logFile, "/var/log/goft/invoice-archive.log")
	if err := os.WriteFile(filepath.Join(out, "pruning.log"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestGenerateAgentSample writes the `goft test` output quoted in
// docs/ssh-agent.md: a job that signs in with nothing but a key in the agent, a
// job that names its key and lets the agent unlock it, and an agent that is
// not there. Like the others it is skipped unless GOFT_LOG_SAMPLE names an
// output directory.
func TestGenerateAgentSample(t *testing.T) {
	out := os.Getenv("GOFT_LOG_SAMPLE")
	if out == "" {
		t.Skip("set GOFT_LOG_SAMPLE to the output directory")
	}
	sampleLanguage(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, other, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	// The job's own key, passphrase protected, as a key kept on disk should be.
	keyFile := filepath.Join(t.TempDir(), "id_invoice")
	block, err := ssh.MarshalPrivateKeyWithPassphrase(priv, "", []byte("not written anywhere"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}

	localDir, remoteDir := t.TempDir(), t.TempDir()
	remote := sftptest.Start(t, remoteDir, sshPub)
	sock := sftptest.StartAgent(t, priv, other)
	gone := filepath.Join(t.TempDir(), "agent.sock")

	run := func(name, auth string) {
		body := fmt.Sprintf(`
name: invoice-upload
local:
  path: %s
remote:
  protocol: sftp
  host: %s
  port: %d
  user: %s
  known_hosts: %s
  path: %s
  use_ssh_config: false
%sstable_duration: 3s
`, localDir, remote.Host, remote.Port, remote.User, remote.KnownHosts, remoteDir, auth)
		cfg := filepath.Join(t.TempDir(), "goft.yaml")
		if err := os.WriteFile(cfg, []byte(jobYAML(body)), 0o600); err != nil {
			t.Fatal(err)
		}

		var buf bytes.Buffer
		resetFlags()
		rootCmd.SetArgs([]string{"test", "-c", cfg})
		rootCmd.SetOut(&buf)
		Execute()
		rootCmd.SetOut(os.Stdout)

		text := buf.String()
		for from, to := range map[string]string{
			sock:        "/run/user/1000/ssh-agent.sock",
			gone:        "/run/user/1000/ssh-agent.sock",
			keyFile:     "/home/svc-transfer/.ssh/id_invoice",
			localDir:    "/data/out/invoice",
			remoteDir:   "/upload/invoice",
			remote.Host: "invoice-sftp",
			"tester":    "uploader",
		} {
			text = strings.ReplaceAll(text, from, to)
		}
		text = regexp.MustCompile(`invoice-sftp:\d+`).ReplaceAllString(text, "invoice-sftp:22")
		text = regexp.MustCompile(`port = \d+`).ReplaceAllString(text, "port = 22")
		text = regexp.MustCompile(`/tmp/[^\s]*?/known_hosts`).
			ReplaceAllString(text, "/home/svc-transfer/.ssh/known_hosts")
		text = regexp.MustCompile(`/tmp/[^\s]*?/goft\.yaml`).
			ReplaceAllString(text, "/etc/goft/goft.yaml")
		if err := os.WriteFile(filepath.Join(out, name), []byte(realign(text)), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("SSH_AUTH_SOCK", sock)
	run("agent-test.txt", "")
	run("agent-private-key.txt", "  private_key: "+keyFile+"\n")
	t.Setenv("SSH_AUTH_SOCK", gone)
	run("agent-unreachable.txt", "  password: secret\n")
}

// schemaSample is the configuration docs/schema.md shows goft refusing. The
// page quotes it as it is here, so the line numbers in the output match.
const schemaSample = `# goft.yaml, with five mistakes
jobs:
  - name: invoice-upload
    direction: send
    local:
      path: /data/out/invoice
    remote:
      protocol: sftp
      host: invoice-sftp
      path: /upload/invoice
      port: "22"
    include: "*.csv"
    poll_interval: 5
    post_acton: move
    move_to: /data/done/invoice
    log:
      level: INFO
`

// TestGenerateSchemaSample writes what goft says about schemaSample, quoted in
// docs/schema.md.
func TestGenerateSchemaSample(t *testing.T) {
	out := os.Getenv("GOFT_LOG_SAMPLE")
	if out == "" {
		t.Skip("set GOFT_LOG_SAMPLE to the output directory")
	}
	sampleLanguage(t)

	cfg := filepath.Join(t.TempDir(), "goft.yaml")
	if err := os.WriteFile(cfg, []byte(schemaSample), 0o600); err != nil {
		t.Fatal(err)
	}
	stderr := captureFile(t, &os.Stderr, func() {
		resetFlags()
		rootCmd.SetArgs([]string{"jobs", "-c", cfg})
		if code := Execute(); code != 2 {
			t.Errorf("exit %d, want 2", code)
		}
	})
	body := strings.ReplaceAll(stderr, cfg, "/etc/goft/goft.yaml")
	if err := os.WriteFile(filepath.Join(out, "schema-errors.txt"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestDocumentedCycleIDsAreULIDsOfTheirCycle checks the cycle_id of every log
// record the pages under docs quote: a ULID whose time is when its cycle
// started, so no later than any record it carries, and not long before.
func TestDocumentedCycleIDsAreULIDsOfTheirCycle(t *testing.T) {
	pages, err := filepath.Glob(filepath.Join("..", "docs", "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, page := range pages {
		raw, err := os.ReadFile(page)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(raw), "\n") {
			var r struct {
				Time    time.Time `json:"time"`
				CycleID string    `json:"cycle_id"`
			}
			if !strings.HasPrefix(line, "{") || json.Unmarshal([]byte(line), &r) != nil || r.CycleID == "" {
				continue
			}
			checked++
			id, err := ulid.ParseStrict(r.CycleID)
			if err != nil {
				t.Errorf("%s:%d: cycle_id %q is not a ULID: %v", page, i+1, r.CycleID, err)
				continue
			}
			if started := id.Timestamp(); started.After(r.Time) || r.Time.Sub(started) > time.Minute {
				t.Errorf("%s:%d: cycle_id %s says its cycle started at %v, which does not fit a record at %v",
					page, i+1, r.CycleID, started, r.Time)
			}
		}
	}
	if checked < 50 {
		t.Errorf("checked only %d records; the search is not finding them", checked)
	}
}

// TestGenerateSyncSample writes the output quoted in docs/sync.md: goft test
// for a job keeping a copy in step, a dry run of it, the run itself and its
// log, a second run with nothing to do, and a run that would delete more than
// max_delete allows. Like the others it is skipped unless GOFT_LOG_SAMPLE
// names an output directory.
func TestGenerateSyncSample(t *testing.T) {
	out := os.Getenv("GOFT_LOG_SAMPLE")
	if out == "" {
		t.Skip("set GOFT_LOG_SAMPLE to the output directory")
	}
	sampleLanguage(t)

	src := t.TempDir()
	dst := t.TempDir()
	remote := sftptest.Start(t, dst)
	logFile := filepath.Join(t.TempDir(), "invoice-mirror.log")
	then := time.Date(2026, time.August, 1, 9, 30, 0, 0, time.Local)
	write := func(dir, name, body string, mt time.Time) {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	// 01 was corrected after it was copied, 02 is as it was, 03 is new.
	write(src, "invoice_202608_01.csv", "id,amount\n1,1250\n", then.Add(26*time.Hour))
	write(src, "invoice_202608_02.csv", "id,amount\n2,980\n", then)
	write(src, "2026-08/invoice_202608_03.csv", "id,amount\n3,4100\n", then.Add(48*time.Hour))
	write(dst, "invoice_202608_01.csv", "id,amount\n1,1200\n", then)
	write(dst, "invoice_202608_02.csv", "id,amount\n2,980\n", then)
	// What the source no longer has.
	write(dst, "invoice_202607_31.csv", "id,amount\n31,700\n", then.Add(-24*time.Hour))
	write(dst, "2026-07/invoice_202607_30.csv", "id,amount\n30,650\n", then.Add(-48*time.Hour))

	cfg := filepath.Join(t.TempDir(), "goft.yaml")
	config := func(maxDelete int) {
		body := fmt.Sprintf(`
name: invoice-mirror
local:
  path: %s
remote:
  protocol: sftp
  host: %s
  port: %d
  user: %s
  password: %s
  known_hosts: %s
  path: %s
  use_ssh_config: false
recursive: true
include: ["*.csv"]
stable_duration: 1s
verify: hash
on_exists: update
delete_extraneous: true
max_delete: %d
log:
  path: %s
  level: info
`, src, remote.Host, remote.Port, remote.User, string(remote.Password),
			remote.KnownHosts, dst, maxDelete, logFile)
		if err := os.WriteFile(cfg, []byte(jobYAML(body)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	config(100)

	clean := func(s string) string {
		s = strings.ReplaceAll(s, src, "/data/out/invoice")
		s = strings.ReplaceAll(s, dst, "/backup/invoice")
		s = strings.ReplaceAll(s, remote.Host, "backup-sftp")
		s = regexp.MustCompile(`backup-sftp:\d+`).ReplaceAllString(s, "backup-sftp:22")
		s = regexp.MustCompile(`(?m)^(port +)\d+`).ReplaceAllString(s, "${1}22")
		s = regexp.MustCompile(`port = \d+`).ReplaceAllString(s, "port = 22")
		s = regexp.MustCompile(`"port":\d+`).ReplaceAllString(s, `"port":22`)
		s = strings.ReplaceAll(s, "tester", "mirror")
		s = regexp.MustCompile(`/tmp/[^\s"]*?/known_hosts`).
			ReplaceAllString(s, "/home/svc-transfer/.ssh/known_hosts")
		s = strings.ReplaceAll(s, cfg, "/etc/goft/goft.yaml")
		s = strings.ReplaceAll(s, logFile, "/var/log/goft/invoice-mirror.log")
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			s = strings.ReplaceAll(s, home, "/home/svc-transfer")
		}
		return s
	}
	save := func(name, body string, align bool) {
		body = clean(body)
		if align {
			body = realign(body)
		}
		if err := os.WriteFile(filepath.Join(out, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	console := func(args ...string) string {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		saved := os.Stdout
		os.Stdout = w
		done := make(chan string, 1)
		go func() {
			b, _ := io.ReadAll(r)
			done <- string(b)
		}()
		resetFlags()
		rootCmd.SetArgs(runJobArgs(t, cfg, "send", append([]string{"--console"}, args...)...))
		rootCmd.SetOut(os.Stdout)
		Execute()
		w.Close()
		os.Stdout = saved
		return <-done
	}
	readLog := func() string {
		b, err := os.ReadFile(logFile)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(logFile, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	var testOut bytes.Buffer
	resetFlags()
	rootCmd.SetArgs([]string{"test", "-c", cfg})
	rootCmd.SetOut(&testOut)
	Execute()
	save("sync-test.txt", testOut.String(), true)

	save("sync-dry-run.txt", console("--dry-run"), false)
	readLog()
	save("sync-send.txt", console(), false)
	save("sync.log", readLog(), false)
	save("sync-again.txt", console(), false)
	readLog()

	for i := 1; i <= 3; i++ {
		write(dst, fmt.Sprintf("stray_%d.csv", i), "x\n", then)
	}
	config(2)
	save("sync-refused.txt", console(), false)
	save("sync-refused.log", readLog(), false)
}
