// Package server provides the core functionality for the momo server.
package server

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/client"
	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/storage"
	"github.com/alsotoes/momo/src/transport"
	"go.uber.org/goleak"
)

// mockConnect is a mock implementation of Connect for testing.
func mockConnect(wg *sync.WaitGroup, cfg common.Configuration, filePath string, opts client.ConnectOptions) (err error) {
	defer wg.Done()
	// In a real test, you might add more logic here to simulate the client's behavior
	return nil
}

// mockGetFile is a mock implementation of getFile for testing.
func mockGetFile(comm transport.Communicator, store storage.Store, fileName string, expectedHash string, fileSize int64) error {
	// This mock function will consume exactly fileSize bytes from the connection.
	_, err := io.CopyN(io.Discard, comm, fileSize)
	if err != nil {
		// This can happen if the client closes the connection prematurely.
		// For this test's purpose, we can ignore the error.
	}
	return nil
}

// handleConnection is a testable version of the connection handling logic inside Daemon.
func handleConnection(t *testing.T, connection net.Conn, cfg common.Configuration, serverId int, state *ReplicationState) {
	daemons := cfg.Daemons
	var replicationMode int
	var success bool
	comm := transport.NewMomoTCPCommunicator(connection)
	defer func() {
		if success {
			comm.SendACK(serverId)
		}
		comm.Close()
	}()

	expectedAuthToken := []byte(common.PadString(cfg.Global.AuthToken, common.AuthTokenLength))

	// HandshakeServer performs the server-side handshake: receives AuthToken + Timestamp + RequestedMode
	replicationMode, timestamp, err := comm.HandshakeServer(expectedAuthToken)
	if err != nil {
		t.Logf("Handshake failed: %v", err)
		return
	}

	// The rest of the logic from the original Daemon function
	repState := state.snapshot()
	// Direct (non-peer) client connections use local state, mirroring the real
	// Daemon's IsPeer() decision (CVE-007). The timestamp-freshness check now
	// rejects the fixed DummyEpoch sentinel (issue #657), so this simplified
	// harness must not key primary/secondary off the timestamp value.
	if !comm.IsPeer() {
		replicationMode = repState.New
	}

	comm.SendReplicationMode(replicationMode)

	metadata, err := comm.ReceiveMetadata()
	if err != nil {
		t.Logf("Error getting metadata: %v", err)
		return
	}

	// Send metadata status
	comm.SendMetadataStatus(transport.MetadataStatusSendPayload)

	var wg sync.WaitGroup

	// Create a temporary directory for the test
	tempDir := t.TempDir()
	daemons[serverId].Data = tempDir
	store, err := storage.NewCASStore(tempDir)
	if err != nil {
		t.Fatalf("Failed to create CAS store: %v", err)
	}
	defer store.Close()

	originalConnect := connectToPeer
	connectToPeer = mockConnect
	defer func() { connectToPeer = originalConnect }()

	switch replicationMode {
	case common.ReplicationNone:
		mockGetFile(comm, store, metadata.Name, metadata.Hash, metadata.Size)
	case common.ReplicationChain:
		if serverId == 1 {
			wg.Add(1)
			mockGetFile(comm, store, metadata.Name, metadata.Hash, metadata.Size)
			_ = connectToPeer(&wg, cfg, daemons[1].Data+"/"+metadata.Name, client.ConnectOptions{ServerID: 2, Timestamp: timestamp, ReplicationFactor: cfg.Global.ReplicationFactor})
			wg.Wait()
		} else {
			wg.Add(1)
			mockGetFile(comm, store, metadata.Name, metadata.Hash, metadata.Size)
			_ = connectToPeer(&wg, cfg, daemons[0].Data+"/"+metadata.Name, client.ConnectOptions{ServerID: 1, Timestamp: timestamp, ReplicationFactor: cfg.Global.ReplicationFactor})
			wg.Wait()
		}
	case common.ReplicationSplay:
		wg.Add(2)
		mockGetFile(comm, store, metadata.Name, metadata.Hash, metadata.Size)
		go func() {
			_ = connectToPeer(&wg, cfg, daemons[0].Data+"/"+metadata.Name, client.ConnectOptions{ServerID: 1, Timestamp: timestamp, ReplicationFactor: cfg.Global.ReplicationFactor})
		}()
		go func() {
			_ = connectToPeer(&wg, cfg, daemons[0].Data+"/"+metadata.Name, client.ConnectOptions{ServerID: 2, Timestamp: timestamp, ReplicationFactor: cfg.Global.ReplicationFactor})
		}()
		wg.Wait()
	}
	success = true
}

