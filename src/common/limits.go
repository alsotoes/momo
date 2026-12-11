package common

// Object size limits. The default matches the historical 1 GiB constant; the
// ceilings mirror S3 semantics so clients reason about the same numbers.
const (
	// GiB is one gibibyte in bytes.
	GiB int64 = 1 << 30
	// MiB is one mebibyte in bytes.
	MiB int64 = 1 << 20
	// DefaultMaxObjectSize is the object-size limit when config is absent.
	DefaultMaxObjectSize int64 = 1 * GiB
	// MaxSinglePutSize is the S3 single-PUT ceiling; above it multipart is required.
	MaxSinglePutSize int64 = 5 * GiB
	// MaxPartSize is the S3 multipart part ceiling.
	MaxPartSize int64 = 5 * GiB
	// MaxObjectSizeCeiling is the largest configurable object: the S3 multipart limit.
	MaxObjectSizeCeiling int64 = 5 * 1024 * GiB // 5 TiB
)

// ObjectLimits is the resolved set of size limits every surface enforces.
type ObjectLimits struct {
	// MaxObject bounds a complete object (native upload or assembled multipart).
	MaxObject int64
	// MaxSinglePut bounds one S3 PUT body.
	MaxSinglePut int64
	// MaxPart bounds one multipart part.
	MaxPart int64
}

// ResolveObjectLimits normalizes a configured object limit: zero or negative
// means the default, values above the ceiling are clamped, and the single-PUT
// and part bounds never exceed the object limit.
func ResolveObjectLimits(configured int64) ObjectLimits {
	maxObject := configured
	if maxObject <= 0 {
		maxObject = DefaultMaxObjectSize
	}
	if maxObject > MaxObjectSizeCeiling {
		maxObject = MaxObjectSizeCeiling
	}
	return ObjectLimits{
		MaxObject:    maxObject,
		MaxSinglePut: Min64(maxObject, MaxSinglePutSize),
		MaxPart:      Min64(maxObject, MaxPartSize),
	}
}

// Min64 returns the smaller of a and b.
func Min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}
