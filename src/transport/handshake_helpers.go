package transport

import (
	"crypto/subtle"
	"fmt"
	"io"
	"log"
	"net"
	"syscall"

	"github.com/alsotoes/momo/src/common"
)

func parseHandshakeRequestedMode(requestedModeByte byte) (int, error) {
	switch requestedModeByte {
	case 'L', 'D', 'G', 'O', 'F':
		return int(requestedModeByte), nil
	}
	requestedMode := int(requestedModeByte - '0')
	if requestedMode < 0 || requestedMode > 9 {
		return 0, fmt.Errorf("invalid requested mode: %d: %w", requestedMode, syscall.EBADMSG)
	}
	return requestedMode, nil
}

func readChallengeHandshake(rw io.ReadWriter, expectedAuthToken []byte) (timestamp int64, requestedModeByte byte, isPeer bool, err error) {
	var handshakeBuf [common.TimestampLength + 1]byte
	if _, err := io.ReadFull(io.LimitReader(rw, common.TimestampLength+1), handshakeBuf[:]); err != nil {
		return 0, 0, false, fmt.Errorf("failed to read handshake: %v: %w", err, syscall.EBADMSG)
	}
	bufferTimestamp := handshakeBuf[:common.TimestampLength]
	requestedModeByte = handshakeBuf[common.TimestampLength]
	isPeer, authErr := common.ChallengeResponseServerPeer(rw, expectedAuthToken)
	if authErr != nil {
		return 0, 0, false, authErr
	}
	timestamp, err = common.SafeParseInt(bufferTimestamp)
	if err != nil {
		return 0, 0, false, fmt.Errorf("failed to parse timestamp: %v: %w", err, syscall.EBADMSG)
	}
	return timestamp, requestedModeByte, isPeer, nil
}

func readTokenHandshake(rw io.ReadWriter, expectedAuthToken []byte, remoteAddr net.Addr) (timestamp int64, requestedModeByte byte, isPeer bool, err error) {
	var handshakeBuf [common.AuthTokenLength + common.TimestampLength + 1]byte
	if _, err := io.ReadFull(io.LimitReader(rw, common.AuthTokenLength+common.TimestampLength+1), handshakeBuf[:]); err != nil {
		return 0, 0, false, fmt.Errorf("failed to read handshake: %v: %w", err, syscall.EBADMSG)
	}
	if len(handshakeBuf) < common.AuthTokenLength+common.TimestampLength+1 {
		return 0, 0, false, fmt.Errorf("handshake buffer too small: %w", syscall.EBADMSG)
	}
	bufferAuthToken := handshakeBuf[:common.AuthTokenLength]
	bufferTimestamp := handshakeBuf[common.AuthTokenLength : common.AuthTokenLength+common.TimestampLength]
	requestedModeByte = handshakeBuf[common.AuthTokenLength+common.TimestampLength]

	if subtle.ConstantTimeCompare(bufferAuthToken, expectedAuthToken) == 1 {
		isPeer = false
	} else if peerToken := common.DerivePeerToken(expectedAuthToken); subtle.ConstantTimeCompare(bufferAuthToken, peerToken) == 1 {
		isPeer = true
	} else {
		return 0, 0, false, syscall.EACCES
	}

	timestamp, err = common.SafeParseInt(bufferTimestamp)
	if err != nil {
		return 0, 0, false, fmt.Errorf("failed to parse timestamp: %v: %w", err, syscall.EBADMSG)
	}
	// 🛡️ issue #657: reject replayed handshakes carrying a stale timestamp.
	// The plaintext token+timestamp frame has no other anti-replay mechanism
	// (the challenge-response path already uses a random per-connection
	// challenge).
	if !checkHandshakeTimestampFresh(timestamp) {
		log.Printf("AUDIT: Handshake rejected stale timestamp from %s (freshness)", remoteAddr)
		return 0, 0, false, fmt.Errorf("handshake timestamp is not fresh: %w", syscall.EACCES)
	}
	return timestamp, requestedModeByte, isPeer, nil
}

func serverHandshake(rw io.ReadWriter, expectedAuthToken []byte, useChallenge bool, remoteAddr func() net.Addr, onPanic func(), setPeer func(bool), serveNative func(int) error) (requestedMode int, timestamp int64, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Recovered from panic in HandshakeServer: %v", r)
			if onPanic != nil {
				onPanic()
			}
			err = fmt.Errorf("panic in HandshakeServer: %v: %w", r, syscall.EIO)
		}
	}()

	var modeByte byte
	var isPeer bool
	if useChallenge {
		timestamp, modeByte, isPeer, err = readChallengeHandshake(rw, expectedAuthToken)
	} else {
		timestamp, modeByte, isPeer, err = readTokenHandshake(rw, expectedAuthToken, remoteAddr())
	}
	if err != nil {
		return 0, 0, err
	}
	if setPeer != nil {
		setPeer(isPeer)
	}
	requestedMode, err = parseHandshakeRequestedMode(modeByte)
	if err != nil {
		return 0, 0, err
	}
	if isNativeControlMode(requestedMode) {
		if err := serveNative(requestedMode); err != nil {
			return 0, 0, err
		}
		return 0, 0, nil
	}
	return requestedMode, timestamp, nil
}

func isNativeControlMode(mode int) bool {
	return mode == common.ModeList || mode == common.ModeDelete || mode == common.ModeGet ||
		mode == common.ModeOPRFEval || mode == common.ModeReplicationFeedback
}
