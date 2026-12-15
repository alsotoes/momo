package common

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// IdleTimeoutConn wraps a net.Conn to provide a rolling idle timeout.
// Every successful Read or Write resets the deadline, preventing slowloris
// attacks without interrupting large, active file transfers.
// An optional absolute deadline can be set to enforce a maximum connection duration.
type IdleTimeoutConn struct {
	net.Conn
	timeout          time.Duration
	absoluteDeadline atomic.Pointer[time.Time]
	operationRead    atomic.Int64
	operationWrite   atomic.Int64
	lastReadRefresh  atomic.Int64
	lastWriteRefresh atomic.Int64
	broken           atomic.Bool
}

// NewIdleTimeoutConn creates a new IdleTimeoutConn.
func NewIdleTimeoutConn(conn net.Conn, timeout time.Duration) *IdleTimeoutConn {
	return &IdleTimeoutConn{Conn: conn, timeout: timeout}
}

// SetAbsoluteDeadline sets an absolute hard deadline for the connection.
// If the absolute deadline is reached, reads and writes will fail regardless of idle activity.
func (c *IdleTimeoutConn) SetAbsoluteDeadline(t time.Time) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Panic recovered in IdleTimeoutConn.SetAbsoluteDeadline: %v", r)
			c.broken.Store(true)
			if c.Conn != nil {
				c.Conn.Close()
			}
		}
	}()

	c.absoluteDeadline.Store(&t)

	// 🛡️ Sentinel: Immediately apply the new deadline to the underlying connection.
	// Since applyDeadlines amortizes updates (skipping 63 of 64 calls), failing to
	// explicitly update here leaves the connection with a potentially stale, strict
	// handshake deadline, causing valid large file transfers to drop prematurely (DoS).
	now := time.Now()
	deadline := now.Add(c.timeout)
	if !t.IsZero() && t.Before(deadline) {
		deadline = t
	}
	for _, op := range []int64{c.operationRead.Load(), c.operationWrite.Load()} {
		if op != 0 {
			if d := time.Unix(0, op); d.Before(deadline) {
				deadline = d
			}
		}
	}
	c.Conn.SetDeadline(deadline)
}

// effectiveDeadline combines the rolling idle timeout, the absolute
// connection deadline, and an optional explicit operation deadline.
func (c *IdleTimeoutConn) effectiveDeadline(now time.Time, isRead bool) time.Time {
	deadline := now.Add(c.timeout)
	if dp := c.absoluteDeadline.Load(); dp != nil && !dp.IsZero() && dp.Before(deadline) {
		deadline = *dp
	}
	op := c.operationWrite.Load()
	if isRead {
		op = c.operationRead.Load()
	}
	if op != 0 {
		if d := time.Unix(0, op); d.Before(deadline) {
			deadline = d
		}
	}
	return deadline
}

// SetReadDeadline sets an explicit read operation deadline. A zero time
// clears it and returns to the rolling idle bound.
func (c *IdleTimeoutConn) SetReadDeadline(t time.Time) error {
	return c.setOperationDeadline(true, t)
}

// SetWriteDeadline sets an explicit write operation deadline. A zero time
// clears it and returns to the rolling idle bound.
func (c *IdleTimeoutConn) SetWriteDeadline(t time.Time) error {
	return c.setOperationDeadline(false, t)
}

func (c *IdleTimeoutConn) setOperationDeadline(isRead bool, t time.Time) error {
	var n int64
	if !t.IsZero() {
		n = t.UnixNano()
	}
	if isRead {
		c.operationRead.Store(n)
	} else {
		c.operationWrite.Store(n)
	}
	if c.Conn == nil {
		return fmt.Errorf("idle timeout conn has no underlying connection: %w", syscall.EIO)
	}
	deadline := c.effectiveDeadline(time.Now(), isRead)
	if isRead {
		return c.Conn.SetReadDeadline(deadline)
	}
	return c.Conn.SetWriteDeadline(deadline)
}

