package engine

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"net/textproto"

	"github.com/Max0n-1027/goft/internal/i18n"
)

// ErrSourceChanged reports a source file that changed between settling and the
// end of its transfer: its writer was still at work. Nothing that was read is
// published under the real name, and a source in that state is never deleted or
// moved.
var ErrSourceChanged = i18n.Errorf("the source changed while it was being transferred")

// Retryable reports whether another attempt at err could plausibly succeed.
//
// The classification is by exclusion: a small set of errors is known to be
// permanent, and everything else is worth one more go. Enumerating every
// transient error a protocol library might produce is not possible, and being
// too strict would leave exactly the failures retrying was meant to survive
// sitting unretried.
//
// Permanent means the next attempt would fail in the same way:
//
//   - the run is shutting down,
//   - the file or directory is not there,
//   - the credentials do not allow it,
//   - the destination already holds a file the action refuses to replace,
//   - the receiving file system cannot hold a file under that name, or would
//     hold two of this cycle's files under one,
//   - the receiving side cannot do what was asked of it at all, such as give
//     a file a modification time,
//   - the server gave a 5xx reply, which FTP defines as a permanent negative,
//   - the source changed while it was being sent, which settling on a later
//     cycle deals with rather than an immediate retry.
//
// A connection that timed out is not the run shutting down, although the net
// package has it answer to the same error.
//
// Verification failures are deliberately absent: a hash mismatch can come from
// corruption in flight, which is precisely what a second attempt fixes.
func Retryable(err error) bool {
	if err == nil {
		return false
	}
	// Asked first, because the net package has a connection that timed out
	// answer to context.DeadlineExceeded as well. It is the network's own type
	// that tells it from the run's context: that also says it is a timeout.
	var netErr *net.OpError
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return false
	case errors.Is(err, fs.ErrNotExist):
		return false
	case errors.Is(err, fs.ErrPermission):
		return false
	case errors.Is(err, fs.ErrExist):
		return false
	case errors.Is(err, fs.ErrInvalid):
		return false
	case errors.Is(err, errors.ErrUnsupported):
		return false
	case errors.Is(err, ErrSourceChanged):
		// Trying again at once would find the writer still at work. The next
		// cycle's settling is what decides when the file is ready.
		return false
	}

	// FTP replies carry the answer in their first digit: 4xx is a transient
	// negative and invites a retry, 5xx is permanent.
	var reply *textproto.Error
	if errors.As(err, &reply) && reply.Code >= 500 {
		return false
	}

	return true
}
