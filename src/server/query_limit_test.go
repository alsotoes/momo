package server

import (
	"testing"

	"github.com/alsotoes/momo/src/common"
)

func TestDecodeFileMetadataListLimited(t *testing.T) {
	data := EncodeFileMetadataList([]common.FileMetadata{{Hash: "h", Name: "big", Size: 2 * common.GiB}})

	if _, err := DecodeFileMetadataListLimited(data, common.DefaultMaxObjectSize); err == nil {
		t.Fatal("entry above limit must be refused")
	}
	files, err := DecodeFileMetadataListLimited(data, 5*common.GiB)
	if err != nil || len(files) != 1 || files[0].Size != 2*common.GiB {
		t.Fatalf("accepted = %+v err=%v", files, err)
	}
}
