// Package ftptest starts an FTP server backed by a real directory, so that
// tests can exercise the ftp client end to end without an external service.
// The same server speaks FTPS, explicit or implicit, for the ftps client.
//
// The client implementation carries more protocol-specific reasoning than the
// others — a stat command that does not exist, one directory created at a
// time, replies that have to be classified as transient or permanent — which
// is exactly the code that benefits from being run rather than read.
//
// It is not a substitute for a real server. Two behaviours goft defends
// against are this server's opposite: it errors on LIST of a missing path
// where vsftpd returns an empty listing, and it accepts DELE on a directory
// where vsftpd requires RMD. Those defences are only exercised by the live
// suite in fsys, pointed at a real server through the GOFT_LIVE_* variables.
package ftptest

import (
	"crypto/tls"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	ftpserver "github.com/fclairamb/ftpserverlib"
	"github.com/spf13/afero"

	"github.com/Max0n-1027/goft/internal/config"
)

const (
	testUser     = "tester"
	testPassword = "secret"
)

// Start runs a server rooted at dir on localhost and returns the remote
// configuration needed to reach it. The server stops with the test.
func Start(t *testing.T, root string) config.Remote {
	t.Helper()
	return start(t, &driver{root: root, required: ftpserver.ClearOrEncrypted})
}

// Plain describes what a server started by [StartPlain] leaves out, to answer
// as a plainer server does.
type Plain struct {
	// NoMLSx leaves out MLSD and MLST, as vsftpd does: a listing then gives a
	// file's time to the minute, or only the day for an older file, and only
	// MDTM gives it to the second.
	NoMLSx bool
	// NoMFMT leaves out MFMT. This server does not take MDTM given a time,
	// which vsftpd does, so nothing then sets a file's time.
	NoMFMT bool
}

// StartPlain is [Start] with the features p says left out.
func StartPlain(t *testing.T, root string, p Plain) config.Remote {
	t.Helper()
	return start(t, &driver{root: root, required: ftpserver.ClearOrEncrypted, plain: p})
}

// Faults is what a server started by [StartFaulty] does wrong. Names are
// absolute paths on the server, as "/a.csv".
type Faults struct {
	// RefuseRemove answers DELE and RMD of everything with 550, which is also
	// what a server says of a file that is not there.
	RefuseRemove bool
	// RefuseList is a directory the server answers 550 for when asked to list
	// it, although it is there.
	RefuseList string
	// CutDownload ends the first download after this many bytes, and says so
	// only in the reply that follows the data. Zero cuts nothing.
	CutDownload int64
	// ListAs gives entries of a listing another name, by the name they have.
	ListAs map[string]string
}

// StartFaulty is [StartPlain] with a server that goes wrong as f says.
func StartFaulty(t *testing.T, root string, p Plain, f Faults) config.Remote {
	t.Helper()
	return start(t, &driver{
		root: root, required: ftpserver.ClearOrEncrypted, plain: p,
		faults: &f, cut: &atomic.Bool{},
	})
}

// TLSMode is how a server started by [StartTLS] speaks TLS.
type TLSMode int

const (
	// ExplicitTLS takes AUTH TLS on the FTP port, and logs nobody in before
	// it.
	ExplicitTLS TLSMode = iota
	// ImplicitTLS speaks TLS from the first byte.
	ImplicitTLS
)

// StartTLS runs a server like [Start]'s that will only talk over TLS, on the
// control connection and on every data connection, the way a server set up
// for FTPS in earnest does.
//
// The remote it returns has protocol ftps and a ca_file holding the CA that
// signed the server's certificate, which names 127.0.0.1 and nothing else. The
// handshakes it returns count what the server saw.
func StartTLS(t *testing.T, root string, mode TLSMode) (config.Remote, *Handshakes) {
	t.Helper()
	ca := newCA(t)
	return startTLS(t, &driver{root: root}, mode, ca.issue(t, "127.0.0.1"), ca.file(t))
}

// StartTLSSlowDisk is [StartTLS] with a disk that takes delay over every write,
// and session tickets sent as OpenSSL sends them, which [lateTickets] explains.
//
// A client uploading to it gets ahead of the server, so the end of a file is
// still on its way when the client has handed over its last byte, as it is
// over any real network. And the server's tickets lie unread on the client's
// side of the connection, as vsftpd's do.
func StartTLSSlowDisk(t *testing.T, root string, mode TLSMode, delay time.Duration) config.Remote {
	t.Helper()
	ca := newCA(t)
	d := &driver{root: root, writeDelay: delay, lateTickets: true}
	r, _ := startTLS(t, d, mode, ca.issue(t, "127.0.0.1"), ca.file(t))
	return r
}

// StartTLSSelfSigned is [StartTLS] with a certificate that signed itself, as
// a server set up without a CA presents. The remote's ca_file holds that
// certificate.
func StartTLSSelfSigned(t *testing.T, root string, mode TLSMode) config.Remote {
	t.Helper()
	cert, file := selfSigned(t, "127.0.0.1")
	r, _ := startTLS(t, &driver{root: root}, mode, cert, file)
	return r
}

// startTLS runs d with a TLS configuration presenting cert, and returns a
// remote that trusts caFile.
func startTLS(t *testing.T, d *driver, mode TLSMode, cert tls.Certificate, caFile string) (config.Remote, *Handshakes) {
	t.Helper()
	hs := &Handshakes{}
	conf := &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
		// Called for every handshake, resumed ones included.
		VerifyConnection: func(cs tls.ConnectionState) error {
			hs.record(cs.DidResume)
			return nil
		},
	}
	if d.lateTickets {
		lateTickets(conf)
	}
	d.tls, d.required = conf, ftpserver.MandatoryEncryption
	if mode == ImplicitTLS {
		d.required = ftpserver.ImplicitEncryption
	}
	r := start(t, d)
	r.Protocol = config.ProtocolFTPS
	r.ImplicitTLS = mode == ImplicitTLS
	r.CAFile = caFile
	return r, hs
}

