package transport

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"syscall"

	"github.com/alsotoes/momo/src/common"
)

const maxUploadFeedbackPayload = 4096

// serveNativeFeedback handles the trusted client PrimarySplay feedback control
// request. It always writes a status byte ('0' ok, '1' refused) and returns
// ErrRequestHandled so the connection closes cleanly.
func serveNativeFeedback(conn nativeControlConn, deps *nativeControlDeps) error {
	conn.setControlReadDeadline()
	fb, err := readUploadFeedback(conn)
	if err == nil {
		if deps.feedbackSink == nil {
			err = fmt.Errorf("upload feedback sink not configured: %w", syscall.EACCES)
		} else {
			err = deps.feedbackSink.RecordUploadFeedback(fb)
		}
	}
	conn.setControlWriteDeadline()
	if err != nil {
		_ = writeStatusByte(conn, '1')
		return ErrRequestHandled
	}
	_ = writeStatusByte(conn, '0')
	return ErrRequestHandled
}

func readUploadFeedback(r io.Reader) (common.UploadFeedback, error) {
	var lenBuf [4]byte
	if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
		return common.UploadFeedback{}, fmt.Errorf("read upload feedback length: %v: %w", err, syscall.EBADMSG)
	}
	n := binary.BigEndian.Uint32(lenBuf[:])
	if n == 0 || int(n) > maxUploadFeedbackPayload {
		return common.UploadFeedback{}, fmt.Errorf("invalid upload feedback length %d: %w", n, syscall.EBADMSG)
	}
	payload := make([]byte, int(n))
	if _, err := io.ReadFull(r, payload); err != nil {
		return common.UploadFeedback{}, fmt.Errorf("read upload feedback payload: %v: %w", err, syscall.EBADMSG)
	}
	var fb common.UploadFeedback
	if err := json.Unmarshal(payload, &fb); err != nil {
		return common.UploadFeedback{}, fmt.Errorf("decode upload feedback: %v: %w", err, syscall.EBADMSG)
	}
	if err := fb.Validate(); err != nil {
		return common.UploadFeedback{}, err
	}
	return fb, nil
}

// sendNativeUploadFeedback sends the feedback control request and waits for
// the server's status byte. The caller owns the connection lifecycle.
func sendNativeUploadFeedback(rw io.ReadWriter, authToken string, timestamp int64, fb common.UploadFeedback, challenge bool) error {
	if err := fb.Validate(); err != nil {
		return err
	}
	payload, err := json.Marshal(fb)
	if err != nil {
		return fmt.Errorf("encode upload feedback: %w", syscall.EINVAL)
	}
	modeByte, err := encodeRequestedModeByte(common.ModeReplicationFeedback)
	if err != nil {
		return err
	}
	if err := writeUploadFeedbackHandshake(rw, authToken, timestamp, modeByte, challenge); err != nil {
		return err
	}
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(payload)))
	if _, err := rw.Write(lenBuf[:]); err != nil {
		return fmt.Errorf("send upload feedback length: %v: %w", err, syscall.EIO)
	}
	if _, err := rw.Write(payload); err != nil {
		return fmt.Errorf("send upload feedback payload: %v: %w", err, syscall.EIO)
	}
	var status [1]byte
	if _, err := io.ReadFull(rw, status[:]); err != nil {
		return fmt.Errorf("read upload feedback status: %v: %w", err, syscall.EBADMSG)
	}
	if status[0] != '0' {
		return fmt.Errorf("upload feedback refused: %w", syscall.EACCES)
	}
	return nil
}

func writeUploadFeedbackHandshake(rw io.ReadWriter, authToken string, timestamp int64, modeByte byte, challenge bool) error {
	if challenge {
		var hs [common.TimestampLength + 1]byte
		if err := common.WritePaddedInt(hs[:common.TimestampLength], timestamp, common.TimestampLength); err != nil {
			return err
		}
		hs[common.TimestampLength] = modeByte
		if _, err := rw.Write(hs[:]); err != nil {
			return fmt.Errorf("send upload feedback handshake: %v: %w", err, syscall.EIO)
		}
		return common.ChallengeResponseClient(rw, authToken)
	}
	var hs [common.AuthTokenLength + common.TimestampLength + 1]byte
	copy(hs[:common.AuthTokenLength], common.PadString(authToken, common.AuthTokenLength))
	if err := common.WritePaddedInt(hs[common.AuthTokenLength:], timestamp, common.TimestampLength); err != nil {
		return err
	}
	hs[common.AuthTokenLength+common.TimestampLength] = modeByte
	if _, err := rw.Write(hs[:]); err != nil {
		return fmt.Errorf("send upload feedback handshake: %v: %w", err, syscall.EIO)
	}
	return nil
}
