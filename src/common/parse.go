package common

import (
	"bytes"
	"fmt"
	"strconv"
	"syscall"
)

// SafeParseInt extracts an int64 from a byte slice that may be null-padded.
// It performs strict character validation and overflow checks without heap allocations.
func SafeParseInt(b []byte) (int64, error) {
	// Find the end of the numeric part (either a null byte or the end of the slice)
	idx := bytes.IndexByte(b, 0)
	if idx == -1 {
		idx = len(b)
	}
	if idx == 0 {
		return 0, parseIntError(b, idx, strconv.ErrSyntax)
	}
	sign, start, err := parseSign(b, idx)
	if err != nil {
		return 0, err
	}
	res, err := parseDigits(b, start, idx, sign)
	if err != nil {
		return 0, err
	}
	if sign == -1 {
		return int64(^res + 1), nil
	}
	return int64(res), nil
}

func parseIntError(b []byte, idx int, sentinel error) error {
	return fmt.Errorf("parse int %q: %w: %w", b[:idx], syscall.EINVAL, sentinel)
}

func parseSign(b []byte, idx int) (int64, int, error) {
	var sign int64 = 1
	start := 0
	if b[0] == '-' {
		sign = -1
		start = 1
	} else if b[0] == '+' {
		start = 1
	}
	if start == idx {
		return 0, 0, parseIntError(b, idx, strconv.ErrSyntax)
	}
	return sign, start, nil
}

func parseDigits(b []byte, start, idx int, sign int64) (uint64, error) {
	const cutoff = uint64(1<<63 - 1)
	const maxVal = cutoff / 10
	var res uint64
	for i := start; i < idx; i++ {
		c := b[i]
		if c < '0' || c > '9' {
			return 0, parseIntError(b, idx, strconv.ErrSyntax)
		}
		v := uint64(c - '0')
		if res > maxVal || (res == maxVal && v > cutoff%10) {
			if sign == -1 && res == maxVal && v == cutoff%10+1 {
				res = uint64(1 << 63)
				continue
			}
			return 0, parseIntError(b, idx, strconv.ErrRange)
		}
		res = res*10 + v
	}
	return res, nil
}
