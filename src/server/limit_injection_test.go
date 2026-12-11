package server

import (
	"testing"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/storage"
	"github.com/alsotoes/momo/src/transport"
)

type limitComm struct {
	transport.Communicator
	store storage.Store
	limit int64
}

func (c *limitComm) SetStore(s storage.Store)     { c.store = s }
func (c *limitComm) SetMaxObjectSize(limit int64) { c.limit = limit }

func TestConfigureCommunicatorInjectsMaxObjectSize(t *testing.T) {
	rt := &daemonRuntime{cfg: common.Configuration{Storage: common.ConfigurationStorage{MaxObjectSize: 8 * common.GiB}}}
	comm := &limitComm{}
	rt.configureCommunicator(comm)
	if comm.limit != 8*common.GiB {
		t.Fatalf("injected limit = %d", comm.limit)
	}
}

func TestScatterGatherListerMaxObjectSize(t *testing.T) {
	l := NewScatterGatherLister(nil, nil, 0)
	l.SetMaxObjectSize(8 * common.GiB)
	if l.maxObjectSize != 8*common.GiB {
		t.Fatalf("lister max = %d", l.maxObjectSize)
	}
}
