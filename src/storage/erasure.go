package storage

import (
	"fmt"
	"syscall"
)

const maxErasureShards = 32

func gfMul(a, b byte) byte {
	var p byte
	for i := 0; i < 8; i++ {
		if b&1 != 0 {
			p ^= a
		}
		hi := a & 0x80
		a <<= 1
		if hi != 0 {
			a ^= 0x1d
		}
		b >>= 1
	}
	return p
}

func gfPow(a byte, n int) byte {
	var r byte = 1
	for n > 0 {
		if n&1 != 0 {
			r = gfMul(r, a)
		}
		a = gfMul(a, a)
		n >>= 1
	}
	return r
}

func gfInv(a byte) byte { return gfPow(a, 254) }

func erasureMatrix(k, m int) [][]byte {
	rows := make([][]byte, k+m)
	for i := 0; i < k; i++ {
		rows[i] = make([]byte, k)
		rows[i][i] = 1
	}
	for r := 0; r < m; r++ {
		row := make([]byte, k)
		base := byte(r + 1)
		for c := 0; c < k; c++ {
			row[c] = gfPow(base, c)
		}
		rows[k+r] = row
	}
	return rows
}

func copyErasureData(shards [][]byte, data []byte, shardSize int) {
	for i := range shards {
		start := i * shardSize
		if start >= len(data) {
			continue
		}
		end := start + shardSize
		if end > len(data) {
			end = len(data)
		}
		copy(shards[i], data[start:end])
	}
}

// EncodeErasure splits data into k data shards plus m parity shards (#1427).
// Returns k+m equal-length shards; input is zero-padded.
func EncodeErasure(data []byte, k, m int) ([][]byte, error) {
	if k < 1 || m < 1 || k+m > maxErasureShards {
		return nil, fmt.Errorf("invalid erasure k=%d m=%d: %w", k, m, syscall.EINVAL)
	}
	shardSize := (len(data) + k - 1) / k
	if shardSize == 0 {
		shardSize = 1
	}
	shards := make([][]byte, k+m)
	for i := range shards {
		shards[i] = make([]byte, shardSize)
	}
	copyErasureData(shards[:k], data, shardSize)
	matrix := erasureMatrix(k, m)
	for r := 0; r < m; r++ {
		row := matrix[k+r]
		for c := 0; c < k; c++ {
			coef := row[c]
			for j := 0; j < shardSize; j++ {
				shards[k+r][j] ^= gfMul(coef, shards[c][j])
			}
		}
	}
	return shards, nil
}

// ReconstructErasure reconstructs the k data shards from any k of k+m shards;
// missing shards are nil; returns EIO when fewer than k shards exist.
func ReconstructErasure(shards [][]byte, k, m int) ([][]byte, error) {
	if k < 1 || m < 1 || k+m > maxErasureShards || len(shards) != k+m {
		return nil, fmt.Errorf("invalid erasure shards: %w", syscall.EINVAL)
	}
	shardSize, avail, err := collectErasureShards(shards, k, m)
	if err != nil {
		return nil, err
	}
	matrix := erasureMatrix(k, m)
	sub := make([][]byte, k)
	for i := 0; i < k; i++ {
		sub[i] = matrix[avail[i]]
	}
	inv, err := invertMatrix(sub)
	if err != nil {
		return nil, err
	}
	return combineErasureShards(shards, avail, inv, k, shardSize), nil
}

func collectErasureShards(shards [][]byte, k, m int) (int, []int, error) {
	shardSize := 0
	avail := make([]int, 0, k)
	for i, s := range shards {
		if s == nil {
			continue
		}
		if shardSize == 0 {
			shardSize = len(s)
		}
		if len(s) != shardSize {
			return 0, nil, fmt.Errorf("shard %d length mismatch: %w", i, syscall.EINVAL)
		}
		avail = append(avail, i)
	}
	if len(avail) < k {
		return 0, nil, fmt.Errorf("erasure read below k (%d < %d): %w", len(avail), k, syscall.EIO)
	}
	return shardSize, avail, nil
}

func combineErasureShards(shards [][]byte, avail []int, inv [][]byte, k, shardSize int) [][]byte {
	out := make([][]byte, k)
	for i := 0; i < k; i++ {
		out[i] = make([]byte, shardSize)
	}
	for r := 0; r < k; r++ {
		for c := 0; c < k; c++ {
			coef := inv[r][c]
			if coef == 0 {
				continue
			}
			src := shards[avail[c]]
			for j := 0; j < shardSize; j++ {
				out[r][j] ^= gfMul(coef, src[j])
			}
		}
	}
	return out
}

func invertMatrix(a [][]byte) ([][]byte, error) {
	n := len(a)
	aug := make([][]byte, n)
	for i := 0; i < n; i++ {
		aug[i] = make([]byte, 2*n)
		copy(aug[i], a[i])
		aug[i][n+i] = 1
	}
	for col := 0; col < n; col++ {
		if err := eliminateColumn(aug, col, n); err != nil {
			return nil, err
		}
	}
	out := make([][]byte, n)
	for i := 0; i < n; i++ {
		out[i] = append([]byte(nil), aug[i][n:]...)
	}
	return out, nil
}

func eliminateColumn(aug [][]byte, col, n int) error {
	pivot := findPivot(aug, col, n)
	if pivot < 0 {
		return fmt.Errorf("singular erasure matrix: %w", syscall.EIO)
	}
	aug[col], aug[pivot] = aug[pivot], aug[col]
	inv := gfInv(aug[col][col])
	for j := 0; j < 2*n; j++ {
		aug[col][j] = gfMul(aug[col][j], inv)
	}
	for r := 0; r < n; r++ {
		if r == col || aug[r][col] == 0 {
			continue
		}
		f := aug[r][col]
		for j := 0; j < 2*n; j++ {
			aug[r][j] ^= gfMul(f, aug[col][j])
		}
	}
	return nil
}

func findPivot(aug [][]byte, col, n int) int {
	for r := col; r < n; r++ {
		if aug[r][col] != 0 {
			return r
		}
	}
	return -1
}
