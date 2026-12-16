package metrics

import (
	"io"
	"net"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
)

func startModeReceiver(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				_, _ = io.Copy(io.Discard, c)
			}(conn)
		}
	}()
	return l.Addr().String()
}

func closedAddress(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	return addr
}

func TestPushNewReplicationModeReturnsPeerCounts(t *testing.T) {
	authToken := "a1b2c3d4e5f6g7h8i9j0k1l2m3n4o5p6q7r8s9t0u1v2w3x4y5z6a1b2c3d4e5f6"
	token := []byte(common.PadString(authToken, common.AuthTokenLength))
	withToken := func(addr string) common.Configuration {
		return common.Configuration{
			Daemons: []*common.Daemon{{ChangeReplication: addr}},
			Global:  common.ConfigurationGlobal{AuthToken: authToken},
		}
	}

	t.Run("all success", func(t *testing.T) {
		cfg := withToken(startModeReceiver(t))
		succeeded, failed := pushNewReplicationMode(cfg, token, common.ReplicationChain)
		if succeeded != 1 || failed != 0 {
			t.Fatalf("expected succeeded=1 failed=0, got %d/%d", succeeded, failed)
		}
	})

	t.Run("total failure", func(t *testing.T) {
		cfg := withToken(closedAddress(t))
		succeeded, failed := pushNewReplicationMode(cfg, token, common.ReplicationChain)
		if succeeded != 0 || failed != 1 {
			t.Fatalf("expected succeeded=0 failed=1, got %d/%d", succeeded, failed)
		}
	})

	t.Run("partial failure", func(t *testing.T) {
		cfg := common.Configuration{
			Daemons: []*common.Daemon{
				{ChangeReplication: startModeReceiver(t)},
				{ChangeReplication: closedAddress(t)},
			},
			Global: common.ConfigurationGlobal{AuthToken: authToken},
		}
		succeeded, failed := pushNewReplicationMode(cfg, token, common.ReplicationSplay)
		if succeeded != 1 || failed != 1 {
			t.Fatalf("expected succeeded=1 failed=1, got %d/%d", succeeded, failed)
		}
	})
}

func TestSwitchToObservesBroadcastFailure(t *testing.T) {
	authToken := "a1b2c3d4e5f6g7h8i9j0k1l2m3n4o5p6q7r8s9t0u1v2w3x4y5z6a1b2c3d4e5f6"
	cfg := common.Configuration{
		Daemons: []*common.Daemon{
			{ChangeReplication: startModeReceiver(t)},
			{ChangeReplication: closedAddress(t)},
		},
		Global: common.ConfigurationGlobal{
			AuthToken:        authToken,
			ReplicationOrder: []int{common.ReplicationChain},
		},
		ReplicationOrder: common.ConfigurationReplicationOrder{
			Enabled:                true,
			ReevaluateSeconds:      60,
			Alpha:                  0.2,
			MinSamples:             1,
			SuccessWeight:          0.4,
			LatencyWeight:          0.3,
			ThroughputWeight:       0.2,
			ErrorWeight:            0.1,
			ObservationSource:      common.ObservationSourceControlPlane,
			UnmeasuredLatencyPrior: 0.5,
		},
	}
	tracker := newReplicationOrderTracker(cfg)
	c := &metricsController{
		cfg:       cfg,
		authToken: []byte(common.PadString(authToken, common.AuthTokenLength)),
		order:     []int{common.ReplicationChain},
		tracker:   tracker,
		start:     time.Now(),
	}
	c.switchTo(0)
	st := tracker.Stats(common.ReplicationChain)
	if st == nil || st.Samples != 1 {
		t.Fatalf("expected one switch observation, got %+v", st)
	}
	if st.SuccessRate != 0 {
		t.Fatalf("partial broadcast must record failure, got success rate %v", st.SuccessRate)
	}
	if st.ErrorRate <= 0 {
		t.Fatalf("partial broadcast must record error signal, got error rate %v", st.ErrorRate)
	}
}
