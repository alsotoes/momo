package transport

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"log"
	"net"
	"os"
	"strings"
	"syscall"

	"github.com/alsotoes/momo/src/common"
	"github.com/quic-go/quic-go"
)

const (
	protocolMomoTCP  = "momo-tcp"
	protocolS3TCP    = "s3-tcp"
	protocolMomoQUIC = "momo-quic"
	protocolS3QUIC   = "s3-quic"
)

// ProtocolFactory is responsible for creating Communicator instances based on configuration.
type ProtocolFactory struct {
	cfg              common.Configuration
	certPool         *x509.CertPool
	tlsConfig        *tls.Config
	useChallengeResp bool
	// configErr is a fail-closed TLS configuration error surfaced by Dial/Listen.
	configErr error
}

// NewProtocolFactory creates a new ProtocolFactory.
func NewProtocolFactory(cfg common.Configuration) *ProtocolFactory {
	f := &ProtocolFactory{cfg: cfg}

	if cfg.Global.CACertPath != "" {
		if err := loadCAIntoFactory(f, cfg); err != nil {
			f.configErr = err
			return f
		}
	}

	if cfg.Global.TLSCertPath != "" && cfg.Global.TLSKeyPath != "" {
		cert, err := tls.LoadX509KeyPair(cfg.Global.TLSCertPath, cfg.Global.TLSKeyPath)
		if err != nil {
			if !cfg.Global.TLSInsecure {
				f.configErr = fmt.Errorf("failed to load TLS cert/key (set tls_insecure=true to override): %w", syscall.EINVAL)
				return f
			}
			log.Printf("WARNING: failed to load TLS cert/key: %v — tls_insecure=true allows fallback", err)
			return f
		}
		f.tlsConfig = &tls.Config{
			Certificates: []tls.Certificate{cert},
			MinVersion:   tls.VersionTLS12,
		}
		f.useChallengeResp = true
	}

	return f
}

// loadCAIntoFactory loads the configured CA bundle; invalid configuration
// fails closed unless explicit tls_insecure=true opts into insecure dialing.
func loadCAIntoFactory(f *ProtocolFactory, cfg common.Configuration) error {
	if strings.Contains(cfg.Global.CACertPath, "..") || strings.ContainsRune(cfg.Global.CACertPath, '\\') {
		if cfg.Global.TLSInsecure {
			log.Printf("WARNING: CA cert path %q invalid; tls_insecure=true allows fallback", cfg.Global.CACertPath)
			return nil
		}
		return fmt.Errorf("invalid ca_cert_path %q: %w", cfg.Global.CACertPath, syscall.EINVAL)
	}
	pemData, err := os.ReadFile(cfg.Global.CACertPath)
	if err != nil {
		if cfg.Global.TLSInsecure {
			log.Printf("WARNING: failed to read CA cert file %s; tls_insecure=true allows fallback", cfg.Global.CACertPath)
			return nil
		}
		return fmt.Errorf("failed to read ca_cert_path %q: %w", cfg.Global.CACertPath, syscall.EIO)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pemData) {
		if cfg.Global.TLSInsecure {
			log.Printf("WARNING: failed to parse CA cert from %s; tls_insecure=true allows fallback", cfg.Global.CACertPath)
			return nil
		}
		return fmt.Errorf("failed to parse ca_cert_path %q: %w", cfg.Global.CACertPath, syscall.EINVAL)
	}
	f.certPool = pool
	return nil
}

// NewCommunicator creates a new Communicator for the given connection based on the global protocol setting.
func (f *ProtocolFactory) NewCommunicator(conn net.Conn) (Communicator, error) {
	switch f.cfg.Global.Protocol {
	case protocolMomoTCP:
		m := newMomoTCPCommunicator(conn, f.cfg.NativeControlTimeout(), f.cfg.NativeOperationTimeout(), f.cfg.IdleTimeout())
		m.SetChallengeResponse(f.useChallengeResp)
		return m, nil
	case protocolS3TCP:
		return f.newS3Communicator(conn), nil
	default:
		return nil, fmt.Errorf("unsupported protocol for raw connection: %q", f.cfg.Global.Protocol)
	}
}

