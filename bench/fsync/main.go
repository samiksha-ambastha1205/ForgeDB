package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	recordCount = 10000
	recordSize  = 64
)

func runExperiment(name string, syncEvery int) error {
	path := filepath.Join("results", name+".dat")

	file, err := os.Create(path)
	if err != nil {
		return err
	}

	start := time.Now()

	var record [recordSize]byte

	for i := 0; i < recordCount; i++ {
		binary.BigEndian.PutUint64(record[:8], uint64(i))

		for j := 8; j < recordSize; j++ {
			record[j] = 'x'
		}

		n, err := file.Write(record[:])
		if err != nil {
			file.Close()
			return err
		}
		if n != recordSize {
			file.Close()
			return fmt.Errorf("short write: %d bytes", n)
		}

		if syncEvery > 0 && (i+1)%syncEvery == 0 {
			if err := file.Sync(); err != nil {
				file.Close()
				return err
			}
		}
	}

	elapsed := time.Since(start)

	if err := file.Close(); err != nil {
		return err
	}

	fmt.Printf("%-25s %v\n", name, elapsed)
	return nil
}

func main() {
	if err := os.MkdirAll("results", 0755); err != nil {
		panic(err)
	}

	fmt.Println("ForgeDB fsync experiment")
	fmt.Printf("Records: %d | Record size: %d bytes\n\n",
		recordCount, recordSize)

	if err := runExperiment("no_sync", 0); err != nil {
		panic(err)
	}

	if err := runExperiment("sync_every_record", 1); err != nil {
		panic(err)
	}

	if err := runExperiment("sync_every_100", 100); err != nil {
		panic(err)
	}
}
