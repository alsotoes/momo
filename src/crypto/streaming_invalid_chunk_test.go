package crypto

import (
	"bytes"
	"encoding/binary"
	"errors"
	"syscall"
	"testing"
)

func TestDecryptStreamRejectsOversizedChunkSize(t *testing.T) {
	key, _ := GenerateKey()
	c, _ := NewCipher(key)
	oversized := uint32(MaxChunkSize + 1)

	seed := bytes.Repeat([]byte{0x11}, streamSeedSize)
	lenBuf := make([]byte, ChunkHeader)
	binary.BigEndian.PutUint32(lenBuf, oversized)

	v4 := append([]byte{StreamVersion, 0x10, 0x00}, seed...)
	v4 = append(v4, lenBuf...)
	v3 := append([]byte{StreamVersionLegacy3}, seed...)
	v3 = append(v3, lenBuf...)
	v2 := append([]byte{StreamVersionLegacy2}, seed...)
	v2 = append(v2, lenBuf...)

	for name, stream := range map[string][]byte{"v4": v4, "v3": v3, "v2": v2} {
		var dst bytes.Buffer
		err := c.DecryptStream(bytes.NewReader(stream), &dst)
		if !errors.Is(err, ErrStreamFormat) {
			t.Errorf("%s: got %v, want ErrStreamFormat", name, err)
		}
		if !errors.Is(err, syscall.EBADMSG) {
			t.Errorf("%s: got %v, want EBADMSG", name, err)
		}
	}
}
