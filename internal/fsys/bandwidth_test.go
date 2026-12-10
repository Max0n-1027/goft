package fsys

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Max0n-1027/goft/internal/config"
	"github.com/Max0n-1027/goft/internal/sftptest"
)

const mib = 1 << 20

// fakeClock stands in for the wall clock, so that a limit can be measured by
// the time it would have taken rather than by waiting for it.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) sleep(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func (c *fakeClock) since(start time.Time) time.Duration { return c.now().Sub(start) }

// fakeBandwidth is a limit of mibs MiB/s that runs on a fake clock.
func fakeBandwidth(t *testing.T, mibs float64) (*Bandwidth, *fakeClock) {
	t.Helper()
	b := NewBandwidth(mibs)
	if b == nil {
		t.Fatalf("NewBandwidth(%v) = nil, want a limit", mibs)
	}
	c := &fakeClock{t: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)}
	b.now, b.sleep = c.now, c.sleep
	return b, c
}

// near reports whether got is within a millisecond of want: the limiter works
// in floating point, so a whole number of seconds may come out a nanosecond
// either side.
func near(got, want time.Duration) bool {
	d := got - want
	return d > -time.Millisecond && d < time.Millisecond
}

func TestNoLimitIsNil(t *testing.T) {
	for _, mibs := range []float64{0, -1} {
		if b := NewBandwidth(mibs); b != nil {
			t.Errorf("NewBandwidth(%v) = %v, want nil for no limit", mibs, b)
		}
	}
}

func TestNoLimitLeavesTheFSAlone(t *testing.T) {
	local := NewLocal(t.TempDir())
	if got := Throttle(local, nil); got != FS(local) {
		t.Errorf("Throttle(nil) = %T, want the FS it was given", got)
	}
}

func TestTheBurstIsATenthOfASecondWithinBounds(t *testing.T) {
	for _, tc := range []struct {
		name string
		bps  float64
		want int
	}{
		{"fast", 10 * mib, mib},
		{"a tenth of a second above the floor", 0.1 * mib, 10485},
		{"held at the floor", 0.01 * mib, minBurst},
		{"never more than a second's worth", 0.001 * mib, 1048},
		{"never nothing", 1e-9, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := burstFor(tc.bps); got != tc.want {
				t.Errorf("burstFor(%v) = %d, want %d", tc.bps, got, tc.want)
			}
		})
	}
}

func TestWritingIsHeldToTheLimit(t *testing.T) {
	b, clock := fakeBandwidth(t, 1)
	fs := Throttle(NewLocal(t.TempDir()), b)
	payload := bytes.Repeat([]byte("x"), 2*mib)

	start := clock.now()
	n, err := fs.Write(context.Background(), "a.dat", bytes.NewReader(payload))
	if err != nil || n != int64(len(payload)) {
		t.Fatalf("Write() = %d, %v", n, err)
	}
	// The first tenth of a second's worth goes at once; the rest at 1 MiB/s.
	if got, want := clock.since(start), 1900*time.Millisecond; !near(got, want) {
		t.Errorf("2 MiB at 1 MiB/s took %v, want %v", got, want)
	}
}

func TestReadingIsHeldToTheLimit(t *testing.T) {
	dir := t.TempDir()
	payload := strings.Repeat("y", mib)
	if _, err := NewLocal(dir).Write(context.Background(), "a.dat", strings.NewReader(payload)); err != nil {
		t.Fatal(err)
	}
	// A tenth of a second's worth of it goes at once, the rest at 0.5 MiB/s.
	b, clock := fakeBandwidth(t, 0.5)
	fs := Throttle(NewLocal(dir), b)

	start := clock.now()
	rc, err := fs.Open(context.Background(), "a.dat")
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(rc)
	if err != nil || string(got) != payload {
		t.Fatalf("read %d bytes, %v; want the file intact", len(got), err)
	}
	if err := rc.Close(); err != nil {
		t.Errorf("Close() = %v", err)
	}
	if got, want := clock.since(start), 1900*time.Millisecond; !near(got, want) {
		t.Errorf("1 MiB at 0.5 MiB/s took %v, want %v", got, want)
	}
}

