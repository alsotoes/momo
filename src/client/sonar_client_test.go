package client

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/alsotoes/momo/src/common"
	momocrypto "github.com/alsotoes/momo/src/crypto"
	"github.com/alsotoes/momo/src/transport"
)

type scriptedComm struct {
	transport.Communicator
	writeCalls int
	failWrite  int
	readData   []byte
}

func (c *scriptedComm) Write(p []byte) (int, error) {
	c.writeCalls++
	if c.writeCalls == c.failWrite {
		return 0, errors.New("write failed")
	}
	return len(p), nil
}
func (c *scriptedComm) Read(p []byte) (int, error) {
	if len(c.readData) == 0 {
		return 0, io.EOF
	}
	n := copy(p, c.readData)
	c.readData = c.readData[n:]
	return n, nil
}

type failingDst struct{}

func (failingDst) Write([]byte) (int, error) { return 0, errors.New("dst failed") }

func TestPrepareClientEncryptionErrors(t *testing.T) {
	cases := []common.Configuration{
		{Global: common.ConfigurationGlobal{E2EEKey: "short"}},
		{Global: common.ConfigurationGlobal{E2EEKey: strings.Repeat("z", 64)}},
		{Global: common.ConfigurationGlobal{E2EEKey: strings.Repeat("a", 64), OPRFEnabled: true}},
		{Global: common.ConfigurationGlobal{EncryptionEnabled: true, EncryptionKey: strings.Repeat("z", 64)}},
	}
	for _, cfg := range cases {
		if _, err := prepareClientEncryption(cfg); err == nil {
			t.Fatalf("expected encryption config error for %+v", cfg.Global)
		}
	}
	cfg := common.Configuration{Global: common.ConfigurationGlobal{EncryptionEnabled: true, EncryptionKey: strings.Repeat("a", 64), OPRFEnabled: true}}
	enc, err := prepareClientEncryption(cfg)
	if err != nil || enc.encCipher != nil {
		t.Fatalf("OPRF deferred cipher: enc=%+v err=%v", enc, err)
	}
	cfg.Global.OPRFEnabled = false
	if enc, err = prepareClientEncryption(cfg); err != nil || enc.encCipher == nil {
		t.Fatalf("standard cipher: enc=%+v err=%v", enc, err)
	}
}

func TestPrepareUploadAndMetadataErrors(t *testing.T) {
	tmp := t.TempDir()
	missing := filepath.Join(tmp, "missing")
	encCfg := common.Configuration{Global: common.ConfigurationGlobal{EncryptionEnabled: true, EncryptionKey: strings.Repeat("a", 64)}}
	if _, _, err := prepareUploadPayload(common.Configuration{}, missing, 0, clientEncryption{}); err == nil {
		t.Fatal("HashFile on missing path should fail")
	}
	if _, _, err := prepareUploadPayload(encCfg, missing, 0, clientEncryption{}); err == nil {
		t.Fatal("encrypted stat on missing path should fail")
	}
	if _, _, err := prepareEncryptedPayload(encCfg, tmp, 0, clientEncryption{}); err == nil {
		t.Fatal("encrypted spool on directory should fail")
	}
	file := filepath.Join(tmp, "f.txt")
	if err := os.WriteFile(file, []byte("hello"), 0644); err != nil {
		t.Fatal(err)
	}
	oprfCfg := encCfg
	oprfCfg.Global.OPRFEnabled = true
	oprfCfg.Global.Protocol = "momo-tcp"
	oprfCfg.Daemons = []*common.Daemon{{Host: "127.0.0.1:1"}}
	if _, _, err := prepareEncryptedPayload(oprfCfg, file, 0, clientEncryption{}); err == nil {
		t.Fatal("expected OPRF dial error")
	}

	if _, err := buildUploadMetadata(common.Configuration{}, missing, "h", "", "", clientEncryption{}); err == nil {
		t.Fatal("metadata stat on missing path should fail")
	}
	if _, err := buildUploadMetadata(common.Configuration{}, file, "h", "", "../bad", clientEncryption{}); err == nil {
		t.Fatal("invalid remote path should fail")
	}
	if _, err := buildUploadMetadata(common.Configuration{}, file, "h", filepath.Join(tmp, "nospool"), "", clientEncryption{envelopeMode: true}); !errors.Is(err, syscall.EIO) {
		t.Fatalf("missing spool: got %v", err)
	}

	out, err := os.CreateTemp(tmp, "write-*")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = out.Close() }()
	in, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	if _, err := writeEncryptedSpool(out, in, file, false, "k", clientEncryption{envelopeMode: true, e2eeMasterKey: []byte("short")}); err == nil {
		t.Fatal("short envelope key should fail")
	}
	cipher, err := momocrypto.NewCipher(bytes.Repeat([]byte("k"), 32))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writeEncryptedSpool(out, in, file, true, "", clientEncryption{encCipher: cipher}); err != nil {
		t.Fatalf("OPRF spool write: %v", err)
	}
	cleanupUploadSpool(tmp)
}

