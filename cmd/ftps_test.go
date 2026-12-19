package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Max0n-1027/goft/internal/ftptest"
)

// newFTPSScenario is newScenario's setup with an ftps server in place of the
// sftp one.
func newFTPSScenario(t *testing.T, mode ftptest.TLSMode) *scenario {
	t.Helper()
	s := &scenario{t: t, localDir: t.TempDir(), remoteDir: t.TempDir()}
	remote, _ := ftptest.StartTLS(t, s.remoteDir, mode)

	body := fmt.Sprintf(`
name: e2e
local:
  path: %s
remote:
  protocol: ftps
  host: %s
  port: %d
  implicit_tls: %t
  ca_file: %s
  user: %s
  password: %s
  path: /
  use_netrc: false
stable_duration: 0s
verify: hash
log:
  level: info
`, s.localDir, remote.Host, remote.Port, remote.ImplicitTLS, remote.CAFile,
		remote.User, string(remote.Password))

	s.cfgPath = filepath.Join(t.TempDir(), "goft.yaml")
	if err := os.WriteFile(s.cfgPath, []byte(jobYAML(body)), 0o600); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestFTPSJobSendsReceivesAndIsTested(t *testing.T) {
	for _, tc := range []struct {
		name     string
		mode     ftptest.TLSMode
		implicit string
	}{
		{"explicit", ftptest.ExplicitTLS, "false"},
		{"implicit", ftptest.ImplicitTLS, "true"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newFTPSScenario(t, tc.mode)

			s.writeLocal("invoice.csv", "id,amount\n1,100\n")
			if code := s.send("--no-console"); code != 0 {
				t.Fatalf("send: exit code = %d, want 0", code)
			}
			if got := s.readRemote("invoice.csv"); got != "id,amount\n1,100\n" {
				t.Errorf("remote content = %q", got)
			}

			s.writeRemote("report.csv", "downloaded\n")
			if code := s.recv("--no-console"); code != 0 {
				t.Fatalf("recv: exit code = %d, want 0", code)
			}
			if got := s.readLocal("report.csv"); got != "downloaded\n" {
				t.Errorf("local content = %q", got)
			}

			// goft test shows how the connection is encrypted, the first
			// thing to look at when the handshake fails.
			out, code := testOutput(t, s.cfgPath)
			if code != 0 {
				t.Fatalf("test: exit code = %d, want 0\n%s", code, out)
			}
			for _, want := range []string{"implicit_tls", tc.implicit, "ca_file", "connect", "recv (list)"} {
				if !strings.Contains(out, want) {
					t.Errorf("goft test does not mention %q:\n%s", want, out)
				}
			}
		})
	}
}

func TestFTPSJobWithoutTheCAFailsItsTest(t *testing.T) {
	s := newFTPSScenario(t, ftptest.ExplicitTLS)
	s.edit("  ca_file:", "  # ca_file:")

	out, code := testOutput(t, s.cfgPath)
	if code == 0 {
		t.Fatalf("goft test passed a server whose certificate nothing here trusts:\n%s", out)
	}
	if !strings.Contains(out, "remote.ca_file") {
		t.Errorf("goft test does not point at remote.ca_file:\n%s", out)
	}
}
