// Mixed workload benchmark for performance comparison with Rust corroded_nutsdb
//
// Usage: bench_mixed [op_count] [value_size]
//   op_count: Total number of operations (default: 10000)
//   value_size: Size of value in bytes (default: 100)
//
// This benchmark performs 80% reads and 20% writes in a deterministic
// pattern to ensure identical workload between Rust and Go.

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/nutsdb/nutsdb"
)

// Simple LCG random number generator for deterministic "random" access
// Same parameters as Rust benchmark for identical pattern
type Lcg struct {
	state uint64
}

func NewLcg(seed uint64) *Lcg {
	return &Lcg{state: seed}
}

func (l *Lcg) Next() uint64 {
	// LCG parameters from Numerical Recipes
	l.state = l.state*6364136223846793005 + 1
	return l.state
}

func (l *Lcg) NextUsize(max int) int {
	return int(l.Next() % uint64(max))
}

func main() {
	opCount := 10000
	valueSize := 100

	if len(os.Args) > 1 {
		if v, err := strconv.Atoi(os.Args[1]); err == nil {
			opCount = v
		}
	}
	if len(os.Args) > 2 {
		if v, err := strconv.Atoi(os.Args[2]); err == nil {
			valueSize = v
		}
	}

	// Create temp directory
	dir, err := os.MkdirTemp("", "bench_mixed")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to create temp dir: %v\n", err)
		os.Exit(1)
	}
	defer os.RemoveAll(dir)

	// IDENTICAL CONFIG to Rust benchmark
	db, err := nutsdb.Open(nutsdb.DefaultOptions, nutsdb.WithDir(dir),
		nutsdb.WithSegmentSize(256*1024*1024), // 256MB
		nutsdb.WithSyncEnable(false),          // No sync for speed
		nutsdb.WithRWMode(nutsdb.FileIO),
		nutsdb.WithEntryIdxMode(nutsdb.HintKeyValAndRAMIdxMode),
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to open database: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()

	// Create bucket first
	err = db.Update(func(tx *nutsdb.Tx) error {
		return tx.NewKVBucket("bench")
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to create bucket: %v\n", err)
		os.Exit(1)
	}

	value := make([]byte, valueSize)

	// Pre-populate with initial dataset (not measured)
	initialKeys := opCount / 2 // Start with half the keys
	for i := 0; i < initialKeys; i++ {
		db.Update(func(tx *nutsdb.Tx) error {
			return tx.Put("bench", []byte(fmt.Sprintf("key_%d", i)), value, 0)
		})
	}

	// Deterministic RNG with fixed seed (same seed as Rust)
	rng := NewLcg(12345)

	// Track next key ID for writes
	nextKeyId := initialKeys

	// Pre-generate operation sequence to avoid measuring RNG
	type Op struct {
		isRead bool
		keyIdx int
	}
	ops := make([]Op, opCount)
	for i := 0; i < opCount; i++ {
		isRead := (rng.Next() % 100) < 80 // 80% reads
		var keyIdx int
		if isRead {
			max := nextKeyId
			if max < 1 {
				max = 1
			}
			keyIdx = rng.NextUsize(max)
		} else {
			keyIdx = nextKeyId
			nextKeyId++
		}
		ops[i] = Op{isRead: isRead, keyIdx: keyIdx}
	}

	// Reset nextKeyId for actual run
	nextKeyId = initialKeys

	// Warmup (100 ops, not measured)
	warmupRng := NewLcg(99999)
	for i := 0; i < 100; i++ {
		isRead := (warmupRng.Next() % 100) < 80
		if isRead && nextKeyId > 0 {
			keyIdx := warmupRng.NextUsize(nextKeyId)
			db.View(func(tx *nutsdb.Tx) error {
				_, _ = tx.Get("bench", []byte(fmt.Sprintf("key_%d", keyIdx)))
				return nil
			})
		} else {
			db.Update(func(tx *nutsdb.Tx) error {
				return tx.Put("bench", []byte(fmt.Sprintf("warmup_key_%d", warmupRng.Next())), value, 0)
			})
		}
	}

	// MEASURED SECTION
	reads := 0
	writes := 0

	start := time.Now()
	for _, op := range ops {
		key := fmt.Sprintf("key_%d", op.keyIdx)
		if op.isRead {
			db.View(func(tx *nutsdb.Tx) error {
				_, _ = tx.Get("bench", []byte(key)) // Ignore not found errors
				return nil
			})
			reads++
		} else {
			err := db.Update(func(tx *nutsdb.Tx) error {
				return tx.Put("bench", []byte(key), value, 0)
			})
			if err != nil {
				fmt.Fprintf(os.Stderr, "Put failed: %v\n", err)
				os.Exit(1)
			}
			writes++
		}
	}
	duration := time.Since(start)

	// Output JSON for parsing
	result := map[string]interface{}{
		"ops":         opCount,
		"reads":       reads,
		"writes":      writes,
		"read_pct":    float64(reads) / float64(opCount) * 100.0,
		"duration_ns": duration.Nanoseconds(),
		"ops_per_sec": float64(opCount) / duration.Seconds(),
		"ns_per_op":   float64(duration.Nanoseconds()) / float64(opCount),
	}
	json.NewEncoder(os.Stdout).Encode(result)
}
