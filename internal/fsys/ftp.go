package fsys

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/textproto"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	goftp "github.com/jlaffaye/ftp"

	"github.com/Max0n-1027/goft/internal/config"
	"github.com/Max0n-1027/goft/internal/i18n"
)

type ftpFS struct {
	root string
	desc string
	conn *goftp.ServerConn
	// open holds the control connection and any data connection in use, so
	// that abort can drop all of them: a stalled transfer is waiting on a data
	// connection, not on the control one.
	open *connSet
}

// newFTP opens an ftp connection, or with protocol ftps one encrypted by TLS.
func newFTP(ctx context.Context, r config.Remote) (FS, error) {
	res, err := resolveFTP(r)
	if err != nil {
		return nil, err
	}
	if res.User == "" || !res.Password.IsSet() {
		return nil, i18n.Errorf("no ftp credentials for %s: set remote.user and remote.password, or add a machine entry to ~/.netrc", r.Host)
	}
	var tlsConf *tls.Config
	if r.Protocol == config.ProtocolFTPS {
		if tlsConf, err = ftpsConfig(res.Host, r.CAFile); err != nil {
			return nil, err
		}
	}
	implicit := tlsConf != nil && r.ImplicitTLS

	addr := net.JoinHostPort(res.Host, strconv.Itoa(res.Port))
	timeout := r.ConnectTimeoutOrDefault()
	deadline := time.Now().Add(timeout)

	// The library dials the control connection and every data connection
	// through this, the control connection first. That one shares a deadline
	// with the greeting, the TLS handshake and the login, lifted once logged
	// in: they would otherwise wait for as long as a wedged server cared to say
	// nothing. A data connection only has connect_timeout to be established,
	// since what it then carries may rightly take hours.
	//
	// What is kept for abort is the connection under any TLS: closing that
	// stops a stalled read at once, where closing TLS would first try to tell
	// the server, over the connection that has stalled.
	//
	// The library leaves the TLS to this function wherever it is given one.
	// It asks every ftps server to encrypt the data connections (PROT P), so
	// each is wrapped here, in an [ftpsDataConn] that closes the way an upload
	// needs; so is the control connection with implicit TLS. With explicit TLS
	// the control connection starts in the clear and the library wraps it
	// itself after AUTH TLS.
	open := &connSet{}
	var control net.Conn
	dial := func(network, address string) (net.Conn, error) {
		if control != nil {
			c, err := (&net.Dialer{Timeout: timeout}).Dial(network, address)
			if err != nil {
				return nil, err
			}
			if tlsConf != nil {
				return &ftpsDataConn{Conn: tls.Client(open.add(c), tlsConf), tcp: c}, nil
			}
			return open.add(c), nil
		}
		c, err := (&net.Dialer{Deadline: deadline}).DialContext(ctx, network, address)
		if err != nil {
			return nil, err
		}
		_ = c.SetDeadline(deadline)
		control = open.add(c)
		if implicit {
			return tls.Client(control, tlsConf), nil
		}
		return control, nil
	}
	// A server without MFMT may still set a file's time through MDTM given
	// one, as vsftpd does; the library only tries that when told to. One that
	// cannot answers MDTM with a time and a name as a name it does not have,
	// which SetModTime reports.
	opts := []goftp.DialOption{goftp.DialWithDialFunc(dial), goftp.DialWithWritingMDTM(true)}
	switch {
	case implicit:
		opts = append(opts, goftp.DialWithTLS(tlsConf))
	case tlsConf != nil:
		opts = append(opts, goftp.DialWithExplicitTLS(tlsConf))
	}
	conn, err := goftp.Dial(addr, opts...)
	if err != nil {
		return nil, i18n.Errorf("dial %s: %w", addr, connectErr(certErr(err, r.CAFile), timeout, deadline))
	}
	// Login negotiates features and switches the connection to binary mode
	// (TYPE I). That matters: in ASCII mode the server rewrites line endings,
	// so sizes and hashes would never match. With explicit TLS it is also
	// where the handshake happens, on the first command after AUTH TLS.
	if err := conn.Login(res.User, string(res.Password)); err != nil {
		_ = conn.Quit()
		return nil, i18n.Errorf("ftp login as %s on %s: %w", res.User, addr, connectErr(certErr(err, r.CAFile), timeout, deadline))
	}
	_ = control.SetDeadline(time.Time{})

	return &ftpFS{
		root: r.Path,
		desc: location(string(r.Protocol), addr, r.Path),
		conn: conn,
		open: open,
	}, nil
}

