package client

import (
	"bytes"
	"crypto/subtle"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/transport"
	"go.uber.org/goleak"
)

func TestPadString(t *testing.T) {
	testCases := []struct {
		input    string
		length   int
		expected string
	}{
		{"test", 10, "test\x00\x00\x00\x00\x00\x00"},
		{"test", 4, "test"},
	}

	for _, tc := range testCases {
		result := common.PadString(tc.input, tc.length)
		if result != tc.expected {
			t.Errorf("Expected '%s', got '%s'", tc.expected, result)
		}
	}
}

func TestPadStringOverlongPanics(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Errorf("padString overlong input should panic")
		}
	}()
	common.PadString("longstring", 5)
}

func startMockServer(t *testing.T, authToken string, expectedMode int, delay time.Duration) (string, net.Listener) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Failed to start listener: %v", err)
	}
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()

		bufAuth := make([]byte, common.AuthTokenLength)
		io.ReadFull(conn, bufAuth)
		expectedAuthToken := []byte(common.PadString(authToken, common.AuthTokenLength))
		if subtle.ConstantTimeCompare(bufAuth, expectedAuthToken) != 1 {
			t.Logf("Server: Invalid AuthToken received: %s", string(bufAuth))
			return
		}

		buf := make([]byte, common.TimestampLength+1) // Read Timestamp (19) + RequestedMode (1)
		io.ReadFull(conn, buf)
		conn.Write([]byte(strconv.Itoa(expectedMode)))

		if expectedMode == common.ReplicationPrimarySplay {
			// Splay read dummy handshake for extra nodes
		}

		// Read file metadata
		bufHash := make([]byte, 64)
		io.ReadFull(conn, bufHash)
		bufName := make([]byte, common.FileInfoLength)
		io.ReadFull(conn, bufName)
		bufSize := make([]byte, common.FileInfoLength)
		io.ReadFull(conn, bufSize)

		// Send metadata status
		conn.Write([]byte{transport.MetadataStatusSendPayload})

		// Send ACK after a small delay
		time.Sleep(delay)
		_, _ = conn.Write([]byte("ACK0"))
	}()
	return ln.Addr().String(), ln
}

func startDummyServer(t *testing.T, authToken string) (string, net.Listener) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Failed to start listener: %v", err)
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				// Just read and respond basic handshake then ACK
				bufAuth := make([]byte, common.AuthTokenLength)
				io.ReadFull(c, bufAuth)
				expectedAuthToken := []byte(common.PadString(authToken, common.AuthTokenLength))
				if subtle.ConstantTimeCompare(bufAuth, expectedAuthToken) != 1 {
					t.Logf("Dummy Server: Invalid AuthToken received: %s", string(bufAuth))
					return
				}

				buf := make([]byte, common.TimestampLength+1) // Read Timestamp (19) + RequestedMode (1)
				io.ReadFull(c, buf)
				c.Write([]byte{byte(strconv.Itoa(common.ReplicationNone)[0])}) // Send as 1-byte ASCII

				// Wait for metadata
				bufHash := make([]byte, 64)
				io.ReadFull(c, bufHash)
				bufName := make([]byte, common.FileInfoLength)
				io.ReadFull(c, bufName)
				bufSize := make([]byte, common.FileInfoLength)
				io.ReadFull(c, bufSize)

				// Send metadata status
				c.Write([]byte{transport.MetadataStatusSendPayload})

				_, _ = c.Write([]byte("ACK0"))
			}(conn)
		}
	}()
	return ln.Addr().String(), ln
}

