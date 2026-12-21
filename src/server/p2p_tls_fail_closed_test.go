package server

import (
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/transport"
)

func writeP2PTestCert(t *testing.T, dir string) (certPath, keyPath, caPath string) {
	t.Helper()
	cert, err := transport.GenerateSelfSignedCert()
	if err != nil {
		t.Fatalf("generate cert: %v", err)
	}
	certPath = filepath.Join(dir, "p2p.crt")
	keyPath = filepath.Join(dir, "p2p.key")
	caPath = filepath.Join(dir, "p2p-ca.pem")
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]}), 0o600); err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(caPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]}), 0o600); err != nil {
		t.Fatal(err)
	}
	return certPath, keyPath, caPath
}

func TestBuildP2PTLSConfigFailClosed(t *testing.T) {
	dir := t.TempDir()
	certPath, keyPath, caPath := writeP2PTestCert(t, dir)
	badPEM := filepath.Join(dir, "bad.pem")
	if err := os.WriteFile(badPEM, []byte("not pem"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		cfg  common.ConfigurationP2P
		want bool
	}{
		{"no config", common.ConfigurationP2P{}, true},
		{"partial cert", common.ConfigurationP2P{TLSCertFile: certPath}, false},
		{"missing pair", common.ConfigurationP2P{TLSCertFile: filepath.Join(dir, "x.crt"), TLSKeyFile: filepath.Join(dir, "x.key")}, false},
		{"missing ca", common.ConfigurationP2P{TLSCertFile: certPath, TLSKeyFile: keyPath, TLSCAFile: filepath.Join(dir, "missing.ca")}, false},
		{"bad ca", common.ConfigurationP2P{TLSCertFile: certPath, TLSKeyFile: keyPath, TLSCAFile: badPEM}, false},
		{"valid", common.ConfigurationP2P{TLSCertFile: certPath, TLSKeyFile: keyPath, TLSCAFile: caPath}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := common.Configuration{P2P: tc.cfg}
			got, err := buildP2PTLSConfig(cfg)
			if (err == nil) != tc.want {
				t.Fatalf("err=%v wantOK=%v", err, tc.want)
			}
			if tc.want && tc.cfg.TLSCertFile != "" && got == nil {
				t.Fatal("valid config should return tls config")
			}
		})
	}
}
