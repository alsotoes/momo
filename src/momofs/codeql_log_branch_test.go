package momofs

import (
	"errors"
	"syscall"
	"testing"
)

func TestToFuseErrNonSyscallLogs(t *testing.T) {
	if got := toFuseErr("some/path", errors.New("plain error")); got != syscall.EIO {
		t.Fatalf("toFuseErr = %v, want EIO", got)
	}
}