func TestConnect(t *testing.T) {
	authToken := "a1b2c3d4e5f6g7h8i9j0k1l2m3n4o5p6q7r8s9t0u1v2w3x4y5z6a1b2c3d4e5f6" // notsecret

	// Create a temp file to send
	file, err := os.CreateTemp("", "test_connect_*.txt")
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	defer os.Remove(file.Name())
	file.WriteString("test data")
	file.Close()

	// Normal Connect non-splay
	addr1, ln1 := startMockServer(t, authToken, common.ReplicationNone, 10*time.Millisecond)
	defer ln1.Close()

	daemons := []*common.Daemon{
		{Host: addr1, ChangeReplication: addr1, Data: "/tmp", Drive: "/dev/sda1"},
	}
	cfg := common.Configuration{
		Daemons: daemons,
		Global: common.ConfigurationGlobal{
			AuthToken: authToken,
		},
	}

	var wg sync.WaitGroup
	wg.Add(1)
	_ = Connect(&wg, cfg, file.Name(), ConnectOptions{RemotePath: "", ServerID: 0, Timestamp: time.Now().UnixNano(), RequestedMode: 0, ReplicationFactor: 3})
	wg.Wait()

	// Splay Connect
	addr2, ln2 := startDummyServer(t, authToken)
	defer ln2.Close()
	addr3, ln3 := startDummyServer(t, authToken)
	defer ln3.Close()

	daemonsSplay := []*common.Daemon{
		{Host: addr1, ChangeReplication: addr1, Data: "/tmp", Drive: "/dev/sda1"},
		{Host: addr2, ChangeReplication: addr2, Data: "/tmp", Drive: "/dev/sda1"},
		{Host: addr3, ChangeReplication: addr3, Data: "/tmp", Drive: "/dev/sda1"},
	}

	// For Splay, initial server needs to return common.ReplicationPrimarySplay (3)
	// We'll create a special listener
	lnSplay, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Failed to start listener: %v", err)
	}
	addrSplay := lnSplay.Addr().String()
	defer lnSplay.Close()

	go func() {
		conn, err := lnSplay.Accept()
		if err != nil {
			return
		}
		defer conn.Close()

		bufAuth := make([]byte, common.AuthTokenLength)
		io.ReadFull(conn, bufAuth)
		expectedAuthToken := []byte(common.PadString(authToken, common.AuthTokenLength))
		if subtle.ConstantTimeCompare(bufAuth, expectedAuthToken) != 1 {
			t.Logf("Splay Server: Invalid AuthToken received: %s", string(bufAuth))
			return
		}

		buf := make([]byte, common.TimestampLength+1) // Read Timestamp (19) + RequestedMode (1)
		io.ReadFull(conn, buf)
		conn.Write([]byte{byte(strconv.Itoa(common.ReplicationPrimarySplay)[0])}) // Send as 1-byte ASCII

		// Read file metadata
		bufHash := make([]byte, 64)
		io.ReadFull(conn, bufHash)
		bufName := make([]byte, common.FileInfoLength)
		io.ReadFull(conn, bufName)
		bufSize := make([]byte, common.FileInfoLength)
		io.ReadFull(conn, bufSize)

		// Send metadata status
		conn.Write([]byte{transport.MetadataStatusSendPayload})

		_, _ = conn.Write([]byte("ACK0"))
	}()

	daemonsSplay[0].Host = addrSplay
	cfgSplay := common.Configuration{
		Daemons: daemonsSplay,
		Global: common.ConfigurationGlobal{
			AuthToken: authToken,
		},
	}

	wg.Add(1)
	_ = Connect(&wg, cfgSplay, file.Name(), ConnectOptions{RemotePath: "", ServerID: 0, Timestamp: time.Now().UnixNano(), RequestedMode: 0, ReplicationFactor: 3})
	wg.Wait()
}

func TestSendFile(t *testing.T) {
	authToken := "a1b2c3d4e5f6g7h8i9j0k1l2m3n4o5p6q7r8s9t0u1v2w3x4y5z6a1b2c3d4e5f6" // notsecret

	file, err := os.CreateTemp("", "test_sendfile_*.txt")
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	defer os.Remove(file.Name())
	file.WriteString("test sendFile data")
	file.Close()

	addr, ln := startMockServer(t, authToken, 0, 10*time.Millisecond)
	defer ln.Close()

	conn, err := common.DialSocket(addr)
	if err != nil {
		t.Fatalf("Failed to dial: %v", err)
	}

	// First, send the AuthToken
	conn.Write([]byte(authToken))

	// Skip the initial timestamp and requestedMode read/write
	conn.Write([]byte(common.PadString("123", common.TimestampLength)))
	conn.Write([]byte{0}) // RequestedMode
	io.ReadFull(conn, make([]byte, 1))

	var wg sync.WaitGroup
	wg.Add(1)

	fileInfo, err := os.Stat(file.Name())
	if err != nil {
		t.Fatalf("Failed to stat file: %v", err)
	}
	fileHash, err := common.HashFile(file.Name())
	if err != nil {
		t.Fatalf("Failed to hash file: %v", err)
	}
	meta := &common.FileMetadata{
		Name: fileInfo.Name(),
		Hash: fileHash,
		Size: fileInfo.Size(),
	}

	comm := transport.NewMomoTCPCommunicator(conn)
	go func() {
		defer wg.Done()
		if sErr := sendFile(comm, file.Name(), meta, "", true); sErr != nil {
			t.Errorf("sendFile: %v", sErr)
		}
	}()
	wg.Wait()
}