// ftpsConfig is the TLS configuration of an ftps connection to host.
//
// The server's certificate must name host and be signed by a CA this system
// trusts, or with caFile by one of the CAs in that file and no other.
//
// The session cache lets each data connection resume the TLS session of the
// control connection. Many servers insist on it — vsftpd, FileZilla Server and
// ProFTPD among them — so that nobody but the client that logged in can open
// a data connection, and refuse a transfer over a fresh session. Sessions are
// filed under ServerName, set here even where Go would work it out, so that
// the data connections, which go to other ports, find the one the control
// connection left.
func ftpsConfig(host, caFile string) (*tls.Config, error) {
	conf := &tls.Config{
		ServerName:         host,
		MinVersion:         tls.VersionTLS12,
		ClientSessionCache: tls.NewLRUClientSessionCache(0),
	}
	if caFile == "" {
		return conf, nil
	}
	pem, err := os.ReadFile(caFile)
	if err != nil {
		return nil, i18n.Errorf("remote.ca_file: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, i18n.Errorf("remote.ca_file %s holds no PEM certificate", caFile)
	}
	conf.RootCAs = pool
	return conf, nil
}

// ftpsDataConn is the TLS of an ftps data connection, which after an upload
// is closed in full rather than dropped.
//
// A TLS 1.3 server may send session tickets once the handshake is over, and
// OpenSSL, under vsftpd and most other servers, does. On the data connection
// of an upload nothing reads them. Closing a socket with data unread in it
// resets the connection, and a reset throws away what was written but not yet
// sent: the end of the file. vsftpd lost that and answered 426 "Failure
// reading network stream" to any upload past a few dozen KiB.
//
// So once an upload is over, Close says so in TLS (close_notify) and in TCP,
// and reads until the server closes its side, which it does once it has the
// whole file. That wait is watched by io_timeout like the wait for the
// server's reply that follows it.
//
// A connection that was read from carried a listing or a download. Those end
// with the server closing, and where goft stops reading one early it has
// nothing of its own still to deliver.
type ftpsDataConn struct {
	*tls.Conn
	tcp  net.Conn // under the TLS, for the end of the stream
	read bool
}

// Read implements net.Conn.
func (c *ftpsDataConn) Read(p []byte) (int, error) {
	c.read = true
	return c.Conn.Read(p)
}

// Close implements net.Conn.
//
// After a download or a listing the server may have closed its side for good, so
// that the goodbye TLS would have goft send (close_notify) finds nobody there.
// That says nothing about the data, which the server's reply speaks for.
func (c *ftpsDataConn) Close() error {
	if c.read {
		_ = c.Conn.Close()
		return nil
	}
	c.finishUpload()
	return c.Conn.Close()
}

// finishUpload ends the upload and waits for the server to close. Without a
// handshake nothing was sent, and CloseWrite refuses to begin with.
func (c *ftpsDataConn) finishUpload() {
	if err := c.Conn.CloseWrite(); err != nil {
		return
	}
	if tcp, ok := c.tcp.(interface{ CloseWrite() error }); ok {
		_ = tcp.CloseWrite()
	}
	_, _ = io.Copy(io.Discard, c.Conn)
}

// certErr says what to do about a server certificate signed by a CA that is
// not trusted, which is what a server with a certificate from a private CA
// meets first. Any other failure is left to speak for itself: the library's
// words for an expired certificate or one for another name are plain enough.
func certErr(err error, caFile string) error {
	var unknown x509.UnknownAuthorityError
	switch {
	case !errors.As(err, &unknown):
		return err
	case caFile == "":
		return i18n.Errorf("%w: if a private CA signed the server's certificate, set remote.ca_file to that CA's certificate", err)
	default:
		return i18n.Errorf("%w: no CA in remote.ca_file %s signed the server's certificate", err, caFile)
	}
}

// abs is the path of name on the server, as it goes into a command.
//
// A command ends at the end of its line, and neither the library nor
// net/textproto looks at what it is given to send. A name with a line break in
// it, which a file on a POSIX system may have, would end the command early and
// have the server carry out the rest of the name as a command of its own, with
// the job's rights. Such a name cannot be sent at all, so it is refused, with
// an error wrapping fs.ErrInvalid like any other name a side cannot hold.
func (f *ftpFS) abs(name string) (string, error) {
	abs := joinRoot(f.root, name)
	if strings.ContainsAny(abs, "\r\n\x00") {
		return "", i18n.Errorf("%q cannot be named over ftp, where a line break ends the command: %w", abs, fs.ErrInvalid)
	}
	return abs, nil
}

// Describe implements FS.
func (f *ftpFS) Describe() string { return f.desc }

// CaseInsensitive implements FS. FTP servers are usually backed by a POSIX
// file system; assuming otherwise would skip transfers that should happen.
func (f *ftpFS) CaseInsensitive() bool { return false }

// List implements FS.
//
// A missing directory has to be reported as fs.ErrNotExist, because that is how
// the engine decides to create it. FTP does not cooperate: LIST on a path that
// does not exist succeeds with an empty listing on common servers, vsftpd among
// them. So an empty listing is checked once more before it is believed.
func (f *ftpFS) List(_ context.Context, dir string) ([]Entry, error) {
	abs, err := f.abs(dir)
	if err != nil {
		return nil, err
	}
	entries, err := f.conn.List(abs)
	if err != nil {
		return nil, f.listError(abs, err)
	}
	if len(entries) == 0 {
		exists, err := f.dirExists(abs)
		if err != nil {
			return nil, err
		}
		if !exists {
			return nil, fmt.Errorf("%w: %s", fs.ErrNotExist, abs)
		}
	}
	out := make([]Entry, 0, len(entries))
	for _, e := range entries {
		if namesListedDir(e) {
			continue
		}
		if err := checkListedName(e.Name); err != nil {
			return nil, err
		}
		out = append(out, Entry{
			Name:      e.Name,
			Size:      int64(e.Size),
			ModTime:   e.Time,
			IsDir:     e.Type == goftp.EntryTypeFolder,
			IsRegular: e.Type == goftp.EntryTypeFile,
		})
	}
	return out, nil
}

// namesListedDir reports whether e is not something in the directory listed but
// the directory itself or its parent, which servers list as "." and "..", and
// which RFC 3659 lets MLSD list by their paths instead.
func namesListedDir(e *goftp.Entry) bool {
	return e.Name == "." || e.Name == ".." || (e.Type == goftp.EntryTypeFolder && path.IsAbs(e.Name))
}

// dirExists distinguishes an empty directory from one that is not there.
//
// The extra round trip is only paid when a listing came back empty, which for a
// destination directory means at most once per cycle.
func (f *ftpFS) dirExists(abs string) (bool, error) {
	e, err := f.lookup(abs)
	return e != nil && e.Type == goftp.EntryTypeFolder, err
}

// lookup finds out what is at abs, and returns nil when nothing is. It is for
// where a reply leaves that open, as 550 does.
func (f *ftpFS) lookup(abs string) (*goftp.Entry, error) {
	if abs == "" || abs == "/" || abs == "." {
		return &goftp.Entry{Name: abs, Type: goftp.EntryTypeFolder}, nil
	}
	if e, err := f.conn.GetEntry(abs); err == nil {
		return e, nil
	}
	// No MLST on this server: look for the name in its parent instead.
	parent, base := path.Dir(abs), path.Base(abs)
	entries, err := f.conn.List(parent)
	if err != nil {
		if err = f.listError(parent, err); errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	for _, e := range entries {
		if e.Name == base {
			return e, nil
		}
	}
	return nil, nil
}

// listError is the error for a listing of abs that the server refused.
//
// 550 says the directory is not there. Servers listing with LIST rather than
// MLSD say so with 450 too, ProFTPD among them, and 450 also means a directory
// that is there but busy, which is worth another attempt. dirExists tells the
// two apart, and a 450 for a directory that is there is passed on as it is.
// Without this, a destination directory not made yet failed the whole cycle
// where it should have counted as empty.
func (f *ftpFS) listError(abs string, err error) error {
	var te *textproto.Error
	if !errors.As(err, &te) || te.Code != 450 {
		return translateFTPError(err)
	}
	if exists, derr := f.dirExists(abs); derr == nil && !exists {
		return fmt.Errorf("%w: %s", fs.ErrNotExist, te.Msg)
	}
	return err
}

// Stat implements FS.
//
// FTP has no stat command. MLST provides one where the server supports it;
// otherwise the size comes from SIZE and the timestamp from a directory
// listing, whose resolution is server dependent and can be as coarse as a
// minute. Nothing in goft relies on a remote timestamp for correctness, but a
// recv job settling files off an FTP server should allow for it.
func (f *ftpFS) Stat(_ context.Context, name string) (FileInfo, error) {
	abs, err := f.abs(name)
	if err != nil {
		return FileInfo{}, err
	}
	if e, err := f.conn.GetEntry(abs); err == nil {
		return FileInfo{Size: int64(e.Size), ModTime: e.Time}, nil
	}

	size, err := f.conn.FileSize(abs)
	if err != nil {
		return FileInfo{}, translateFTPError(err)
	}
	info := FileInfo{Size: size}
	if t, err := f.conn.GetTime(abs); err == nil {
		info.ModTime = t
	}
	return info, nil
}

// SetModTime implements FS, with MFMT where the server offers it and MDTM
// given a time where it does not. Both carry whole seconds, in UTC.
func (f *ftpFS) SetModTime(_ context.Context, name string, t time.Time) error {
	abs, err := f.abs(name)
	if err != nil {
		return err
	}
	if !f.conn.IsSetTimeSupported() {
		return i18n.Errorf("%w: the server offers neither MFMT nor MDTM to set a file's modification time", errors.ErrUnsupported)
	}
	// The reply is passed on as it is rather than through translateFTPError:
	// the file was written a moment ago, and a server that cannot set times
	// through MDTM answers 550 as though it were not there.
	if err := f.conn.SetTime(abs, t); err != nil {
		return i18n.Errorf("could not set the modification time: %w", err)
	}
	return nil
}

// ListsExactTimes implements FS. Only MLSD gives times to the second; LIST
// gives the minute for a recent file, only the day for an older one, and
// whichever time zone the server thinks in.
func (f *ftpFS) ListsExactTimes() bool { return f.conn.IsTimePreciseInList() }

// Open implements FS.
func (f *ftpFS) Open(_ context.Context, name string) (io.ReadCloser, error) {
	abs, err := f.abs(name)
	if err != nil {
		return nil, err
	}
	resp, err := f.conn.Retr(abs)
	if err != nil {
		return nil, translateFTPError(err)
	}
	return &download{resp: resp}, nil
}

// download reads a file from the server, and at its end finds out whether that
// was the end of the file.
//
// The data connection closes in the same way when the file is complete and when
// the server gave up on it. Which it was is in the reply that follows, 226 or
// something like 426 or 451, and that is read when the transfer is closed,
// where a caller that has all it asked for has no reason to look. So the
// transfer is closed as soon as the data ends, and a reply that is not the good
// one is returned in place of io.EOF.
type download struct {
	resp *goftp.Response
}

// Read implements io.Reader.
func (d *download) Read(p []byte) (int, error) {
	n, err := d.resp.Read(p)
	if err == io.EOF {
		// The reply is passed on as it is: once data has been sent, even a
		// 550 does not say that the file is missing.
		if cerr := d.resp.Close(); cerr != nil {
			err = cerr
		}
	}
	return n, err
}

// Close implements io.Closer. After the end of the data there is nothing left
// to close, which the library knows.
func (d *download) Close() error { return d.resp.Close() }

// Write implements FS. STOR replaces any existing file.
func (f *ftpFS) Write(_ context.Context, name string, r io.Reader) (int64, error) {
	abs, err := f.abs(name)
	if err != nil {
		return 0, err
	}
	counter := &countingReader{r: r}
	if err := f.conn.Stor(abs, counter); err != nil {
		return counter.n, translateFTPError(err)
	}
	return counter.n, nil
}

// MkdirAll implements FS. FTP only creates one directory at a time, and
// reports an error when it already exists.
//
// The root is included. goft test tells the operator a missing destination
// will be created on the first transfer, and walking only the levels below the
// root made that untrue: every file failed, and with vsftpd hiding the reason
// behind "553 Could not create file".
//
// Whether a level MKD refused is in fact there is decided by dirExists, not by
// listing it. A listing proves nothing on vsftpd, which answers LIST of a path
// that does not exist with an empty listing, and elsewhere a listing of a file
// succeeds too; either way MKD's real reason for refusing was dropped.
func (f *ftpFS) MkdirAll(_ context.Context, dir string) error {
	abs, err := f.abs(dir)
	if err != nil {
		return err
	}
	return f.mkdirAll(abs)
}

// mkdirAll creates abs, and its parents only if MKD says they are missing, so
// that the usual case — a new directory in one that exists — costs one round
// trip rather than one per level of the path.
func (f *ftpFS) mkdirAll(abs string) error {
	err := f.conn.MakeDir(abs)
	if err == nil || f.isDir(abs) {
		return nil
	}
	parent := path.Dir(abs)
	if parent == abs || parent == "." || parent == "/" {
		return translateFTPError(err)
	}
	if perr := f.mkdirAll(parent); perr != nil {
		return perr
	}
	if err := f.conn.MakeDir(abs); err != nil && !f.isDir(abs) {
		return translateFTPError(err)
	}
	return nil
}

// isDir reports whether abs is known to be a directory.
func (f *ftpFS) isDir(abs string) bool {
	exists, err := f.dirExists(abs)
	return err == nil && exists
}

// Rename implements FS.
func (f *ftpFS) Rename(_ context.Context, from, to string) error {
	absFrom, err := f.abs(from)
	if err != nil {
		return err
	}
	absTo, err := f.abs(to)
	if err != nil {
		return err
	}
	return translateFTPError(f.conn.Rename(absFrom, absTo))
}

// Remove implements FS.
//
// DELE only removes files. Directories need RMD, and goft removes one of those
// during the write probe in `goft test`, so both are tried.
//
// 550 is what a server answers when there is nothing to remove, and when there
// is but it may not be removed. The first is as good as removed to every
// caller, and the second is not, so after a 550 goft looks whether the name is
// still there, and if it is passes the refusal on as it is.
func (f *ftpFS) Remove(_ context.Context, name string) error {
	abs, err := f.abs(name)
	if err != nil {
		return err
	}
	if err = f.conn.Delete(abs); err == nil {
		return nil
	}
	rmdErr := f.conn.RemoveDir(abs)
	if rmdErr == nil {
		return nil
	}
	gone := translateFTPError(err)
	if !errors.Is(gone, fs.ErrNotExist) {
		return err
	}
	// SIZE first: vsftpd has no MLST, and leaves names that begin with a dot
	// out of its listings.
	if _, serr := f.conn.FileSize(abs); serr == nil {
		return err
	}
	switch e, lerr := f.lookup(abs); {
	case lerr != nil:
		return err
	case e == nil:
		return gone
	case e.Type == goftp.EntryTypeFolder:
		return rmdErr
	default:
		return err
	}
}

// abort drops every connection under whatever is waiting on one.
func (f *ftpFS) abort() { f.open.closeAll() }

// Close implements FS.
func (f *ftpFS) Close() error { return f.conn.Quit() }

// connSet keeps track of the connections that are open, forgetting each as it
// closes so that a long-lived FTP session does not collect one per transfer.
type connSet struct {
	mu    sync.Mutex
	conns map[*setConn]struct{}
}

type setConn struct {
	net.Conn
	set *connSet
}

func (c *setConn) Close() error {
	c.set.mu.Lock()
	delete(c.set.conns, c)
	c.set.mu.Unlock()
	return c.Conn.Close()
}

func (s *connSet) add(c net.Conn) net.Conn {
	sc := &setConn{Conn: c, set: s}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conns == nil {
		s.conns = map[*setConn]struct{}{}
	}
	s.conns[sc] = struct{}{}
	return sc
}

func (s *connSet) closeAll() {
	s.mu.Lock()
	conns := make([]*setConn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}
}

// countingReader records how many bytes were handed to the server, since Stor
// does not report it.
type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// translateFTPError maps reply 550 onto fs.ErrNotExist so that the engine can
// treat every protocol the same way.
//
// 550 also covers permission denied, which is folded in here as well. That is
// deliberate: goft only consults this to decide whether something is missing
// before creating or replacing it, and both answers lead to the same next step,
// with the real reply text preserved in the wrapped error. Where they do not,
// as when something is removed, the caller looks for itself; see [ftpFS.Remove].
//
// 450 is deliberately left alone. RFC 959 gives it to a file that is
// temporarily unavailable — busy, typically — which is precisely the case a
// retry exists for. Reporting it as "does not exist" would have the retry
// classification write it off as permanent.
func translateFTPError(err error) error {
	if err == nil {
		return nil
	}
	var te *textproto.Error
	if errors.As(err, &te) && te.Code == 550 {
		return fmt.Errorf("%w: %s", fs.ErrNotExist, te.Msg)
	}
	return err
}

var _ FS = (*ftpFS)(nil)
