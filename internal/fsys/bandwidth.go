package fsys

import (
	"context"
	"io"
	"time"

	"golang.org/x/time/rate"
)

// Bandwidth is a rate, in bytes per second, shared by every connection one job
// opens to its remote side. Sharing one is what keeps the job as a whole within
// remote.bandwidth_limit_mibs, however many workers it runs: each connection
// takes its bytes from the same allowance.
//
// A nil *Bandwidth is no limit at all.
type Bandwidth struct {
	limiter *rate.Limiter
	// now and sleep are the clock, replaced in tests so that a limit can be
	// measured without waiting for it.
	now   func() time.Time
	sleep func(time.Duration)
}

// NewBandwidth returns a limit of mibs MiB/s, or nil for none when mibs is
// zero or less.
func NewBandwidth(mibs float64) *Bandwidth {
	if mibs <= 0 {
		return nil
	}
	bps := mibs * (1 << 20)
	return &Bandwidth{
		limiter: rate.NewLimiter(rate.Limit(bps), burstFor(bps)),
		now:     time.Now,
		sleep:   time.Sleep,
	}
}

// minBurst is the smallest chunk passed at once, unless the limit is slower
// than that per second.
const minBurst = 4 << 10

// burstFor sizes the allowance that may be spent at once, which is also the
// largest chunk let through in one go.
//
// A tenth of a second's worth keeps the flow even. Much less, and a fast limit
// would sleep for every chunk the protocol reads, and timers that overshoot a
// little each time would add up to a rate well below the limit; the allowance
// absorbs the overshoot instead. It is at least [minBurst], so that a slow limit
// does not pass data a few bytes at a time, but never more than a second's
// worth, so that one connection never waits long for a single chunk.
func burstFor(bps float64) int {
	b := bps / 10
	if b < minBurst {
		b = min(minBurst, bps)
	}
	return max(1, int(b))
}

// take waits until n more bytes fit within the limit. n must not exceed the
// burst.
//
// The wait takes no context on purpose. A stop request lets the file under way
// finish, as it does without a limit, and the limit still applies to the rest
// of it.
func (b *Bandwidth) take(n int) {
	now := b.now()
	b.sleep(b.limiter.ReserveN(now, n).DelayFrom(now))
}

// reader returns r with every byte read through it counted against the limit.
func (b *Bandwidth) reader(r io.Reader) io.Reader {
	return &throttledReader{r: r, b: b}
}

// throttledReader passes data at no more than its limit. Each read is cut to
// the burst, and the bytes it returned are paid for before the caller sees
// them: what is written next goes out no sooner than the limit allows, and
// what is read from a connection waits there, which slows the sender too.
type throttledReader struct {
	r io.Reader
	b *Bandwidth
}

func (t *throttledReader) Read(p []byte) (int, error) {
	if burst := t.b.limiter.Burst(); len(p) > burst {
		p = p[:burst]
	}
	n, err := t.r.Read(p)
	if n > 0 {
		t.b.take(n)
	}
	return n, err
}

// throttledReadCloser is a throttledReader over what [FS.Open] returned, which
// still has to be closed.
type throttledReadCloser struct {
	io.Reader
	io.Closer
}

// Throttle counts every byte of file data read from or written to fs against
// b: what is sent and received, and what is read back to verify or compare a
// file. Listings and the like are not counted; they are small next to the
// files.
//
// fs is returned as it is when b is nil.
func Throttle(fs FS, b *Bandwidth) FS {
	if b == nil {
		return fs
	}
	t := &throttled{FS: fs, b: b}
	if hp, ok := fs.(HostPather); ok {
		// protocol local is a directory on this machine, whose paths
		// post-processing still needs.
		return &throttledHost{throttled: t, host: hp}
	}
	return t
}

// throttled is an FS whose file data moves within a [Bandwidth].
type throttled struct {
	FS
	b *Bandwidth
}

// Open implements FS.
func (t *throttled) Open(ctx context.Context, name string) (io.ReadCloser, error) {
	rc, err := t.FS.Open(ctx, name)
	if err != nil {
		return nil, err
	}
	return &throttledReadCloser{Reader: t.b.reader(rc), Closer: rc}, nil
}

// Write implements FS.
func (t *throttled) Write(ctx context.Context, name string, r io.Reader) (int64, error) {
	return t.FS.Write(ctx, name, t.b.reader(r))
}

// throttledHost is a throttled directory on this machine.
type throttledHost struct {
	*throttled
	host HostPather
}

// HostPath implements HostPather by asking the directory underneath.
func (t *throttledHost) HostPath(name string) string { return t.host.HostPath(name) }
