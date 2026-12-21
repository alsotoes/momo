package transport

import (
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"

	"github.com/alsotoes/momo/src/common"
)

func TestFactoryFailsClosedOnInvalidCA(t *testing.T) {
	dir := t.TempDir()
	cases := []string{
		"../escape.pem",
		filepath.Join(dir, "missing.pem"),
		filepath.Join(dir, "bad.pem"),
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.pem"), []byte("not a cert"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, ca := range cases {
		cfg := common.Configuration{Global: common.ConfigurationGlobal{Protocol: "momo-tcp", CACertPath: ca}}
		f := NewProtocolFactory(cfg)
		if _, err := f.Listen("127.0.0.1:0"); err == nil {
			t.Fatalf("ca %q: Listen must fail closed", ca)
		}
		if _, err := f.Dial("127.0.0.1:1"); err == nil {
			t.Fatalf("ca %q: Dial must fail closed", ca)
		}
	}
}

func TestFactoryExplicitInsecureOverridesInvalidCA(t *testing.T) {
	cfg := common.Configuration{Global: common.ConfigurationGlobal{Protocol: "momo-quic", CACertPath: "../escape.pem", TLSInsecure: true}}
	f := NewProtocolFactory(cfg)
	if f.configErr != nil {
		t.Fatalf("tls_insecure override should allow: %v", f.configErr)
	}
}

func TestFactoryFailsClosedOnMissingTLSKeyPair(t *testing.T) {
	dir := t.TempDir()
	cfg := common.Configuration{Global: common.ConfigurationGlobal{
		Protocol: "momo-tcp", TLSCertPath: filepath.Join(dir, "missing.crt"), TLSKeyPath: filepath.Join(dir, "missing.key"),
	}}
	f := NewProtocolFactory(cfg)
	if _, err := f.Listen("127.0.0.1:0"); err == nil {
		t.Fatal("missing cert/key must fail closed")
	}
	cfg.Global.TLSInsecure = true
	if _, err := NewProtocolFactory(cfg).Listen("127.0.0.1:0"); err != nil {
		t.Fatalf("explicit tls_insecure should allow fallback: %v", err)
	}
}

func TestFactoryLoadsValidCAAndCertKey(t *testing.T) {
	cert, err := GenerateSelfSignedCert()
	if err != nil {
		t.Fatalf("generate self-signed: %v", err)
	}
	dir := t.TempDir()
	caPath := filepath.Join(dir, "ca.pem")
	certPath := filepath.Join(dir, "server.crt")
	keyPath := filepath.Join(dir, "server.key")
	if err := os.WriteFile(caPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]}), 0o600); err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := common.Configuration{Global: common.ConfigurationGlobal{
		Protocol: "momo-tcp", CACertPath: caPath, TLSCertPath: certPath, TLSKeyPath: keyPath,
	}}
	f := NewProtocolFactory(cfg)
	if f.configErr != nil || f.certPool == nil || f.tlsConfig == nil {
		t.Fatalf("valid config failed: err=%v pool=%v tls=%v", f.configErr, f.certPool, f.tlsConfig)
	}
}