func TestConnect_Errors(t *testing.T) {
	defer goleak.VerifyNone(t)

	cfg := common.Configuration{
		Global: common.ConfigurationGlobal{AuthToken: "token", Protocol: "momo-tcp"},
		Daemons: []*common.Daemon{
			{Host: "127.0.0.1:59999"}, // unreachable
		},
	}

	var wg sync.WaitGroup

	// 1. Non-existent file
	wg.Add(1)
	_ = Connect(&wg, cfg, "nonexistent-file.txt", ConnectOptions{RemotePath: "", ServerID: 0, Timestamp: 0, RequestedMode: 0, ReplicationFactor: 3})
	wg.Wait()

	// 2. Directory as file (will fail os.Stat or HashFile)
	tmpDir := t.TempDir()
	wg.Add(1)
	_ = Connect(&wg, cfg, tmpDir, ConnectOptions{RemotePath: "", ServerID: 0, Timestamp: 0, RequestedMode: 0, ReplicationFactor: 3})
	wg.Wait()

	// 3. Dial error (unreachable peer)
	wg.Add(1)
	file, err := os.CreateTemp("", "dummy-test-*.txt")
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	defer os.Remove(file.Name())
	_ = Connect(&wg, cfg, file.Name(), ConnectOptions{RemotePath: "", ServerID: 0, Timestamp: 0, RequestedMode: 0, ReplicationFactor: 3})
	wg.Wait()

	// 4. Invalid protocol error
	cfgInvalidProto := common.Configuration{
		Global: common.ConfigurationGlobal{AuthToken: "token", Protocol: "invalid-protocol"},
		Daemons: []*common.Daemon{
			{Host: "127.0.0.1:59999"},
		},
	}
	wg.Add(1)
	_ = Connect(&wg, cfgInvalidProto, file.Name(), ConnectOptions{RemotePath: "", ServerID: 0, Timestamp: 0, RequestedMode: 0, ReplicationFactor: 3})
	wg.Wait()

	// 5. Out of range server ID (negative)
	wg.Add(1)
	_ = Connect(&wg, cfg, file.Name(), ConnectOptions{RemotePath: "", ServerID: -5, Timestamp: 0, RequestedMode: 0, ReplicationFactor: 3})
	wg.Wait()

	// 6. Out of range server ID (too high)
	wg.Add(1)
	_ = Connect(&wg, cfg, file.Name(), ConnectOptions{RemotePath: "", ServerID: 50, Timestamp: 0, RequestedMode: 0, ReplicationFactor: 3})
	wg.Wait()
}

func TestSendFile_DeduplicationHit(t *testing.T) {
	defer goleak.VerifyNone(t)

	file, err := os.CreateTemp("", "test_dedup_*.txt")
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	defer os.Remove(file.Name())
	file.WriteString("test data")
	file.Close()

	fileInfo, err := os.Stat(file.Name())
	if err != nil {
		t.Fatalf("Failed to stat file: %v", err)
	}
	fileHash, err := common.HashFile(file.Name())
	if err != nil {
		t.Fatalf("Failed to hash file: %v", err)
	}
	meta := &common.FileMetadata{
		Name: fileInfo.Name(),
		Hash: fileHash,
		Size: fileInfo.Size(),
	}

	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		comm := transport.NewMomoTCPCommunicator(clientConn)
		if sErr := sendFile(comm, file.Name(), meta, "", true); sErr != nil {
			t.Errorf("sendFile: %v", sErr)
		}
	}()

	// Server side
	buf := make([]byte, 64+common.FileInfoLength+common.FileInfoLength)
	if _, err := io.ReadFull(serverConn, buf); err != nil {
		t.Fatalf("Server failed to read metadata: %v", err)
	}
	// Write SkipPayload status (2)
	serverConn.Write([]byte{2})
	// Write ACK
	_, _ = serverConn.Write([]byte("ACK0"))

	wg.Wait()
}

func TestSendFile_PanicRecovery(t *testing.T) {
	defer goleak.VerifyNone(t)

	file, err := os.CreateTemp("", "dummy-panic-*.txt")
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	defer os.Remove(file.Name())

	// Passing nil communicator with a valid file triggers a panic when comm is
	// used; sendFile must turn it into an error (Rule 37), not crash.
	if sErr := sendFile(nil, file.Name(), &common.FileMetadata{}, "", true); sErr == nil {
		t.Fatalf("sendFile with a nil communicator must return an error")
	}
}