func TestConnectionsShareOneLimit(t *testing.T) {
	// Every worker opens its own connection, and the limit is the job's. Had
	// each connection a limit of its own, both bursts would pass at once.
	b, clock := fakeBandwidth(t, 1)
	burst := bytes.Repeat([]byte("z"), b.limiter.Burst())

	start := clock.now()
	for _, fs := range []FS{Throttle(NewLocal(t.TempDir()), b), Throttle(NewLocal(t.TempDir()), b)} {
		if _, err := fs.Write(context.Background(), "a.dat", bytes.NewReader(burst)); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := clock.since(start), 100*time.Millisecond; !near(got, want) {
		t.Errorf("two bursts over two connections took %v, want the second to wait %v", got, want)
	}
}

func TestConnectionsUnderWayAtOnceShareTheLimit(t *testing.T) {
	// The same, with the real clock and the two connections writing at once.
	b := NewBandwidth(4)
	payload := bytes.Repeat([]byte("w"), mib)

	start := time.Now()
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			if _, err := Throttle(NewLocal(t.TempDir()), b).Write(context.Background(), "a.dat", bytes.NewReader(payload)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	// 2 MiB at 4 MiB/s, less the burst: 0.4s at the very least.
	if elapsed := time.Since(start); elapsed < 350*time.Millisecond {
		t.Errorf("2 MiB at 4 MiB/s over two connections took %v, which is faster than the limit", elapsed)
	}
}

// chunkRecorder records the largest read asked of it.
type chunkRecorder struct {
	r       io.Reader
	largest int
}

func (c *chunkRecorder) Read(p []byte) (int, error) {
	c.largest = max(c.largest, len(p))
	return c.r.Read(p)
}

func TestNoReadIsLargerThanTheBurst(t *testing.T) {
	b, _ := fakeBandwidth(t, 0.01)
	src := &chunkRecorder{r: bytes.NewReader(make([]byte, 64<<10))}
	if _, err := io.CopyBuffer(io.Discard, b.reader(src), make([]byte, 32<<10)); err != nil {
		t.Fatal(err)
	}
	if src.largest != minBurst {
		t.Errorf("the largest read was %d bytes, want it cut to the burst of %d", src.largest, minBurst)
	}
}

func TestThrottlingKeepsHostPaths(t *testing.T) {
	b, _ := fakeBandwidth(t, 1)
	local := NewLocal(t.TempDir())
	fs := Throttle(local, b)
	// A local copy's far side is a directory on this machine, and
	// post-processing still needs its paths.
	if p, ok := HostPathOf(fs, "a.csv"); !ok || p != filepath.Join(local.Root(), "a.csv") {
		t.Errorf("HostPathOf() = %q, %v; want the local path", p, ok)
	}
	if _, ok := HostPathOf(Throttle(remoteOnly{local}, b), "a.csv"); ok {
		t.Error("a remote FS gained a host path by being throttled")
	}
}

func TestThrottlingPassesEverythingElseThrough(t *testing.T) {
	b, _ := fakeBandwidth(t, 1)
	local := NewLocal(t.TempDir())
	throttled := Throttle(declareCase(local, boolPtr(true)), b)
	if !throttled.CaseInsensitive() {
		t.Error("CaseInsensitive() lost the declaration underneath")
	}
	if throttled.Describe() != local.Describe() {
		t.Errorf("Describe() = %q, want %q", throttled.Describe(), local.Describe())
	}
	if _, err := throttled.Open(context.Background(), "missing.csv"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Open(missing) = %v, want fs.ErrNotExist", err)
	}
}

func TestResolveShowsABandwidthLimitOnlyWhenSet(t *testing.T) {
	r := config.Remote{Protocol: config.ProtocolLocal, Path: t.TempDir()}
	res, err := Resolve(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, tr := range res.Trace {
		if tr.Field == "bandwidth_limit_mibs" {
			t.Errorf("bandwidth_limit_mibs shown although it was not set: %+v", tr)
		}
	}

	r.BandwidthLimitMiBs = 0.5
	res, err = Resolve(r)
	if err != nil {
		t.Fatal(err)
	}
	last := res.Trace[len(res.Trace)-1]
	if last.Field != "bandwidth_limit_mibs" || last.Value != "0.5" || last.Source != SourceYAML {
		t.Errorf("last trace = %+v, want bandwidth_limit_mibs = 0.5 from yaml", last)
	}
}

func TestAThrottledSFTPTransferArrivesIntact(t *testing.T) {
	// The limit sits between the engine and the protocol, so it is worth one
	// pass over a real one each way, with the real clock.
	remote, err := NewRemote(context.Background(), sftptest.Start(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer remote.Close()
	throttled := Throttle(remote, NewBandwidth(4))
	payload := strings.Repeat("0123456789abcdef", mib/16)

	start := time.Now()
	if _, err := throttled.Write(context.Background(), "a.dat", strings.NewReader(payload)); err != nil {
		t.Fatal(err)
	}
	rc, err := throttled.Open(context.Background(), "a.dat")
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	got, err := io.ReadAll(rc)
	if err != nil || string(got) != payload {
		t.Fatalf("read back %d bytes, %v; want the file intact", len(got), err)
	}
	// 2 MiB at 4 MiB/s, less the first burst: 0.4s at the very least.
	if elapsed := time.Since(start); elapsed < 350*time.Millisecond {
		t.Errorf("2 MiB at 4 MiB/s took %v, which is faster than the limit", elapsed)
	}
}