func TestDaemonLogic(t *testing.T) {
	// Setup common test data
	daemons := []*common.Daemon{
		{Host: "127.0.0.1:0", Data: ""},
		{Host: "127.0.0.1:0", Data: ""},
		{Host: "127.0.0.1:0", Data: ""},
	}

	fileContent := "hello world"
	tempFile, err := os.CreateTemp("", "testfile-*.txt")
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	defer os.Remove(tempFile.Name())

	// The temp file path contains directories. Our code correctly prevents
	// path traversal, so we can't send a full path over the network.
	// We need to just send the base name for the test.
	fileName := filepath.Base(tempFile.Name())
	// But we still need the full path to create the local hash/file. Let's write to it.
	tempFile.Write([]byte(fileContent))
	tempFile.Close()

	hash, _ := common.HashFile(tempFile.Name())

	testCases := []struct {
		name                string
		ReplicationMode     int
		serverId            int
		expectedAck         string
		expectedReplication int
	}{
		{"ReplicationNone", common.ReplicationNone, 0, "ACK\x00", common.ReplicationNone},
		{"ReplicationSplay", common.ReplicationSplay, 0, "ACK\x00", common.ReplicationSplay},
		{"ReplicationChain", common.ReplicationChain, 1, "ACK\x01", common.ReplicationChain},
	}

	authToken := "a1b2c3d4e5f6g7h8i9j0k1l2m3n4o5p6q7r8s9t0u1v2w3x4y5z6a1b2c3d4e5f6" // notsecret
	cfg := common.Configuration{
		Daemons: daemons,
		Global: common.ConfigurationGlobal{
			AuthToken: authToken,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			state := NewReplicationState()
			state.set(tc.ReplicationMode, 0)
			client, server := net.Pipe()

			serverDone := make(chan struct{})
			go func() {
				handleConnection(t, server, cfg, tc.serverId, state)
				close(serverDone)
			}()

			// Test Execution
			client.Write([]byte(common.PadString(authToken, common.AuthTokenLength)))
			timestamp := strconv.FormatInt(time.Now().UnixNano(), 10)
			client.Write([]byte(timestamp))
			// ⚡ Bolt: Send the 84th byte (RequestedMode = 0)
			client.Write([]byte("0"))

			replicationModeBuf := make([]byte, 1)
			client.Read(replicationModeBuf)
			replicationMode, _ := strconv.Atoi(string(replicationModeBuf))

			if replicationMode != tc.expectedReplication {
				t.Errorf("Expected replication mode %d, got %d", tc.expectedReplication, replicationMode)
			}

			// Send metadata
			client.Write([]byte(hash))
			fileNameBytes := make([]byte, common.FileInfoLength)
			copy(fileNameBytes, fileName)
			client.Write(fileNameBytes)
			fileSizeBytes := make([]byte, common.FileInfoLength)
			copy(fileSizeBytes, strconv.Itoa(len(fileContent)))
			client.Write(fileSizeBytes)

			// ⚡ Bolt: Read the Metadata Status byte
			statusBuf := make([]byte, 1)
			client.Read(statusBuf)
			if statusBuf[0] != transport.MetadataStatusSendPayload {
				t.Errorf("Expected status %d, got %d", transport.MetadataStatusSendPayload, statusBuf[0])
			}

			// Send file content
			file, _ := os.Open(tempFile.Name())
			filedata := make([]byte, len(fileContent))
			file.Read(filedata)
			client.Write(filedata)

			ackBuf := make([]byte, len(tc.expectedAck))
			client.Read(ackBuf)

			if string(ackBuf) != tc.expectedAck {
				t.Errorf("Expected %s, got %s", tc.expectedAck, string(ackBuf))
			}

			client.Close()

			select {
			case <-serverDone:
			case <-time.After(2 * time.Second):
				t.Fatal("Test timed out, server goroutine is likely deadlocked.")
			}
		})
	}
}

