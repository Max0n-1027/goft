package fsys

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Max0n-1027/goft/internal/config"
	"github.com/Max0n-1027/goft/internal/ftptest"
)

// tlsModes are the two ways an ftps server speaks TLS, which every test of
// what happens over the connection runs against.
var tlsModes = []struct {
	name string
	mode ftptest.TLSMode
}{
	{"explicit", ftptest.ExplicitTLS},
	{"implicit", ftptest.ImplicitTLS},
}

func TestFTPSConformance(t *testing.T) {
	for _, m := range tlsModes {
		t.Run(m.name, func(t *testing.T) {
			remote, _ := ftptest.StartTLS(t, t.TempDir(), m.mode)
			runFSConformance(t, func(t *testing.T) FS {
				f, err := NewRemote(context.Background(), remote)
				if err != nil {
					t.Fatal(err)
				}
				return f
			})
		})
	}
}

func TestFTPSConformanceUnderTheGuard(t *testing.T) {
	remote, _ := ftptest.StartTLS(t, t.TempDir(), ftptest.ExplicitTLS)
	remote.IOTimeout = 5 * time.Second
	runFSConformance(t, func(t *testing.T) FS {
		f, err := NewRemote(context.Background(), remote)
		if err != nil {
			t.Fatal(err)
		}
		return f
	})
}

// dialFTPS opens an ftps connection to a server rooted at a fresh directory.
func dialFTPS(t *testing.T, mode ftptest.TLSMode) (FS, string, *ftptest.Handshakes) {
	t.Helper()
	root := t.TempDir()
	remote, hs := ftptest.StartTLS(t, root, mode)
	f, err := NewRemote(context.Background(), remote)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f, root, hs
}

func TestFTPSDataConnectionsResumeTheControlSession(t *testing.T) {
	// vsftpd, FileZilla Server and ProFTPD refuse a data connection that does
	// not resume the control connection's TLS session. The test server takes
	// one either way, so what it saw is counted instead.
	for _, m := range tlsModes {
		t.Run(m.name, func(t *testing.T) {
			f, _, hs := dialFTPS(t, m.mode)
			ctx := context.Background()

			if _, err := f.Write(ctx, "a.txt", strings.NewReader("payload")); err != nil {
				t.Fatal(err)
			}
			rc, err := f.Open(ctx, "a.txt")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := io.ReadAll(rc); err != nil {
				t.Fatal(err)
			}
			rc.Close()
			if _, err := f.List(ctx, ""); err != nil {
				t.Fatal(err)
			}

			// One full handshake for the control connection, and one resumed
			// for each of the three data connections.
			total, resumed := hs.Counts()
			if total != 4 || resumed != 3 {
				t.Errorf("%d handshakes, %d resumed; want 4, 3 of them resumed", total, resumed)
			}
		})
	}
}

func TestFTPSSendsAnEmptyFile(t *testing.T) {
	// Nothing is written to the data connection of an empty file, and the
	// handshake waits for the first write: it has to be made to happen, or
	// the server sees the connection close before TLS ever started.
	for _, m := range tlsModes {
		t.Run(m.name, func(t *testing.T) {
			f, root, _ := dialFTPS(t, m.mode)
			if _, err := f.Write(context.Background(), "empty.txt", strings.NewReader("")); err != nil {
				t.Fatal(err)
			}
			fi, err := os.Stat(filepath.Join(root, "empty.txt"))
			if err != nil {
				t.Fatal(err)
			}
			if fi.Size() != 0 {
				t.Errorf("size = %d, want 0", fi.Size())
			}
		})
	}
}

