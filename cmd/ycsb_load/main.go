// YCSB Load Phase - Populate database with initial records
//
// Usage: ycsb_load [record_count] [value_size]
//   record_count: Number of records to load (default: 10000)
//   value_size: Size of value in bytes (default: 100)
//
// This creates a database at /tmp/ycsb_go_db with sequential keys.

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
	recordCount := 10000
	valueSize := 100

	if len(os.Args) > 1 {
		if v, err := strconv.Atoi(os.Args[1]); err == nil {
			recordCount = v
		}
	}
	if len(os.Args) > 2 {
		if v, err := strconv.Atoi(os.Args[2]); err == nil {
			valueSize = v
		}
	}

	// Use fixed path for YCSB (so run phase can access the data)
	dbPath := "/tmp/ycsb_go_db"

	// Clean up any existing database
	os.RemoveAll(dbPath)

	// IDENTICAL CONFIG to Rust benchmark
	db, err := nutsdb.Open(nutsdb.DefaultOptions, nutsdb.WithDir(dbPath),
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
		return tx.NewKVBucket("ycsb")
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to create bucket: %v\n", err)
		os.Exit(1)
	}

	// Generate value (all zeros)
	value := make([]byte, valueSize)

	// Load phase
	start := time.Now()
	for i := 0; i < recordCount; i++ {
		// Key format: user<10-digit-padded-number>
		// This matches YCSB default key format
		key := fmt.Sprintf("user%010d", i)
		err := db.Update(func(tx *nutsdb.Tx) error {
			return tx.Put("ycsb", []byte(key), value, 0)
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Load put failed: %v\n", err)
			os.Exit(1)
		}
	}
	duration := time.Since(start)

	// Output JSON for parsing
	result := map[string]interface{}{
		"phase":        "load",
		"record_count": recordCount,
		"value_size":   valueSize,
		"duration_ns":  duration.Nanoseconds(),
		"ops_per_sec":  float64(recordCount) / duration.Seconds(),
	}
	json.NewEncoder(os.Stdout).Encode(result)
}