func TestUnauthenticatedConnection(t *testing.T) {
	daemons := []*common.Daemon{{Host: "127.0.0.1:0", Data: ""}}
	authToken := "a1b2c3d4e5f6g7h8i9j0k1l2m3n4o5p6q7r8s9t0u1v2w3x4y5z6a1b2c3d4e5f6" // notsecret
	wrongToken := "wrong_token_wrong_token_wrong_token_wrong_token_wrong_token_wro"
	cfg := common.Configuration{
		Daemons: daemons,
		Global: common.ConfigurationGlobal{
			AuthToken: authToken,
		},
	}

	client, server := net.Pipe()
	serverDone := make(chan struct{})
	go func() {
		handleConnection(t, server, cfg, 0, NewReplicationState())
		close(serverDone)
	}()

	// Try with wrong token
	client.Write([]byte(common.PadString(wrongToken, common.AuthTokenLength)))

	// Attempt to read something (e.g., replication mode) - should fail because server closes connection
	replicationModeBuf := make([]byte, 1)
	client.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	_, err := client.Read(replicationModeBuf)
	if err == nil {
		t.Error("Expected error (connection closed) when using wrong AuthToken, but read was successful")
	}

	client.Close()
	<-serverDone
}

func TestServer_ExtraEdgeCases(t *testing.T) {
	defer goleak.VerifyNone(t)

	// 1. Replication state is per-instance and isolated (Rule 4, #1149 Phase 3).
	st := NewReplicationState()
	st.set(common.ReplicationSplay, 987654321)
	if st.current() != common.ReplicationSplay {
		t.Errorf("Expected replication mode ReplicationSplay, got %d", st.current())
	}
	state := st.snapshot()
	if state.New != common.ReplicationSplay || state.TimeStamp != 987654321 {
		t.Errorf("snapshot returned incorrect state: %+v", state)
	}
	if other := NewReplicationState(); other.current() != common.ReplicationNone {
		t.Errorf("state leaked across instances: %d", other.current())
	}

	// 2. Test Daemon with out of range server ID
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg := common.Configuration{
		Daemons: []*common.Daemon{
			{Host: "127.0.0.1:0", Data: ""},
		},
	}
	err := Daemon(ctx, cfg, -1, NewReplicationState())
	if err == nil {
		t.Errorf("Expected error for out of range server ID, got nil")
	}
	err = Daemon(ctx, cfg, 5, NewReplicationState())
	if err == nil {
		t.Errorf("Expected error for out of range server ID, got nil")
	}

	// 3. Test ChangeReplicationModeServer Port Contention
	// Start a listener on a port
	ln, errListener := net.Listen("tcp", "127.0.0.1:0")
	if errListener != nil {
		t.Fatalf("Failed to listen: %v", errListener)
	}
	defer ln.Close()
	addr := ln.Addr().String()

	cfgConflict := common.Configuration{
		Global: common.ConfigurationGlobal{AuthToken: "token"},
		Daemons: []*common.Daemon{
			{ChangeReplication: addr},
		},
	}

	err = ChangeReplicationModeServer(ctx, cfgConflict, 0, 12345, NewReplicationState())
	if err == nil {
		t.Errorf("Expected listening error on port contention, got nil")
	}

	// 4. Test ChangeReplicationModeClient with unreachable address
	cfgUnreachable := common.Configuration{
		Global: common.ConfigurationGlobal{AuthToken: "a1b2c3d4e5f6g7h8i9j0k1l2m3n4o5p6q7r8s9t0u1v2w3x4y5z6a1b2c3d4e5f6"}, // notsecret
		Daemons: []*common.Daemon{
			{ChangeReplication: "127.0.0.1:59999"},
		},
	}
	factory := transport.NewProtocolFactory(cfgUnreachable)
	ChangeReplicationModeClient(factory, []byte("{}"), 0)
}
