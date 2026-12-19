// Package daemon runs the root launchd service: poll loop plus socket server.
package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"sync"
	"time"

	"github.com/ame180/lidawake/internal/rpc"
	"github.com/ame180/lidawake/internal/session"
)

// requestTimeout bounds one client request, including socket I/O and the
// ioreg/pmset calls it makes (each bounded separately in package power).
const requestTimeout = 25 * time.Second

// MaxMinBattery is the highest battery cutoff start accepts, in percent.
const MaxMinBattery = 99

// Config holds daemon settings.
type Config struct {
	SocketPath   string
	AllowUID     int // socket owner; -1 = root only
	PollInterval time.Duration
	MaxAllowed   time.Duration
}

// Probe reads the live system state reported by status: the system-wide
// "disablesleep" flag and the battery.
type Probe interface {
	SleepDisabled(ctx context.Context) (bool, error)
	session.Battery
}

// Daemon serves the control socket and drives the session poll loop.
type Daemon struct {
	cfg   Config
	mgr   *session.Manager
	probe Probe
	log   *slog.Logger
}

// New returns a Daemon; call Run to start it.
func New(cfg Config, mgr *session.Manager, probe Probe, logger *slog.Logger) *Daemon {
	return &Daemon{cfg: cfg, mgr: mgr, probe: probe, log: logger}
}

// Run recovers persisted state, then serves until ctx is cancelled and all
// in-flight requests finish. Exiting does not touch pmset: launchd KeepAlive
// restarts the daemon and Recover resumes the session.
func (d *Daemon) Run(ctx context.Context) error {
	if err := d.mgr.Recover(ctx); err != nil {
		d.log.Error("recover", "err", err)
	}

	ln, err := d.listen()
	if err != nil {
		return err
	}
	defer os.Remove(d.cfg.SocketPath)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		d.pollLoop(ctx)
	}()

	go func() {
		<-ctx.Done()
		ln.Close()
	}()

	d.log.Info("listening", "socket", d.cfg.SocketPath, "allowUID", d.cfg.AllowUID)
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			d.log.Warn("accept", "err", err)
			// Avoid spinning on persistent errors such as EMFILE.
			select {
			case <-ctx.Done():
			case <-time.After(100 * time.Millisecond):
			}
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			// A request accepted before shutdown still completes.
			reqCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), requestTimeout)
			defer cancel()
			d.handle(reqCtx, conn)
		}()
	}
	wg.Wait()
	return nil
}

func (d *Daemon) listen() (net.Listener, error) {
	if err := os.Remove(d.cfg.SocketPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("remove stale socket: %w", err)
	}
	ln, err := net.Listen("unix", d.cfg.SocketPath)
	if err != nil {
		return nil, fmt.Errorf("listen: %w", err)
	}
	// macOS checks write permission on the socket file for connect().
	// 0600 + chown to the allowed user = only that user and root can talk to us.
	if err := os.Chmod(d.cfg.SocketPath, 0o600); err != nil {
		ln.Close()
		return nil, fmt.Errorf("chmod socket: %w", err)
	}
	if d.cfg.AllowUID >= 0 {
		if err := os.Chown(d.cfg.SocketPath, d.cfg.AllowUID, -1); err != nil {
			ln.Close()
			return nil, fmt.Errorf("chown socket: %w", err)
		}
	}
	return ln, nil
}

func (d *Daemon) pollLoop(ctx context.Context) {
	t := time.NewTicker(d.cfg.PollInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			d.mgr.Tick(ctx)
		}
	}
}

func (d *Daemon) handle(ctx context.Context, conn net.Conn) {
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	var req rpc.Request
	// Requests are a few dozen bytes; cap to avoid unbounded reads.
	if err := json.NewDecoder(io.LimitReader(conn, 4096)).Decode(&req); err != nil {
		d.reply(conn, rpc.Response{Error: "bad request: " + err.Error()})
		return
	}

	var err error
	switch req.Cmd {
	case rpc.CmdStart:
		// Compare in seconds: multiplying first could overflow into range.
		if req.MaxSeconds <= 0 || req.MaxSeconds > int64(d.cfg.MaxAllowed/time.Second) {
			err = fmt.Errorf("max duration must be between 1s and %gh", d.cfg.MaxAllowed.Hours())
			break
		}
		if req.MinBattery < 0 || req.MinBattery > MaxMinBattery {
			err = fmt.Errorf("min battery must be between 0 and %d", MaxMinBattery)
			break
		}
		_, err = d.mgr.Start(ctx, time.Duration(req.MaxSeconds)*time.Second, req.MinBattery, req.IgnoreLid)
	case rpc.CmdStop:
		_, err = d.mgr.Stop(ctx)
	case rpc.CmdExtend:
		if req.MaxSeconds <= 0 || req.MaxSeconds > int64(d.cfg.MaxAllowed/time.Second) {
			err = fmt.Errorf("extension must be between 1s and %gh", d.cfg.MaxAllowed.Hours())
			break
		}
		_, err = d.mgr.Extend(time.Duration(req.MaxSeconds)*time.Second, d.cfg.MaxAllowed)
	case rpc.CmdStatus:
	default:
		err = fmt.Errorf("unknown command %q", req.Cmd)
	}

	resp := rpc.Response{OK: err == nil, Status: d.status(ctx)}
	if err != nil {
		resp.Error = err.Error()
	}
	d.reply(conn, resp)
}

func (d *Daemon) status(ctx context.Context) rpc.Status {
	st := d.mgr.Status()
	disabled, err := d.probe.SleepDisabled(ctx)
	if err != nil {
		d.log.Warn("read pmset", "err", err)
	}
	// Battery errors are dropped, not logged: a Mac without a battery would
	// warn on every status call.
	percent, onBattery, _ := d.probe.Battery(ctx)
	return rpc.Status{
		Active:         st.Active,
		SeenClosed:     st.SeenClosed,
		StartedAt:      st.StartedAt,
		Deadline:       st.Deadline,
		MinBattery:     st.MinBattery,
		IgnoreLid:      st.IgnoreLid,
		SleepDisabled:  disabled,
		BatteryPercent: percent,
		OnBattery:      onBattery,
		LastEndReason:  string(st.LastEndReason),
		LastEndedAt:    st.LastEndedAt,
	}
}

func (d *Daemon) reply(conn net.Conn, resp rpc.Response) {
	if err := json.NewEncoder(conn).Encode(resp); err != nil {
		d.log.Warn("write response", "err", err)
	}
}
