//go:build race

package pdffont

// The race detector's instrumentation adds allocations: 1782 measured with the
// guard (1282 without the detector); the unguarded cost is 200 more.
const allocsLongBaseCeiling = 1880