// lateTickets has conf send the session tickets of TLS 1.3 after the client
// has finished its side of the handshake, which is when OpenSSL sends them, and
// so vsftpd, ProFTPD and most other servers. They then arrive while the client
// is busy with something else, an upload for one.
//
// Go sends them that late only after a full handshake in which it asked for a
// client certificate, so the server asks for one, which goft never offers, and
// resumes no session.
func lateTickets(conf *tls.Config) {
	conf.ClientAuth = tls.RequestClientCert
	conf.UnwrapSession = func([]byte, tls.ConnectionState) (*tls.SessionState, error) {
		return nil, nil
	}
}

// UnrelatedCAFile writes the certificate of a CA that signed nothing a server
// here presents and returns its path, for showing that trusting the wrong CA
// is no better than trusting none.
func UnrelatedCAFile(t *testing.T) string {
	t.Helper()
	return newCA(t).file(t)
}

// Handshakes counts the TLS handshakes a server has completed, and how many of
// them resumed an earlier session rather than starting a new one.
type Handshakes struct {
	mu      sync.Mutex
	total   int
	resumed int
}

func (h *Handshakes) record(resumed bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.total++
	if resumed {
		h.resumed++
	}
}

// Counts returns how many handshakes there have been, and how many of them
// were resumed.
func (h *Handshakes) Counts() (total, resumed int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.total, h.resumed
}

// start runs d on a port of its own, speaking TLS as d.required says.
func start(t *testing.T, d *driver) config.Remote {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if d.required == ftpserver.ImplicitEncryption {
		// The library only wraps a listener it opens itself.
		ln = tls.NewListener(ln, d.tls)
	}
	d.listener = ln

	server := ftpserver.NewFtpServer(d)
	// The server's own chatter would drown the test output.
	server.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := server.Listen(); err != nil {
		t.Fatalf("start ftp server: %v", err)
	}
	go func() {
		// Serve returns when the listener closes, which is the normal way this
		// server ends.
		_ = server.Serve()
	}()
	t.Cleanup(func() { _ = server.Stop() })

	off := false
	return config.Remote{
		Protocol: config.ProtocolFTP,
		Host:     "127.0.0.1",
		Port:     port,
		User:     testUser,
		Password: config.Secret(testPassword),
		Path:     "/",
		UseNetrc: &off,
	}
}

// driver serves one directory to one hard-coded account.
type driver struct {
	root     string
	listener net.Listener
	// tls is handed out for every connection rather than made afresh, since
	// a session can only be resumed under the configuration that issued it.
	tls      *tls.Config
	required ftpserver.TLSRequirement
	// writeDelay is how long every write to a file takes, on top of the disk.
	writeDelay time.Duration
	// lateTickets has tls send its session tickets late; see [lateTickets].
	lateTickets bool
	// plain leaves features out; see [Plain].
	plain Plain
	// faults has the server go wrong, and cut notes that it has cut the one
	// download it was to cut; see [Faults].
	faults *Faults
	cut    *atomic.Bool
}

func (d *driver) GetSettings() (*ftpserver.Settings, error) {
	return &ftpserver.Settings{
		Listener:   d.listener,
		PublicHost: "127.0.0.1",
		// Passive mode is what the client uses, and the tests run on one host,
		// so any free port will do.
		PassiveTransferPortRange: nil,
		TLSRequired:              d.required,
		DisableMLSD:              d.plain.NoMLSx,
		DisableMLST:              d.plain.NoMLSx,
		DisableMFMT:              d.plain.NoMFMT,
	}, nil
}

func (d *driver) ClientConnected(ftpserver.ClientContext) (string, error) {
	return "goft test server", nil
}

func (d *driver) ClientDisconnected(ftpserver.ClientContext) {}

func (d *driver) AuthUser(_ ftpserver.ClientContext, user, pass string) (ftpserver.ClientDriver, error) {
	if user != testUser || pass != testPassword {
		return nil, fmt.Errorf("authentication failed")
	}
	// Rooted at the directory under test, so a client cannot wander out of it.
	var fs afero.Fs = afero.NewBasePathFs(afero.NewOsFs(), d.root)
	if d.writeDelay > 0 {
		fs = slowFs{Fs: fs, delay: d.writeDelay}
	}
	if d.faults != nil {
		fs = faultyFs{Fs: fs, faults: d.faults, cut: d.cut}
	}
	return fs, nil
}

func (d *driver) GetTLSConfig() (*tls.Config, error) {
	if d.tls == nil {
		return nil, fmt.Errorf("TLS is not offered by this test server")
	}
	return d.tls, nil
}

// slowFs is a file system whose files take delay over every write.
type slowFs struct {
	afero.Fs
	delay time.Duration
}

func (s slowFs) OpenFile(name string, flag int, perm os.FileMode) (afero.File, error) {
	f, err := s.Fs.OpenFile(name, flag, perm)
	if err != nil {
		return nil, err
	}
	return slowFile{File: f, delay: s.delay}, nil
}

type slowFile struct {
	afero.File
	delay time.Duration
}

func (f slowFile) Write(p []byte) (int, error) {
	time.Sleep(f.delay)
	return f.File.Write(p)
}