// Dial connects to a peer using the configured protocol and returns a Communicator.
func (f *ProtocolFactory) Dial(address string) (Communicator, error) {
	if f.configErr != nil {
		return nil, f.configErr
	}
	switch f.cfg.Global.Protocol {
	case protocolMomoTCP, protocolS3TCP:
		conn, err := common.DialSocketWithContextAndTimeouts(context.Background(), address, f.cfg.DialTimeout(), f.cfg.IdleTimeout())
		if err != nil {
			return nil, err
		}
		if f.tlsConfig != nil {
			tlsConn := tls.Client(conn, f.tlsConfig)
			if err := tlsConn.Handshake(); err != nil {
				conn.Close()
				return nil, fmt.Errorf("TLS handshake failed: %w", err)
			}
			conn = tlsConn
		}
		return f.NewCommunicator(conn)
	case protocolMomoQUIC, protocolS3QUIC:
		ctx, cancel := context.WithTimeout(context.Background(), f.cfg.DialTimeout())
		defer cancel()
		var clientCert *tls.Certificate
		if f.tlsConfig != nil && len(f.tlsConfig.Certificates) > 0 {
			cert := f.tlsConfig.Certificates[0]
			clientCert = &cert
		}
		conn, stream, err := DialQUIC(ctx, address, f.certPool, f.cfg.Global.TLSInsecure, clientCert)
		if err != nil {
			return nil, err
		}
		if f.cfg.Global.Protocol == protocolS3QUIC {
			return f.newS3Communicator(NewQUICNetConn(stream, conn)), nil
		}
		m := newMomoQUICCommunicator(stream, conn, f.cfg.NativeControlTimeout(), f.cfg.NativeOperationTimeout(), f.cfg.IdleTimeout())
		m.SetChallengeResponse(f.useChallengeResp)
		return m, nil
	default:
		return nil, fmt.Errorf("unsupported protocol for dialing: %q", f.cfg.Global.Protocol)
	}
}

// Listen starts a listener for the configured protocol.
func (f *ProtocolFactory) Listen(address string) (MomoListener, error) {
	if f.configErr != nil {
		return nil, f.configErr
	}
	switch f.cfg.Global.Protocol {
	case protocolMomoTCP:
		return f.listenMomoTCP(address)
	case protocolS3TCP:
		return f.listenS3TCP(address)
	case protocolMomoQUIC, protocolS3QUIC:
		return f.listenQUICListener(address)
	default:
		return nil, fmt.Errorf("unsupported protocol for listening: %q", f.cfg.Global.Protocol)
	}
}

func (f *ProtocolFactory) listenMomoTCP(address string) (MomoListener, error) {
	l, err := net.Listen("tcp", address)
	if err != nil {
		return nil, err
	}
	if f.tlsConfig != nil {
		l = tls.NewListener(l, f.tlsConfig)
	}
	return &TCPListener{Listener: l, factory: f}, nil
}

func (f *ProtocolFactory) listenS3TCP(address string) (MomoListener, error) {
	if f.tlsConfig == nil && !f.cfg.Global.TLSInsecure {
		return nil, fmt.Errorf("s3-tcp requires TLS (configure tls_cert/tls_key) or set tls_insecure=true to allow cleartext S3 serving: %w", syscall.EINVAL)
	}
	l, err := net.Listen("tcp", address)
	if err != nil {
		return nil, err
	}
	if f.tlsConfig != nil {
		l = tls.NewListener(l, f.tlsConfig)
	} else {
		log.Printf("WARNING: s3-tcp without TLS (tls_insecure=true); S3 credentials and blob content travel in cleartext")
	}
	return &TCPListener{Listener: l, factory: f}, nil
}

func (f *ProtocolFactory) listenQUICListener(address string) (MomoListener, error) {
	tlsConf, err := f.quicTLSConfig()
	if err != nil {
		return nil, err
	}
	l, err := quic.ListenAddr(address, tlsConf, nil)
	if err != nil {
		return nil, err
	}
	return &QUICListener{Listener: l, factory: f, acceptTimeout: f.cfg.QUICAcceptTimeout()}, nil
}

func (f *ProtocolFactory) quicTLSConfig() (*tls.Config, error) {
	// Use the configured TLS certificate when available (issue #624);
	// fall back to a self-signed certificate only when not configured.
	if f.tlsConfig == nil {
		cert, err := GenerateSelfSignedCert()
		if err != nil {
			return nil, fmt.Errorf("failed to generate cert: %w", err)
		}
		log.Printf("WARNING: %s using self-signed TLS certificate (encrypted but unauthenticated); configure tls_cert/tls_key for verified identity", f.cfg.Global.Protocol)
		return &tls.Config{NextProtos: []string{protocolMomoQUIC}, Certificates: []tls.Certificate{cert}}, nil
	}
	tlsConf := f.tlsConfig.Clone()
	tlsConf.NextProtos = []string{protocolMomoQUIC}
	if f.certPool != nil {
		// Mutual TLS: require and verify client certificates against
		// the configured CA pool, mirroring buildP2PTLSConfig.
		tlsConf.ClientCAs = f.certPool
		tlsConf.ClientAuth = tls.RequireAndVerifyClientCert
	}
	return tlsConf, nil
}

func (f *ProtocolFactory) newS3Communicator(conn net.Conn) *S3Communicator {
	return newS3Communicator(conn, f.cfg.S3ReadHeaderTimeout())
}

// GetDaemons returns the list of daemons from the configuration.
func (f *ProtocolFactory) GetDaemons() []*common.Daemon {
	return f.cfg.Daemons
}

// GetAuthToken returns the global AuthToken.
func (f *ProtocolFactory) GetAuthToken() string {
	return f.cfg.Global.AuthToken
}
