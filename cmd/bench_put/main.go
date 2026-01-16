// Single PUT benchmark for performance comparison with Rust corroded_nutsdb
//
// Usage: bench_put [op_count] [value_size]
//   op_count: Number of put operations (default: 10000)
//   value_size: Size of value in bytes (default: 100)

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/nutsdb/nutsdb"
)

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
	dir, err := os.MkdirTemp("", "bench_put")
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

	// Warmup (100 ops, not measured)
	for i := 0; i < 100; i++ {
		db.Update(func(tx *nutsdb.Tx) error {
			return tx.Put("bench", []byte(fmt.Sprintf("warmup_%d", i)), value, 0)
		})
	}

	// MEASURED SECTION
	start := time.Now()
	for i := 0; i < opCount; i++ {
		err := db.Update(func(tx *nutsdb.Tx) error {
			return tx.Put("bench", []byte(fmt.Sprintf("key_%d", i)), value, 0)
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Put failed: %v\n", err)
			os.Exit(1)
		}
	}
	duration := time.Since(start)

	// Output JSON for parsing
	result := map[string]interface{}{
		"ops":         opCount,
		"duration_ns": duration.Nanoseconds(),
		"ops_per_sec": float64(opCount) / duration.Seconds(),
		"ns_per_op":   float64(duration.Nanoseconds()) / float64(opCount),
	}
	json.NewEncoder(os.Stdout).Encode(result)
}