func TestFTPSUploadReachesASlowServerWhole(t *testing.T) {
	// vsftpd answered every upload past a few dozen KiB with 426 "Failure
	// reading network stream". Its session tickets, sent once the handshake is
	// over, lay unread on the data connection of the upload, and closing a
	// socket with data unread in it resets the connection, throwing away what
	// had not been sent yet: the end of the file. This server sends its
	// tickets as late, and its slow disk keeps the end of the file on its way
	// as a network does.
	for _, m := range tlsModes {
		t.Run(m.name, func(t *testing.T) {
			root := t.TempDir()
			remote := ftptest.StartTLSSlowDisk(t, root, m.mode, time.Millisecond)
			f, err := NewRemote(context.Background(), remote)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()

			payload := make([]byte, 4<<20)
			for i := range payload {
				payload[i] = byte(i % 251)
			}
			n, err := f.Write(context.Background(), "big.dat", bytes.NewReader(payload))
			if err != nil || n != int64(len(payload)) {
				t.Fatalf("Write = %d, %v; want %d bytes sent", n, err, len(payload))
			}
			got, err := os.ReadFile(filepath.Join(root, "big.dat"))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, payload) {
				t.Errorf("the server holds %d bytes that are not the %d sent", len(got), len(payload))
			}
		})
	}
}

func TestFTPSDescribesItselfAsFTPS(t *testing.T) {
	f, _, _ := dialFTPS(t, ftptest.ExplicitTLS)
	if got := f.Describe(); !strings.HasPrefix(got, "ftps://127.0.0.1:") {
		t.Errorf("Describe = %q, want ftps://127.0.0.1:<port>/", got)
	}
}

func TestFTPSRefusesACertificateItCannotTrust(t *testing.T) {
	for _, tc := range []struct {
		name   string
		caFile func(t *testing.T) string
		hint   string
	}{
		// The system's CAs never signed the test server's certificate, any
		// more than they signed one from a company's own CA.
		{"system CAs", func(*testing.T) string { return "" }, "set remote.ca_file"},
		{"another CA", ftptest.UnrelatedCAFile, "no CA in remote.ca_file"},
	} {
		for _, m := range tlsModes {
			t.Run(tc.name+"/"+m.name, func(t *testing.T) {
				remote, _ := ftptest.StartTLS(t, t.TempDir(), m.mode)
				remote.CAFile = tc.caFile(t)

				_, err := NewRemote(context.Background(), remote)
				var unknown x509.UnknownAuthorityError
				if !errors.As(err, &unknown) {
					t.Fatalf("error = %v, want the certificate's signer to be unknown", err)
				}
				if !strings.Contains(err.Error(), tc.hint) {
					t.Errorf("error = %v, want it to say %q", err, tc.hint)
				}
			})
		}
	}
}

func TestFTPSRefusesACertificateForAnotherName(t *testing.T) {
	// The certificate names 127.0.0.1; reached as localhost, the server has
	// not proved it is the one the job meant.
	remote, _ := ftptest.StartTLS(t, t.TempDir(), ftptest.ExplicitTLS)
	remote.Host = "localhost"

	_, err := NewRemote(context.Background(), remote)
	var wrongName x509.HostnameError
	if !errors.As(err, &wrongName) {
		t.Fatalf("error = %v, want the certificate refused for the wrong name", err)
	}
}

func TestFTPSWillNotLogInWithoutTLS(t *testing.T) {
	// A server that does not take AUTH TLS, or does not speak TLS at all, gets
	// no password: an ftps job never falls back to sending it in the clear.
	for _, implicit := range []bool{false, true} {
		t.Run("implicit="+strconv.FormatBool(implicit), func(t *testing.T) {
			remote := ftptest.Start(t, t.TempDir())
			remote.Protocol = config.ProtocolFTPS
			remote.ImplicitTLS = implicit
			remote.ConnectTimeout = 5 * time.Second

			f, err := NewRemote(context.Background(), remote)
			if err == nil {
				f.Close()
				t.Fatal("connected to a server that offers no TLS")
			}
			if !strings.Contains(err.Error(), "dial") {
				t.Errorf("error = %v, want it to fail before logging in", err)
			}
		})
	}
}

func TestFTPSCAFileThatCannotBeUsed(t *testing.T) {
	dir := t.TempDir()
	notPEM := filepath.Join(dir, "ca.der")
	if err := os.WriteFile(notPEM, []byte("not a certificate"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, path, want string
	}{
		{"missing", filepath.Join(dir, "missing.pem"), "remote.ca_file"},
		{"not PEM", notPEM, "holds no PEM certificate"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			remote, _ := ftptest.StartTLS(t, t.TempDir(), ftptest.ExplicitTLS)
			remote.CAFile = tc.path
			_, err := NewRemote(context.Background(), remote)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want it to say %q", err, tc.want)
			}
		})
	}
}

