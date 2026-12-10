//go:build windows

package cmd

import (
	"context"
	"errors"
	"strings"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"

	"github.com/Max0n-1027/goft/internal/i18n"
)

// defaultServiceName is the service's name when the service manager does not
// give one, which for a service registered in the usual way it always does.
const defaultServiceName = "goft"

// Event ids written to the Windows event log.
const (
	eventStarted     = 1
	eventStopped     = 2
	eventStartFailed = 3
)

// How a stop is reported to the service manager while the jobs finish the
// files they have under way: a fresh checkpoint every few seconds tells it the
// service is still making progress rather than hung.
const (
	stopWaitHint   = 30 * time.Second
	stopCheckpoint = 5 * time.Second
)

// underServiceManager reports whether goft was started by the Windows service
// manager.
func underServiceManager() bool {
	ok, err := svc.IsWindowsService()
	return err == nil && ok
}

// runUnderServiceManager runs the service on behalf of the Windows service
// manager, until it is told to stop.
//
// goft has no command of its own to register the service: it is registered
// with sc.exe create or New-Service like any other, to run goft.exe with -c
// and the configuration, and goft recognises the service manager when it is
// started by it. The name given to svc.Run does not matter for a service in a
// process of its own; the one the service was registered under arrives in
// Execute.
func runUnderServiceManager() error {
	if err := svc.Run(defaultServiceName, scmHandler{openEvents: openEvents}); err != nil {
		return startupError(err)
	}
	return nil
}

// scmHandler answers the service manager.
type scmHandler struct {
	// openEvents opens the event log the service reports to. The tests give
	// one that writes nothing, so that running them as an administrator does
	// not register an event log source on the machine.
	openEvents func(source string) eventWriter
}

// Execute starts the jobs, reports the service running once every one of
// them has started, and stops them when asked. Starting and stopping are
// written to the event log, where an administrator looks first; what the jobs
// do goes to their own logs.
func (h scmHandler) Execute(args []string, r <-chan svc.ChangeRequest, s chan<- svc.Status) (bool, uint32) {
	name := defaultServiceName
	if len(args) > 0 && args[0] != "" {
		name = args[0]
	}
	events := h.openEvents(name)
	defer events.Close()

	s <- svc.Status{State: svc.StartPending}

	cfg, err := loadConfig()
	if err == nil {
		err = requireLogFiles(cfg)
	}
	if err != nil {
		events.Error(eventStartFailed, tr.Sprintf("goft could not start: %s", tr.Error(err)))
		return true, 2
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() { done <- runService(ctx, cfg, func() { close(started) }) }()

	var (
		status = svc.Status{State: svc.StartPending}
		tick   <-chan time.Time
	)
	for {
		select {
		case <-started:
			started = nil
			status = svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
			s <- status
			names := make([]string, 0, len(cfg.Enabled()))
			for _, j := range cfg.Enabled() {
				names = append(names, j.Name)
			}
			events.Info(eventStarted, tr.Sprintf("goft is running %d job(s): %s", len(names), strings.Join(names, ", ")))

		case c := <-r:
			switch c.Cmd {
			case svc.Interrogate:
				s <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				if status.State == svc.StopPending {
					continue
				}
				status = svc.Status{State: svc.StopPending, WaitHint: uint32(stopWaitHint.Milliseconds())}
				s <- status
				cancel()
				t := time.NewTicker(stopCheckpoint)
				defer t.Stop()
				tick = t.C
			}

		case <-tick:
			status.CheckPoint++
			s <- status

		case err := <-done:
			if err != nil {
				events.Error(eventStartFailed, tr.Sprintf("goft could not start: %s", tr.Error(err)))
				code := uint32(2)
				var ee *exitError
				if errors.As(err, &ee) {
					code = uint32(ee.code)
				}
				return true, code
			}
			events.Info(eventStopped, tr.Text(i18n.N("goft stopped")))
			return false, 0
		}
	}
}

// eventWriter is the event log, or nothing when it cannot be opened: a
// service that cannot report its start is no reason not to start.
type eventWriter struct{ log *eventlog.Log }

// openEvents opens the Application event log with source, the service's name,
// as the source, registering the source first if need be.
func openEvents(source string) eventWriter {
	registerEventSource(source)
	l, err := eventlog.Open(source)
	if err != nil {
		return eventWriter{}
	}
	return eventWriter{log: l}
}

func (e eventWriter) Info(id uint32, msg string) {
	if e.log != nil {
		_ = e.log.Info(id, msg)
	}
}

func (e eventWriter) Error(id uint32, msg string) {
	if e.log != nil {
		_ = e.log.Error(id, msg)
	}
}

func (e eventWriter) Close() {
	if e.log != nil {
		_ = e.log.Close()
	}
}

// registerEventSource registers source with the Application event log, with
// EventCreate.exe, which every Windows has, as its message file: that is what
// lets Event Viewer show a message as goft wrote it rather than behind a note
// that its description cannot be found.
//
// A service registered with sc.exe has no source until its first start, when
// goft registers it. Registering needs an administrator, which LocalSystem is;
// a service that runs as an account that is not writes its events all the
// same, with that note. A source already registered is left as it is — Install
// refuses to touch one — and it outlives the service, so that the events it
// wrote stay readable.
func registerEventSource(source string) {
	_ = eventlog.InstallAsEventCreate(source, eventlog.Error|eventlog.Warning|eventlog.Info)
}
