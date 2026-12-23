package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/textproto"
	"testing"
	"time"
)

func TestRetryableClassification(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},

		// Permanent: the next attempt would fail the same way.
		{"cancelled", context.Canceled, false},
		{"deadline", context.DeadlineExceeded, false},
		{"missing file", fmt.Errorf("open: %w", fs.ErrNotExist), false},
		{"permission denied", fmt.Errorf("write: %w", fs.ErrPermission), false},
		{"already exists", fmt.Errorf("move: %w", fs.ErrExist), false},
		{"not something the server can do", fmt.Errorf("set time: %w", errors.ErrUnsupported), false},
		{"ftp permanent reply", &textproto.Error{Code: 553, Msg: "Could not create file."}, false},

		// Worth another go.
		{"connection reset", errors.New("read: connection reset by peer"), true},
		{"unexpected eof", io.ErrUnexpectedEOF, true},
		{"timeout", &net.OpError{Op: "dial", Err: errors.New("i/o timeout")}, true},
		{"ftp transient reply", &textproto.Error{Code: 450, Msg: "file busy"}, true},
		// A digest that did not match can be corruption in flight, and a second
		// attempt is exactly how that gets fixed.
		{"hash mismatch", errors.New("hash mismatch: sent 0001, destination has 0002"), true},
		{"anything unrecognised", errors.New("something odd happened"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Retryable(tc.err); got != tc.want {
				t.Errorf("Retryable(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

func TestRetryableLooksThroughWrapping(t *testing.T) {
	wrapped := fmt.Errorf("transfer a.csv: %w", fmt.Errorf("stat: %w", fs.ErrNotExist))
	if Retryable(wrapped) {
		t.Error("a wrapped permanent error is still permanent")
	}
}

func TestAFileTheServerCallsBusyIsRetried(t *testing.T) {
	// FTP reply 450 means temporarily unavailable, which is exactly what a
	// second attempt is for. It used to be translated to "does not exist",
	// which the classification wrote off as permanent.
	busy := fmt.Errorf("list: %w", &textproto.Error{Code: 450, Msg: "file busy"})
	if !Retryable(busy) {
		t.Error("a file the server says is busy should be tried again")
	}
}

func TestAConnectionThatTimesOutIsRetried(t *testing.T) {
	// Go reports a dial that ran out of time as context.DeadlineExceeded too,
	// which was taken for the run being stopped: the outage retrying is there
	// for was the one failure it gave up on at once.
	//
	// The deadline has passed before the dial starts. With one that is only very
	// close, Windows mostly has the connection refused first.
	_, err := (&net.Dialer{Deadline: time.Unix(1, 0)}).Dial("tcp", "127.0.0.1:9")
	if err == nil {
		t.Fatal("the dial should have timed out")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("%v is not a context.DeadlineExceeded, so this test tests nothing", err)
	}
	if !Retryable(fmt.Errorf("connect: %w", err)) {
		t.Errorf("Retryable(%v) = false, want another attempt", err)
	}

	// A dial cut short by the run being stopped is not one that timed out.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (&net.Dialer{}).DialContext(ctx, "tcp", "127.0.0.1:9"); Retryable(err) {
		t.Errorf("Retryable(%v) = true, want a stopped run to stop", err)
	}
}
