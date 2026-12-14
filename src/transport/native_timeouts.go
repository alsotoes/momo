package transport

import (
	"time"

	"github.com/alsotoes/momo/src/common"
)

// nativeTimeouts holds the configured native protocol deadlines shared by the
// momo-tcp and momo-quic communicators (#1434).
type nativeTimeouts struct {
	controlTimeout   time.Duration
	operationTimeout time.Duration
	deadlineConn     *common.IdleTimeoutConn
}

func newNativeTimeouts(control, operation time.Duration, conn *common.IdleTimeoutConn) nativeTimeouts {
	if control <= 0 {
		control = common.DefaultNativeControlTimeout
	}
	if operation <= 0 {
		operation = common.DefaultNativeOperationTimeout
	}
	return nativeTimeouts{controlTimeout: control, operationTimeout: operation, deadlineConn: conn}
}

func nativeIdleTimeoutOrDefault(idle time.Duration) time.Duration {
	if idle <= 0 {
		return common.DefaultIdleTimeout
	}
	return idle
}

func (n nativeTimeouts) controlTimeoutOrDefault() time.Duration {
	if n.controlTimeout > 0 {
		return n.controlTimeout
	}
	return common.DefaultNativeControlTimeout
}

func (n nativeTimeouts) operationTimeoutOrDefault() time.Duration {
	if n.operationTimeout > 0 {
		return n.operationTimeout
	}
	return common.DefaultNativeOperationTimeout
}

func (n nativeTimeouts) setControlWriteDeadline() {
	if n.deadlineConn != nil {
		_ = n.deadlineConn.SetWriteDeadline(time.Now().Add(n.controlTimeoutOrDefault()))
	}
}

func (n nativeTimeouts) setControlReadDeadline() {
	if n.deadlineConn != nil {
		_ = n.deadlineConn.SetReadDeadline(time.Now().Add(n.controlTimeoutOrDefault()))
	}
}

func (n nativeTimeouts) setOperationReadDeadline() {
	if n.deadlineConn != nil {
		_ = n.deadlineConn.SetReadDeadline(time.Now().Add(n.operationTimeoutOrDefault()))
	}
}

func (n nativeTimeouts) clearWriteDeadline() {
	if n.deadlineConn != nil {
		_ = n.deadlineConn.SetWriteDeadline(time.Time{})
	}
}
