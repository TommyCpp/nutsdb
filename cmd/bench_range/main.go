// Range scan benchmark for performance comparison with Rust corroded_nutsdb
//
// Usage: bench_range [total_keys] [scan_size]
//   total_keys: Number of keys to pre-populate (default: 10000)
//   scan_size: Number of keys to scan in each range query (default: 100)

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
	totalKeys := 10000
	scanSize := 100

	if len(os.Args) > 1 {
		if v, err := strconv.Atoi(os.Args[1]); err == nil {
			totalKeys = v
		}
	}
	if len(os.Args) > 2 {
		if v, err := strconv.Atoi(os.Args[2]); err == nil {
			scanSize = v
		}
	}

	// Create temp directory
	dir, err := os.MkdirTemp("", "bench_range")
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

	value := make([]byte, 100) // Fixed 100 byte value

	// Pre-populate database with sequential keys (not measured)
	// Using zero-padded keys for proper lexicographic ordering
	for i := 0; i < totalKeys; i++ {
		key := fmt.Sprintf("key_%08d", i)
		db.Update(func(tx *nutsdb.Tx) error {
			return tx.Put("bench", []byte(key), value, 0)
		})
	}

	// Calculate how many range scans we can do
	numScans := totalKeys / scanSize
	if numScans == 0 {
		fmt.Fprintf(os.Stderr, "Error: scan_size (%d) is larger than total_keys (%d)\n", scanSize, totalKeys)
		os.Exit(1)
	}

	// Warmup (10 scans, not measured)
	for i := 0; i < 10; i++ {
		startIdx := (i * scanSize) % totalKeys
		endIdx := startIdx + scanSize
		startKey := fmt.Sprintf("key_%08d", startIdx)
		endKey := fmt.Sprintf("key_%08d", endIdx)

		db.View(func(tx *nutsdb.Tx) error {
			_, _ = tx.RangeScan("bench", []byte(startKey), []byte(endKey))
			return nil
		})
	}

	// MEASURED SECTION - perform numScans range scans
	start := time.Now()
	for i := 0; i < numScans; i++ {
		startIdx := i * scanSize
		endIdx := startIdx + scanSize
		startKey := fmt.Sprintf("key_%08d", startIdx)
		endKey := fmt.Sprintf("key_%08d", endIdx)

		err := db.View(func(tx *nutsdb.Tx) error {
			results, err := tx.RangeScan("bench", []byte(startKey), []byte(endKey))
			if err != nil {
				return err
			}
			// Ensure we actually got the data (prevent optimization)
			if len(results) == 0 {
				return fmt.Errorf("empty results")
			}
			return nil
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Range scan failed: %v\n", err)
			os.Exit(1)
		}
	}
	duration := time.Since(start)

	totalKeysScanned := numScans * scanSize

	// Output JSON for parsing
	result := map[string]interface{}{
		"total_keys":   totalKeys,
		"scan_size":    scanSize,
		"num_scans":    numScans,
		"keys_scanned": totalKeysScanned,
		"duration_ns":  duration.Nanoseconds(),
		"scans_per_sec": float64(numScans) / duration.Seconds(),
		"keys_per_sec":  float64(totalKeysScanned) / duration.Seconds(),
	}
	json.NewEncoder(os.Stdout).Encode(result)
}
