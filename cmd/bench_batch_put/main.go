// Batch PUT benchmark for performance comparison with Rust corroded_nutsdb
//
// Usage: bench_batch_put [op_count] [value_size] [batch_size]
//   op_count: Total number of put operations (default: 10000)
//   value_size: Size of value in bytes (default: 100)
//   batch_size: Number of operations per transaction (default: 100)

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
	batchSize := 100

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
	if len(os.Args) > 3 {
		if v, err := strconv.Atoi(os.Args[3]); err == nil {
			batchSize = v
		}
	}

	// Create temp directory
	dir, err := os.MkdirTemp("", "bench_batch_put")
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

	// Warmup (1 batch, not measured)
	warmupArgs := make([][]byte, batchSize*2)
	for i := 0; i < batchSize; i++ {
		warmupArgs[i*2] = []byte(fmt.Sprintf("warmup_%d", i))
		warmupArgs[i*2+1] = value
	}
	db.Update(func(tx *nutsdb.Tx) error {
		return tx.MSet("bench", 0, warmupArgs...)
	})

	// Prepare all keys upfront
	allKeys := make([]string, opCount)
	for i := 0; i < opCount; i++ {
		allKeys[i] = fmt.Sprintf("key_%d", i)
	}

	numBatches := (opCount + batchSize - 1) / batchSize

	// MEASURED SECTION
	start := time.Now()
	for batchIdx := 0; batchIdx < numBatches; batchIdx++ {
		batchStart := batchIdx * batchSize
		batchEnd := batchStart + batchSize
		if batchEnd > opCount {
			batchEnd = opCount
		}

		args := make([][]byte, (batchEnd-batchStart)*2)
		for i := batchStart; i < batchEnd; i++ {
			args[(i-batchStart)*2] = []byte(allKeys[i])
			args[(i-batchStart)*2+1] = value
		}

		err := db.Update(func(tx *nutsdb.Tx) error {
			return tx.MSet("bench", 0, args...)
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Batch put failed: %v\n", err)
			os.Exit(1)
		}
	}
	duration := time.Since(start)

	// Output JSON for parsing
	result := map[string]interface{}{
		"ops":         opCount,
		"batch_size":  batchSize,
		"num_batches": numBatches,
		"duration_ns": duration.Nanoseconds(),
		"ops_per_sec": float64(opCount) / duration.Seconds(),
		"ns_per_op":   float64(duration.Nanoseconds()) / float64(opCount),
	}
	json.NewEncoder(os.Stdout).Encode(result)
}