func (c *IdleTimeoutConn) applyDeadlines(isRead bool) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Panic recovered in IdleTimeoutConn.applyDeadlines: %v", r)
			c.broken.Store(true)
			if c.Conn != nil {
				c.Conn.Close()
			}
		}
	}()

	var lastRefresh *atomic.Int64
	if isRead {
		lastRefresh = &c.lastReadRefresh
	} else {
		lastRefresh = &c.lastWriteRefresh
	}

	now := time.Now()
	// ⚡ Bolt: Amortize the cost of updating deadlines by refreshing, at most,
	// once per amortization window based on elapsed time rather than call count.
	// Counting calls (e.g. every 64th call) breaks slow-but-progressing
	// connections: a link delivering 1 byte/sec only advances the deadline every
	// 64 seconds, exceeding a 30s timeout and killing a live transfer. A time
	// window keeps the deadline within `refresh` of real data progress, so
	// healthy slow links survive while idle connections still time out. This
	// still avoids time.Now()/SetDeadline syscalls on high-throughput paths.
	refresh := c.timeout / 4
	if prev := lastRefresh.Load(); prev != 0 && now.Sub(time.Unix(0, prev)) < refresh {
		return
	}
	lastRefresh.Store(now.UnixNano())

	deadline := c.effectiveDeadline(now, isRead)
	if isRead {
		c.Conn.SetReadDeadline(deadline)
	} else {
		c.Conn.SetWriteDeadline(deadline)
	}
}

// Read reads data from the connection and resets the read deadline.
func (c *IdleTimeoutConn) Read(b []byte) (n int, err error) {
	defer RecoverErr("IdleTimeoutConn.Read", &err)

	if c.broken.Load() {
		return 0, fmt.Errorf("connection broken: %w", syscall.EIO)
	}

	c.applyDeadlines(true)
	n, err = c.Conn.Read(b)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		if isTimeout(err) {
			err = fmt.Errorf("%w: %w", err, syscall.ETIMEDOUT)
		} else {
			// Unify with Write's non-timeout errno (fix #641): both
			// surface generic I/O failures as EIO.
			err = fmt.Errorf("%w: %w", err, syscall.EIO)
		}
	}
	return n, err
}

// Write writes data to the connection and resets the write deadline.
func (c *IdleTimeoutConn) Write(b []byte) (n int, err error) {
	defer RecoverErr("IdleTimeoutConn.Write", &err)

	if c.broken.Load() {
		return 0, fmt.Errorf("connection broken: %w", syscall.EIO)
	}

	c.applyDeadlines(false)
	n, err = c.Conn.Write(b)
	if err != nil {
		if isTimeout(err) {
			err = fmt.Errorf("%w: %w", err, syscall.ETIMEDOUT)
		} else {
			err = fmt.Errorf("%w: %w", err, syscall.EIO)
		}
	}
	return n, err
}

// DefaultDialTimeout is the outbound dial timeout when config is absent.
const DefaultDialTimeout = 10 * time.Second

// DefaultIdleTimeout is the outbound idle timeout when config is absent.
const DefaultIdleTimeout = 30 * time.Second

// DefaultNativeControlTimeout is the native protocol short control deadline.
const DefaultNativeControlTimeout = 5 * time.Second

// DefaultNativeOperationTimeout is the native protocol longer operation deadline.
const DefaultNativeOperationTimeout = 10 * time.Second

// DefaultS3ReadHeaderTimeout is the S3 HTTP header/response deadline when config is absent.
const DefaultS3ReadHeaderTimeout = 10 * time.Second

// DefaultQUICAcceptTimeout is the QUIC listener accept bound when config is absent.
const DefaultQUICAcceptTimeout = 30 * time.Second

// DialTimeout returns the configured outbound dial timeout or the default.
func (c Configuration) DialTimeout() time.Duration {
	if c.Server.DialTimeoutSeconds > 0 {
		return time.Duration(c.Server.DialTimeoutSeconds) * time.Second
	}
	return DefaultDialTimeout
}

// IdleTimeout returns the configured outbound idle timeout or the default.
func (c Configuration) IdleTimeout() time.Duration {
	if c.Server.IdleTimeoutSeconds > 0 {
		return time.Duration(c.Server.IdleTimeoutSeconds) * time.Second
	}
	return DefaultIdleTimeout
}

