package fsys

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/Max0n-1027/goft/internal/config"
	"github.com/Max0n-1027/goft/internal/ftptest"
)

// dialPlainFTP opens a connection to a server without the features p leaves
// out, rooted at a fresh directory.
func dialPlainFTP(t *testing.T, p ftptest.Plain) FS {
	t.Helper()
	f, err := NewRemote(context.Background(), ftptest.StartPlain(t, t.TempDir(), p))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func TestFTPListsExactTimesOnlyWithMLSD(t *testing.T) {
	if f, _ := dialFTP(t); !f.ListsExactTimes() {
		t.Error("a server with MLSD: ListsExactTimes = false, want true")
	}
	if f := dialPlainFTP(t, ftptest.Plain{NoMLSx: true}); f.ListsExactTimes() {
		t.Error("a server without MLSD: ListsExactTimes = true, want false")
	}
}

// TestFTPWithoutMLSDStillGivesTheExactTimeThroughStat is vsftpd's case: a
// listing gives the minute, and update has to ask MDTM for the second.
func TestFTPWithoutMLSDStillGivesTheExactTimeThroughStat(t *testing.T) {
	f := dialPlainFTP(t, ftptest.Plain{NoMLSx: true})
	ctx := context.Background()
	if _, err := f.Write(ctx, "a.txt", strings.NewReader("a")); err != nil {
		t.Fatal(err)
	}
	// Recent enough for LIST to show the time of day rather than the year.
	want := time.Now().UTC().Add(-time.Hour).Truncate(time.Minute).Add(42 * time.Second)
	if err := f.SetModTime(ctx, "a.txt", want); err != nil {
		t.Fatal(err)
	}

	entries, err := f.List(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].ModTime.Unix() == want.Unix() {
		t.Fatalf("List = %+v, want one entry whose time has lost its seconds", entries)
	}
	info, err := f.Stat(ctx, "a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if info.ModTime.Unix() != want.Unix() {
		t.Errorf("Stat gives %v, want %v", info.ModTime.UTC(), want)
	}
}

// TestFTPSetModTimeReportsAServerThatCannot covers a server that advertises
// MDTM but takes it given a time as the name of a file it does not have. The
// reply is passed on as the server gave it, a permanent one, rather than
// dressed up as the file being missing: it was written a moment ago.
func TestFTPSetModTimeReportsAServerThatCannot(t *testing.T) {
	f := dialPlainFTP(t, ftptest.Plain{NoMLSx: true, NoMFMT: true})
	ctx := context.Background()
	if _, err := f.Write(ctx, "a.txt", strings.NewReader("a")); err != nil {
		t.Fatal(err)
	}
	err := f.SetModTime(ctx, "a.txt", time.Now())
	var reply *textproto.Error
	if !errors.As(err, &reply) || reply.Code < 500 {
		t.Fatalf("SetModTime = %v, want the server's permanent refusal", err)
	}
	if !strings.Contains(err.Error(), "could not set the modification time") {
		t.Errorf("SetModTime = %v, want it to say what it was doing", err)
	}
}

// TestFTPSetModTimeWithoutMFMTOrMDTM covers a server that offers neither
// command, which no request is sent to at all.
func TestFTPSetModTimeWithoutMFMTOrMDTM(t *testing.T) {
	remote := bareFTPServer(t)
	f, err := NewRemote(context.Background(), remote)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	err = f.SetModTime(context.Background(), "a.txt", time.Now())
	if !errors.Is(err, errors.ErrUnsupported) || !strings.Contains(err.Error(), "neither MFMT nor MDTM") {
		t.Errorf("SetModTime = %v, want errors.ErrUnsupported saying why", err)
	}
}

// bareFTPServer answers just enough to log in and list, and lists no features at all,
// which no server goft is tested against can be made to do.
func bareFTPServer(t *testing.T) config.Remote {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go serveBareFTP(c)
		}
	}()
	off := false
	return config.Remote{
		Protocol: config.ProtocolFTP,
		Host:     "127.0.0.1",
		Port:     ln.Addr().(*net.TCPAddr).Port,
		User:     "u",
		Password: "p",
		Path:     "/",
		UseNetrc: &off,
	}
}

// It lists with LIST, as such a server does, and its root holds one
// directory, busy, which it will not list: it answers 450, as it does for
// any directory it does not have.
func serveBareFTP(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	reply := func(s string) { fmt.Fprintf(c, "%s\r\n", s) }
	var data net.Listener
	defer func() {
		if data != nil {
			data.Close()
		}
	}()
	reply("220 bare")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		cmd, arg, _ := strings.Cut(strings.TrimSpace(line), " ")
		switch strings.ToUpper(cmd) {
		case "EPSV":
			if data, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
				reply("425 no")
				continue
			}
			reply(fmt.Sprintf("229 Entering Extended Passive Mode (|||%d|)", data.Addr().(*net.TCPAddr).Port))
		case "LIST":
			conn, err := data.Accept()
			data.Close()
			data = nil
			if err != nil {
				reply("425 no data connection")
				continue
			}
			if arg != "/" && arg != "" {
				conn.Close()
				reply("450 cannot list " + arg)
				continue
			}
			reply("150 here it comes")
			fmt.Fprintf(conn, "drwxr-xr-x 2 u g 0 Jan  1 00:00 busy\r\n")
			conn.Close()
			reply("226 done")
		case "USER":
			reply("331 password")
		case "PASS":
			reply("230 in")
		case "FEAT":
			reply("211-Features:")
			reply("211 End")
		case "TYPE":
			reply("200 binary")
		case "QUIT":
			reply("221 bye")
			return
		default:
			reply("502 not here")
		}
	}
}

// TestFTPListTellsAMissingDirectoryFromABusyOne covers a server that answers
// LIST of a directory it does not have with 450, as ProFTPD does, which also
// means busy. A destination directory not made yet is empty, not a reason to
// fail the cycle; one that is there and busy is worth another attempt.
func TestFTPListTellsAMissingDirectoryFromABusyOne(t *testing.T) {
	for _, tc := range []struct {
		name string
		dial func(t *testing.T) FS
	}{
		{"ftpserverlib without MLSD", func(t *testing.T) FS { return dialPlainFTP(t, ftptest.Plain{NoMLSx: true}) }},
		{"a server without features", func(t *testing.T) FS {
			f, err := NewRemote(context.Background(), bareFTPServer(t))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { f.Close() })
			return f
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := tc.dial(t)
			for _, dir := range []string{"missing", "missing/deeper"} {
				if _, err := f.List(context.Background(), dir); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("List(%q) = %v, want fs.ErrNotExist", dir, err)
				}
			}
		})
	}

	f, err := NewRemote(context.Background(), bareFTPServer(t))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	_, err = f.List(context.Background(), "busy")
	var reply *textproto.Error
	if !errors.As(err, &reply) || reply.Code != 450 || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("List(busy) = %v, want the 450 passed on: the directory is there", err)
	}
}