func TestDialSplayAndConnectStreamErrors(t *testing.T) {
	cfg := common.Configuration{
		Global:  common.ConfigurationGlobal{AuthToken: "token", Protocol: "momo-tcp"},
		Daemons: []*common.Daemon{{Host: "127.0.0.1:1"}, {Host: "127.0.0.1:2"}},
	}
	factory := transport.NewProtocolFactory(cfg)
	if _, replicas := dialSplayPeers(factory, cfg.Daemons, "badhash", ConnectOptions{ServerID: 0, ReplicationFactor: 1}, "token"); replicas < 1 {
		t.Fatalf("expected at least one replica")
	}
	if _, _, err := dialPrimaryDaemon(factory, "127.0.0.1:1", ConnectOptions{}, "token"); err == nil {
		t.Fatal("dial failure expected")
	}

	if err := ConnectStream(cfg, strings.NewReader("x"), StreamOptions{ServerID: -1}); !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("invalid server id: got %v", err)
	}
	if err := ConnectStream(cfg, strings.NewReader("x"), StreamOptions{ServerID: 0}); err == nil {
		t.Fatal("dial failure expected")
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		conn, aerr := ln.Accept()
		if aerr == nil {
			_ = conn.Close()
		}
	}()
	netCfg := common.Configuration{
		Global:  common.ConfigurationGlobal{AuthToken: "token", Protocol: "momo-tcp"},
		Daemons: []*common.Daemon{{Host: ln.Addr().String()}},
	}
	if err := ConnectStream(netCfg, strings.NewReader("x"), StreamOptions{ServerID: 0}); err == nil {
		t.Fatal("handshake failure expected")
	}
}

func TestRequestDownloadBranches(t *testing.T) {
	cfg := common.Configuration{Global: common.ConfigurationGlobal{AuthToken: "token"}}
	if _, err := requestDownload(&scriptedComm{failWrite: 1}, cfg, "n", "h"); err == nil {
		t.Fatal("handshake write failure expected")
	}
	if _, err := requestDownload(&scriptedComm{failWrite: 2}, cfg, "n", "h"); err == nil {
		t.Fatal("request write failure expected")
	}
	if _, err := requestDownload(&scriptedComm{}, cfg, "n", "h"); err == nil {
		t.Fatal("response read failure expected")
	}
	badStatus := append([]byte{'1'}, bytes.Repeat([]byte{'0'}, 64)...)
	if _, err := requestDownload(&scriptedComm{readData: badStatus}, cfg, "n", "h"); err == nil {
		t.Fatal("status error expected")
	}
	badSize := append([]byte{'0'}, []byte(common.PadString("bad", 64))...)
	if _, err := requestDownload(&scriptedComm{readData: badSize}, cfg, "n", "h"); err == nil {
		t.Fatal("parse size error expected")
	}
	tooBig := append([]byte{'0'}, []byte(common.PadString("9223372036854775807", 64))...)
	if _, err := requestDownload(&scriptedComm{readData: tooBig}, cfg, "n", "h"); !errors.Is(err, syscall.EFBIG) {
		t.Fatalf("oversized: got %v", err)
	}
	good := append([]byte{'0'}, []byte(common.PadString("5", 64))...)
	if size, err := requestDownload(&scriptedComm{readData: good}, cfg, "n", "h"); err != nil || size != 5 {
		t.Fatalf("valid request: size=%d err=%v", size, err)
	}

	cacheCfg := common.Configuration{
		Global:      common.ConfigurationGlobal{AuthToken: "token"},
		ClientCache: common.ConfigurationClientCache{Enabled: true, Dir: t.TempDir(), MaxBytes: 1024, TTLSeconds: 3600},
	}
	if r, buf := downloadReaderWithCache(cacheCfg, &scriptedComm{}, strings.Repeat("a", 64), 5); r == nil || buf == nil {
		t.Fatal("expected cache reader for eligible content")
	}
	if r, buf := downloadReaderWithCache(cfg, &scriptedComm{}, strings.Repeat("a", 64), 5); r == nil || buf != nil {
		t.Fatal("expected plain reader when cache disabled")
	}
}

func TestCachedDownloadBranches(t *testing.T) {
	cfg := common.Configuration{
		Global:      common.ConfigurationGlobal{EncryptionTenant: "t"},
		ClientCache: common.ConfigurationClientCache{Enabled: true, Dir: t.TempDir(), MaxBytes: 1024, TTLSeconds: 3600},
	}
	data := []byte("cached-payload")
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	clientCacheStore(cfg, "name", hash, data)
	var out bytes.Buffer
	handled, err := cachedDownload(cfg, "name", hash, 0, &out)
	if !handled || err != nil || out.String() != string(data) {
		t.Fatalf("cache hit: handled=%v err=%v out=%q", handled, err, out.String())
	}
	handled, err = cachedDownload(cfg, "name", hash, 0, failingDst{})
	if !handled || err == nil {
		t.Fatalf("cache write failure: handled=%v err=%v", handled, err)
	}
	// Decrypt failure falls through to network.
	badCfg := cfg
	badCfg.Global.E2EEKey = strings.Repeat("a", 64)
	badCfg.Global.EncryptionTenant = "t"
	handled, err = cachedDownload(badCfg, "name", hash, 0, &bytes.Buffer{})
	if handled || err != nil {
		t.Fatalf("corrupt cache should fall through: handled=%v err=%v", handled, err)
	}
}

func TestDownloadDialFailure(t *testing.T) {
	cfg := common.Configuration{
		Global:  common.ConfigurationGlobal{AuthToken: "token", Protocol: "momo-tcp"},
		Daemons: []*common.Daemon{{Host: "127.0.0.1:1"}},
	}
	if err := Download(cfg, "n", "h", 0, &bytes.Buffer{}); err == nil {
		t.Fatal("expected dial failure")
	}
}
