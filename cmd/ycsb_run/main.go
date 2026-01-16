// YCSB Benchmark - Load and execute workload
//
// Usage: ycsb_run <workload> [operation_count] [record_count] [value_size]
//   workload: a, b, c, d, or f
//   operation_count: Number of operations to run (default: 10000)
//   record_count: Number of records to pre-load (default: 10000)
//   value_size: Size of value in bytes (default: 100)
//
// Workloads:
//   a - Update heavy: 50% read, 50% update
//   b - Read mostly:  95% read, 5% update
//   c - Read only:    100% read
//   d - Read latest:  95% read, 5% insert (reads prefer recent)
//   f - Read-modify-write: 50% read, 50% RMW
//
// This benchmark loads data first (not measured), then runs the workload (measured).

package main

import (
	"encoding/json"
	"fmt"
	"math"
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

func (l *Lcg) NextF64() float64 {
	// Return value in [0, 1)
	return float64(l.Next()>>11) / float64(uint64(1)<<53)
}

// ZipfianGenerator generates values with Zipf-like distribution
// Uses the algorithm from YCSB paper
type ZipfianGenerator struct {
	items int
	theta float64
	zetan float64
	alpha float64
	eta   float64
	rng   *Lcg
}

func NewZipfianGenerator(items int, theta float64, seed uint64) *ZipfianGenerator {
	zetan := zeta(items, theta)
	zeta2 := zeta(2, theta)

	alpha := 1.0 / (1.0 - theta)
	eta := (1.0 - math.Pow(2.0/float64(items), 1.0-theta)) / (1.0 - zeta2/zetan)

	return &ZipfianGenerator{
		items: items,
		theta: theta,
		zetan: zetan,
		alpha: alpha,
		eta:   eta,
		rng:   NewLcg(seed),
	}
}

// zeta calculates zeta(n, theta) = sum_{i=1}^{n} 1/i^theta
func zeta(n int, theta float64) float64 {
	sum := 0.0
	for i := 1; i <= n; i++ {
		sum += 1.0 / math.Pow(float64(i), theta)
	}
	return sum
}

// Next generates next value in [0, items)
func (z *ZipfianGenerator) Next() int {
	u := z.rng.NextF64()
	uz := u * z.zetan

	if uz < 1.0 {
		return 0
	}
	if uz < 1.0+math.Pow(0.5, z.theta) {
		return 1
	}

	return int(float64(z.items)*math.Pow(z.eta*u-z.eta+1.0, z.alpha)) % z.items
}

// LatestGenerator generates values biased towards recently inserted records
type LatestGenerator struct {
	basis     *ZipfianGenerator
	maxRecord int
}

func NewLatestGenerator(maxRecord int, theta float64, seed uint64) *LatestGenerator {
	return &LatestGenerator{
		basis:     NewZipfianGenerator(maxRecord, theta, seed),
		maxRecord: maxRecord,
	}
}

func (l *LatestGenerator) Next() int {
	offset := l.basis.Next()
	// Bias towards higher (more recent) record numbers
	if offset >= l.maxRecord {
		return 0
	}
	return l.maxRecord - 1 - offset
}

func (l *LatestGenerator) SetMax(max int) {
	l.maxRecord = max
}

type OperationType int

const (
	OpRead OperationType = iota
	OpUpdate
	OpInsert
	OpReadModifyWrite
)

type Operation struct {
	Type OperationType
	Idx  int
}

func generateWorkload(workload byte, ops int, records int, seed uint64) ([]Operation, int) {
	rng := NewLcg(seed)
	zipf := NewZipfianGenerator(records, 0.99, seed+1)
	latest := NewLatestGenerator(records, 0.99, seed+2)
	nextInsert := records

	operations := make([]Operation, ops)

	for i := 0; i < ops; i++ {
		r := rng.Next() % 100

		switch workload {
		case 'a':
			// 50% read, 50% update
			if r < 50 {
				operations[i] = Operation{Type: OpRead, Idx: zipf.Next()}
			} else {
				operations[i] = Operation{Type: OpUpdate, Idx: zipf.Next()}
			}
		case 'b':
			// 95% read, 5% update
			if r < 95 {
				operations[i] = Operation{Type: OpRead, Idx: zipf.Next()}
			} else {
				operations[i] = Operation{Type: OpUpdate, Idx: zipf.Next()}
			}
		case 'c':
			// 100% read
			operations[i] = Operation{Type: OpRead, Idx: zipf.Next()}
		case 'd':
			// 95% read (latest), 5% insert
			if r < 95 {
				latest.SetMax(nextInsert)
				operations[i] = Operation{Type: OpRead, Idx: latest.Next()}
			} else {
				operations[i] = Operation{Type: OpInsert, Idx: nextInsert}
				nextInsert++
			}
		case 'f':
			// 50% read, 50% read-modify-write
			if r < 50 {
				operations[i] = Operation{Type: OpRead, Idx: zipf.Next()}
			} else {
				operations[i] = Operation{Type: OpReadModifyWrite, Idx: zipf.Next()}
			}
		default:
			fmt.Fprintf(os.Stderr, "Unknown workload: %c\n", workload)
			os.Exit(1)
		}
	}

	return operations, nextInsert
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "Usage: ycsb_run <workload> [operation_count] [record_count] [value_size]")
		fmt.Fprintln(os.Stderr, "  workload: a, b, c, d, or f")
		os.Exit(1)
	}

	workload := os.Args[1][0]
	opCount := 10000
	recordCount := 10000
	valueSize := 100

	if len(os.Args) > 2 {
		if v, err := strconv.Atoi(os.Args[2]); err == nil {
			opCount = v
		}
	}
	if len(os.Args) > 3 {
		if v, err := strconv.Atoi(os.Args[3]); err == nil {
			recordCount = v
		}
	}
	if len(os.Args) > 4 {
		if v, err := strconv.Atoi(os.Args[4]); err == nil {
			valueSize = v
		}
	}

	// Fixed seed for reproducibility (same as Rust)
	seed := uint64(42)

	// Create temp directory (fresh database each run)
	dir, err := os.MkdirTemp("", "ycsb_run")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to create temp dir: %v\n", err)
		os.Exit(1)
	}
	defer os.RemoveAll(dir)

	// Open fresh database
	db, err := nutsdb.Open(nutsdb.DefaultOptions, nutsdb.WithDir(dir),
		nutsdb.WithSegmentSize(256*1024*1024),
		nutsdb.WithSyncEnable(false),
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

	// Value for updates/inserts
	value := make([]byte, valueSize)

	// LOAD PHASE (not measured) - pre-populate database
	for i := 0; i < recordCount; i++ {
		key := fmt.Sprintf("user%010d", i)
		err := db.Update(func(tx *nutsdb.Tx) error {
			return tx.Put("ycsb", []byte(key), value, 0)
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Load put failed: %v\n", err)
			os.Exit(1)
		}
	}

	// Generate workload
	operations, _ := generateWorkload(workload, opCount, recordCount, seed)

	// Counters
	readCount := 0
	updateCount := 0
	insertCount := 0
	rmwCount := 0

	// MEASURED SECTION
	start := time.Now()
	for _, op := range operations {
		key := fmt.Sprintf("user%010d", op.Idx)

		switch op.Type {
		case OpRead:
			db.View(func(tx *nutsdb.Tx) error {
				_, _ = tx.Get("ycsb", []byte(key))
				return nil
			})
			readCount++
		case OpUpdate:
			err := db.Update(func(tx *nutsdb.Tx) error {
				return tx.Put("ycsb", []byte(key), value, 0)
			})
			if err != nil {
				fmt.Fprintf(os.Stderr, "Update failed: %v\n", err)
				os.Exit(1)
			}
			updateCount++
		case OpInsert:
			err := db.Update(func(tx *nutsdb.Tx) error {
				return tx.Put("ycsb", []byte(key), value, 0)
			})
			if err != nil {
				fmt.Fprintf(os.Stderr, "Insert failed: %v\n", err)
				os.Exit(1)
			}
			insertCount++
		case OpReadModifyWrite:
			// Read
			db.View(func(tx *nutsdb.Tx) error {
				_, _ = tx.Get("ycsb", []byte(key))
				return nil
			})
			// Modify-write
			err := db.Update(func(tx *nutsdb.Tx) error {
				return tx.Put("ycsb", []byte(key), value, 0)
			})
			if err != nil {
				fmt.Fprintf(os.Stderr, "RMW write failed: %v\n", err)
				os.Exit(1)
			}
			rmwCount++
		}
	}
	duration := time.Since(start)

	// Output JSON for parsing
	result := map[string]interface{}{
		"workload":        string(workload),
		"record_count":    recordCount,
		"operation_count": opCount,
		"value_size":      valueSize,
		"duration_ns":     duration.Nanoseconds(),
		"ops_per_sec":     float64(opCount) / duration.Seconds(),
		"read_count":      readCount,
		"update_count":    updateCount,
		"insert_count":    insertCount,
		"rmw_count":       rmwCount,
	}
	json.NewEncoder(os.Stdout).Encode(result)
}