func TestFTPSStalledControlConnectionIsAbandoned(t *testing.T) {
	// Dropping a stalled connection has to work under TLS too, where closing
	// the TLS connection would first try to say goodbye over the stalled one.
	remote, _ := ftptest.StartTLS(t, t.TempDir(), ftptest.ExplicitTLS)
	r, p := throughProxy(t, remote, 0)
	fs, err := NewRemote(context.Background(), r)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer fs.Close()

	p.Freeze()
	err = within(t, func() error { _, err := fs.List(context.Background(), ""); return err })
	if !errors.Is(err, ErrStalled) {
		t.Fatalf("List = %v, want ErrStalled", err)
	}
}

func TestFTPSConnectionOutlivesItsConnectTimeout(t *testing.T) {
	for _, m := range tlsModes {
		t.Run(m.name, func(t *testing.T) {
			remote, _ := ftptest.StartTLS(t, t.TempDir(), m.mode)
			checkOutlivesConnectTimeout(t, remote)
		})
	}
}

func TestResolveFTPSShowsHowItIsEncrypted(t *testing.T) {
	off := false
	for _, tc := range []struct {
		name string
		r    config.Remote
		want map[string]string
	}{
		{"explicit", config.Remote{Protocol: config.ProtocolFTPS, Host: "h"},
			map[string]string{"port": "21 default", "implicit_tls": "false default"}},
		{"implicit", config.Remote{Protocol: config.ProtocolFTPS, Host: "h", ImplicitTLS: true, CAFile: "/etc/goft/ca.pem"},
			map[string]string{"port": "990 default", "implicit_tls": "true yaml", "ca_file": "/etc/goft/ca.pem yaml"}},
		{"implicit on its own port", config.Remote{Protocol: config.ProtocolFTPS, Host: "h", Port: 2990, ImplicitTLS: true},
			map[string]string{"port": "2990 yaml"}},
		// Plain ftp has no TLS to describe.
		{"ftp", config.Remote{Protocol: config.ProtocolFTP, Host: "h"},
			map[string]string{"port": "21 default", "implicit_tls": "", "ca_file": ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.r.UseNetrc, tc.r.UseCredentialManager = &off, &off
			res, err := Resolve(tc.r)
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]string{}
			for _, tr := range res.Trace {
				got[tr.Field] = tr.Value + " " + tr.Source
			}
			for field, want := range tc.want {
				if got[field] != want {
					t.Errorf("%s = %q, want %q", field, got[field], want)
				}
			}
		})
	}
}

func TestResolveFTPSFillsCredentialsFromNetrc(t *testing.T) {
	// An ftps server is an ftp server, and its account is in the same file.
	p := writeNetrc(t, "machine ftp.example.com login alice password s3cret\n", 0o600)
	res, err := Resolve(config.Remote{Protocol: config.ProtocolFTPS, Host: "ftp.example.com", NetrcFile: p})
	if err != nil {
		t.Fatal(err)
	}
	if res.User != "alice" || string(res.Password) != "s3cret" {
		t.Errorf("resolved user=%q password set=%v, want them taken from netrc", res.User, res.Password.IsSet())
	}
}

func TestFTPSTrustsASelfSignedCertificateNamedInCAFile(t *testing.T) {
	// A server set up without a CA presents a certificate that signed
	// itself. Named in ca_file, it is trusted like a CA's, and only for the
	// name it carries.
	remote := ftptest.StartTLSSelfSigned(t, t.TempDir(), ftptest.ExplicitTLS)
	f, err := NewRemote(context.Background(), remote)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	f.Close()

	remote.Host = "localhost"
	if _, err := NewRemote(context.Background(), remote); err == nil {
		t.Error("connected as localhost to a server whose certificate names 127.0.0.1")
	}
}
