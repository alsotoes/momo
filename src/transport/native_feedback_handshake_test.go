package transport

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
)

func TestSendUploadFeedbackRoundTripTCPHandshake(t *testing.T) {
	authToken := common.PadString("a1b2c3d4e5f6g7h8i9j0k1l2m3n4o5p6q7r8s9t0u1v2w3x4y5z6a1b2c3d4e5f6", common.AuthTokenLength)
	sec1, sec2 := net.Pipe()
	defer func() { _ = sec1.Close() }()
	defer func() { _ = sec2.Close() }()

	serverComm := NewMomoTCPCommunicator(sec2)
	sink := &feedbackSink{}
	serverComm.SetUploadFeedbackSink(sink)
	serverErr := make(chan error, 1)
	go func() {
		_, _, err := serverComm.HandshakeServer([]byte(authToken))
		serverErr <- err
	}()

	fb := common.UploadFeedback{Mode: common.ReplicationPrimarySplay, Success: true, LatencyNs: 1000, Bytes: 64, Replicas: 3, Acked: 3}
	clientComm := NewMomoTCPCommunicator(sec1)
	clientErr := make(chan error, 1)
	go func() {
		clientErr <- clientComm.SendUploadFeedback(authToken, time.Now().UnixNano(), fb)
	}()
	if err := <-clientErr; err != nil {
		t.Fatalf("client feedback: %v", err)
	}
	if err := <-serverErr; !errors.Is(err, ErrRequestHandled) {
		t.Fatalf("server HandshakeServer err = %v", err)
	}
	if sink.got != fb {
		t.Fatalf("sink got %+v", sink.got)
	}
}

func TestSendUploadFeedbackStatusRefused(t *testing.T) {
	fb := common.UploadFeedback{Mode: common.ReplicationPrimarySplay, Success: true, LatencyNs: 1, Replicas: 1, Acked: 1}
	payload, _ := json.Marshal(fb)
	conn := &feedbackConn{}
	var l [4]byte
	binary.BigEndian.PutUint32(l[:], uint32(len(payload)))
	conn.read.Write(l[:])
	conn.read.Write(payload)
	conn.read.WriteByte('1')

	err := sendNativeUploadFeedback(conn, "tok", 1, common.UploadFeedback{Mode: common.ReplicationPrimarySplay, Success: true, LatencyNs: 1, Replicas: 1, Acked: 1}, false)
	if err == nil {
		t.Fatal("expected refusal error")
	}
	if _, err := io.Copy(io.Discard, &conn.read); err != nil {
		t.Fatal(err)
	}
}

func TestSendUploadFeedbackChallengeRoundTrip(t *testing.T) {
	authToken := "a1b2c3d4e5f6g7h8i9j0k1l2m3n4o5p6q7r8s9t0u1v2w3x4y5z6a1b2c3d4e5f6"
	sec1, sec2 := net.Pipe()
	defer func() { _ = sec1.Close() }()
	defer func() { _ = sec2.Close() }()
	serverComm := NewMomoTCPCommunicator(sec2)
	serverComm.SetChallengeResponse(true)
	sink := &feedbackSink{}
	serverComm.SetUploadFeedbackSink(sink)
	serverErr := make(chan error, 1)
	go func() {
		_, _, err := serverComm.HandshakeServer([]byte(common.PadString(authToken, common.AuthTokenLength)))
		serverErr <- err
	}()
	clientComm := NewMomoTCPCommunicator(sec1)
	clientComm.SetChallengeResponse(true)
	fb := common.UploadFeedback{Mode: common.ReplicationPrimarySplay, Success: true, LatencyNs: 500, Bytes: 12, Replicas: 2, Acked: 2}
	if err := clientComm.SendUploadFeedback(authToken, time.Now().UnixNano(), fb); err != nil {
		t.Fatalf("challenge feedback: %v", err)
	}
	if err := <-serverErr; !errors.Is(err, ErrRequestHandled) {
		t.Fatalf("server err = %v", err)
	}
	if sink.got != fb {
		t.Fatalf("sink got %+v", sink.got)
	}
}

func TestSendUploadFeedbackRejectsInvalid(t *testing.T) {
	sec1, sec2 := net.Pipe()
	defer func() { _ = sec1.Close() }()
	defer func() { _ = sec2.Close() }()
	comm := NewMomoTCPCommunicator(sec1)
	if err := comm.SendUploadFeedback("tok", 1, common.UploadFeedback{Mode: common.ReplicationChain}); err == nil {
		t.Fatal("expected validation error")
	}
}