// NativeControlTimeout returns the configured native control timeout or the default.
func (c Configuration) NativeControlTimeout() time.Duration {
	if c.Server.NativeControlTimeoutSeconds > 0 {
		return time.Duration(c.Server.NativeControlTimeoutSeconds) * time.Second
	}
	return DefaultNativeControlTimeout
}

// NativeOperationTimeout returns the configured native operation timeout or the default.
func (c Configuration) NativeOperationTimeout() time.Duration {
	if c.Server.NativeOperationTimeoutSeconds > 0 {
		return time.Duration(c.Server.NativeOperationTimeoutSeconds) * time.Second
	}
	return DefaultNativeOperationTimeout
}

// S3ReadHeaderTimeout returns the configured S3 header timeout or the default.
func (c Configuration) S3ReadHeaderTimeout() time.Duration {
	if c.S3.ReadHeaderTimeoutSeconds > 0 {
		return time.Duration(c.S3.ReadHeaderTimeoutSeconds) * time.Second
	}
	return DefaultS3ReadHeaderTimeout
}

// QUICAcceptTimeout returns the configured QUIC accept timeout or the default.
func (c Configuration) QUICAcceptTimeout() time.Duration {
	if c.Server.QUICAcceptTimeoutSeconds > 0 {
		return time.Duration(c.Server.QUICAcceptTimeoutSeconds) * time.Second
	}
	return DefaultQUICAcceptTimeout
}

// DialSocket connects to the given address.
// It returns a net.Conn or an error.
func DialSocket(servAddr string) (conn net.Conn, err error) {
	return DialSocketWithContext(context.Background(), servAddr)
}

// DialSocketWithContext connects to the given address with a context-derived timeout.
// If the context has a deadline, it is used; otherwise a 10s default is applied.
func DialSocketWithContext(ctx context.Context, servAddr string) (conn net.Conn, err error) {
	return DialSocketWithContextAndTimeouts(ctx, servAddr, DefaultDialTimeout, DefaultIdleTimeout)
}

// DialSocketWithContextAndTimeouts is DialSocketWithContext with explicit dial
// and idle timeouts, so outbound connections honour configuration.
func DialSocketWithContextAndTimeouts(ctx context.Context, servAddr string, dialTimeout, idleTimeout time.Duration) (conn net.Conn, err error) {
	defer RecoverErr("DialSocketWithContextAndTimeouts", &err)

	if dialTimeout <= 0 {
		dialTimeout = DefaultDialTimeout
	}
	if idleTimeout <= 0 {
		idleTimeout = DefaultIdleTimeout
	}
	dialer := net.Dialer{Timeout: dialTimeout}
	connection, dErr := dialer.DialContext(ctx, "tcp", servAddr)
	if dErr != nil {
		conn = nil
		if isTimeout(dErr) {
			err = fmt.Errorf("Dial timeout: %v: %w", dErr, syscall.ETIMEDOUT)
		} else {
			errStr := dErr.Error()
			if strings.Contains(errStr, "connection refused") || errors.Is(dErr, syscall.ECONNREFUSED) {
				err = fmt.Errorf("Dial refused: %v: %w", dErr, syscall.ECONNREFUSED)
			} else if strings.Contains(errStr, "no route to host") || errors.Is(dErr, syscall.EHOSTUNREACH) {
				err = fmt.Errorf("Dial host unreachable: %v: %w", dErr, syscall.EHOSTUNREACH)
			} else {
				err = fmt.Errorf("Dial aborted: %v: %w", dErr, syscall.ECONNABORTED)
			}
		}
		return conn, err
	}

	// 🛡️ Sentinel: Wrap outbound connections with an idle timeout to prevent goroutine leaks
	// and Denial of Service (DoS) from malicious or unresponsive peers.
	conn = NewIdleTimeoutConn(connection, idleTimeout)
	err = nil
	return conn, err
}

func isTimeout(err error) bool {
	if err == nil {
		return false
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return true
	}
	return false
}
