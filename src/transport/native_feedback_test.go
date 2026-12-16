package transport

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"syscall"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
)

type feedbackSink struct {
	got common.UploadFeedback
	err error
}

func (s *feedbackSink) RecordUploadFeedback(fb common.UploadFeedback) error {
	s.got = fb
	return s.err
}

type feedbackConn struct {
	read    bytes.Buffer
	written bytes.Buffer
}

func (c *feedbackConn) Read(p []byte) (int, error)               { return c.read.Read(p) }
func (c *feedbackConn) Write(p []byte) (int, error)              { return c.written.Write(p) }
func (c *feedbackConn) writeAuditLog(string, string, string)     {}
func (c *feedbackConn) setControlWriteDeadline()                 {}
func (c *feedbackConn) setControlReadDeadline()                  {}
func (c *feedbackConn) setOperationReadDeadline()                {}
func (c *feedbackConn) clearWriteDeadline()                      {}
func (c *feedbackConn) controlTimeoutOrDefault() time.Duration   { return 0 }
func (c *feedbackConn) operationTimeoutOrDefault() time.Duration { return 0 }

func feedbackFrame(t *testing.T, payload []byte) *feedbackConn {
	t.Helper()
	c := &feedbackConn{}
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(payload)))
	c.read.Write(lenBuf[:])
	c.read.Write(payload)
	return c
}

func TestServeNativeFeedbackSuccess(t *testing.T) {
	fb := common.UploadFeedback{Mode: common.ReplicationPrimarySplay, Success: true, LatencyNs: 100, Bytes: 10, Replicas: 3, Acked: 3}
	payload, _ := json.Marshal(fb)
	conn := feedbackFrame(t, payload)
	sink := &feedbackSink{}
	err := serveNativeFeedback(conn, &nativeControlDeps{feedbackSink: sink})
	if !errors.Is(err, ErrRequestHandled) {
		t.Fatalf("err = %v", err)
	}
	if sink.got != fb {
		t.Fatalf("sink got %+v", sink.got)
	}
	if conn.written.Len() != 1 || conn.written.Bytes()[0] != '0' {
		t.Fatalf("status = %q", conn.written.Bytes())
	}
}

func TestServeNativeFeedbackRefusals(t *testing.T) {
	payload, _ := json.Marshal(common.UploadFeedback{Mode: common.ReplicationPrimarySplay, Success: true, LatencyNs: 1, Replicas: 1, Acked: 1})
	cases := []struct {
		name string
		conn *feedbackConn
		deps *nativeControlDeps
	}{
		{"no sink", feedbackFrame(t, payload), &nativeControlDeps{}},
		{"sink error", feedbackFrame(t, payload), &nativeControlDeps{feedbackSink: &feedbackSink{err: errors.New("refused")}}},
		{"bad json", feedbackFrame(t, []byte("{")), &nativeControlDeps{feedbackSink: &feedbackSink{}}},
		{"bad feedback", feedbackFrame(t, []byte(`{"mode":1}`)), &nativeControlDeps{feedbackSink: &feedbackSink{}}},
		{"oversize", func() *feedbackConn {
			c := &feedbackConn{}
			var l [4]byte
			binary.BigEndian.PutUint32(l[:], 5000)
			c.read.Write(l[:])
			return c
		}(), &nativeControlDeps{feedbackSink: &feedbackSink{}}},
		{"short header", &feedbackConn{}, &nativeControlDeps{feedbackSink: &feedbackSink{}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := serveNativeFeedback(tc.conn, tc.deps)
			if !errors.Is(err, ErrRequestHandled) && !errors.Is(err, syscall.EBADMSG) {
				t.Fatalf("unexpected err %v", err)
			}
			if tc.conn.written.Len() != 1 || tc.conn.written.Bytes()[0] != '1' {
				t.Fatalf("expected refusal status, got %q", tc.conn.written.Bytes())
			}
		})
	}
}