// TestConnect_EncryptionStreamsToSpool is a regression test for issue #587:
// client.Connect must stream encryption to a temp spool file (chunk-bounded
// memory) rather than buffering the entire ciphertext in a bytes.Buffer.
// It verifies that (1) the wire payload is ciphertext (starts with stream
// version 0x02/0x03/0x04), (2) the plaintext never appears on the wire, and
// (3) the temp spool is cleaned up after the upload.
func TestConnect_EncryptionStreamsToSpool(t *testing.T) {
	defer goleak.VerifyNone(t)

	authToken := "a1b2c3d4e5f6g7h8i9j0k1l2m3n4o5p6q7r8s9t0u1v2w3x4y5z6a1b2c3d4e5f6" // notsecret
	plaintext := "e2e-streaming-regression-test-587"

	file, err := os.CreateTemp("", "test_enc_stream_*.txt")
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	defer os.Remove(file.Name())
	if _, err := file.WriteString(plaintext); err != nil {
		t.Fatalf("Failed to write plaintext: %v", err)
	}
	file.Close()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Failed to start listener: %v", err)
	}
	defer ln.Close()

	payloadCh := make(chan []byte, 1)

	go func() {
		defer func() {
			if r := recover(); r != nil {
				t.Logf("Mock server panic recovered: %v", r)
			}
		}()

		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()

		bufAuth := make([]byte, common.AuthTokenLength)
		if _, err := io.ReadFull(conn, bufAuth); err != nil {
			return
		}

		buf := make([]byte, common.TimestampLength+1)
		if _, err := io.ReadFull(conn, buf); err != nil {
			return
		}

		conn.Write([]byte("0"))

		metaBuf := make([]byte, 64+common.FileInfoLength+common.FileInfoLength)
		if _, err := io.ReadFull(conn, metaBuf); err != nil {
			return
		}

		sizeStr := strings.TrimRight(string(metaBuf[64+common.FileInfoLength:]), "\x00")
		payloadSize, err := strconv.Atoi(sizeStr)
		if err != nil || payloadSize <= 0 || payloadSize > common.MaxFileSize {
			return
		}

		conn.Write([]byte{transport.MetadataStatusSendPayload})

		payload := make([]byte, payloadSize)
		if _, err := io.ReadFull(conn, payload); err != nil {
			return
		}

		_, _ = conn.Write([]byte("ACK0"))

		payloadCh <- payload
	}()

	encKey := strings.Repeat("a", 64)
	cfg := common.Configuration{
		Daemons: []*common.Daemon{
			{Host: ln.Addr().String(), ChangeReplication: ln.Addr().String(), Data: "/tmp", Drive: "/dev/sda1"},
		},
		Global: common.ConfigurationGlobal{
			AuthToken:         authToken,
			Protocol:          "momo-tcp",
			EncryptionEnabled: true,
			EncryptionKey:     encKey,
			EncryptionTenant:  "default",
		},
	}

	stale, _ := filepath.Glob(filepath.Join(os.TempDir(), "momo-enc-*"))
	for _, s := range stale {
		os.Remove(s)
	}

	var wg sync.WaitGroup
	wg.Add(1)
	err = Connect(&wg, cfg, file.Name(), ConnectOptions{RemotePath: "", ServerID: 0, Timestamp: time.Now().UnixNano(), RequestedMode: 0, ReplicationFactor: 3})
	wg.Wait()
	if err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	select {
	case payload := <-payloadCh:
		if len(payload) == 0 {
			t.Fatal("Empty payload received")
		}
		if payload[0] != 0x02 && payload[0] != 0x03 && payload[0] != 0x04 {
			t.Errorf("Expected payload to start with a known stream version (0x02/0x03/0x04), got 0x%02x", payload[0])
		}
		if bytes.Contains(payload, []byte(plaintext)) {
			t.Error("FAIL: Plaintext leaked to wire (not encrypted)")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Mock server did not receive payload (timeout)")
	}

	leftover, _ := filepath.Glob(filepath.Join(os.TempDir(), "momo-enc-*"))
	if len(leftover) > 0 {
		t.Errorf("Temp spool files left behind: %v", leftover)
		for _, f := range leftover {
			os.Remove(f)
		}
	}
}
