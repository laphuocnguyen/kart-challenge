package memory

import (
	"bufio"
	"compress/gzip"
	"os"
	"runtime"
	"strings"
	"sync"

	"github.com/bits-and-blooms/bloom/v3"
)

const (
	linesPerChunk = 1_000_000
	falsePositive = 0.0000001
	channelFactor = 2
)

type FileIndex map[string][]*bloom.BloomFilter

type BloomIndex struct {
	workerIndexes []FileIndex
	jobs          chan chunkJob
	wg            sync.WaitGroup
}

type chunkJob struct {
	filePath       string
	promotionCodes []string
}

func New() *BloomIndex {
	workers := max(1, runtime.GOMAXPROCS(0)-1)
	indexes := make([]FileIndex, workers)
	for i := range indexes {
		indexes[i] = make(FileIndex)
	}

	return &BloomIndex{
		workerIndexes: indexes,
		jobs:          make(chan chunkJob, workers*channelFactor),
	}
}

func (b *BloomIndex) LoadSources(files []string) error {
	for i := range b.workerIndexes {
		b.wg.Add(1)
		go b.worker(b.workerIndexes[i])
	}

	for _, file := range files {
		if err := b.readFile(file); err != nil {
			return err
		}
	}

	close(b.jobs)
	b.wg.Wait()
	return nil
}

func (b *BloomIndex) readFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	r, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer r.Close()

	scanner := bufio.NewScanner(r)
	maxLineSize := 1024 * 1024 // 1MB
	scanner.Buffer(make([]byte, maxLineSize), maxLineSize)

	var batch []string

	for scanner.Scan() {
		batch = append(batch, scanner.Text())
		if len(batch) >= linesPerChunk {
			b.enqueue(path, batch)
			batch = nil
		}
	}

	if len(batch) > 0 {
		b.enqueue(path, batch)
	}

	return scanner.Err()
}

func (b *BloomIndex) enqueue(path string, lines []string) {
	promotionCodes := make([]string, len(lines))
	copy(promotionCodes, lines)

	b.jobs <- chunkJob{
		filePath:       path,
		promotionCodes: promotionCodes,
	}
}

func (b *BloomIndex) worker(index FileIndex) {
	defer b.wg.Done()

	for job := range b.jobs {
		filter := bloom.NewWithEstimates(uint(len(job.promotionCodes)), falsePositive)

		var validCount uint64

		for _, raw := range job.promotionCodes {
			if code := strings.TrimSpace(raw); code != "" {
				filter.AddString(code)
				validCount++
			}
		}

		index[job.filePath] = append(index[job.filePath], filter)
	}
}

func (b *BloomIndex) IsPromotionCodeValid(code string, minConfirmations int) bool {
	confirmed := make(map[string]struct{})

	for _, index := range b.workerIndexes {
		for source, filters := range index {
			if _, ok := confirmed[source]; ok {
				continue
			}

			for _, f := range filters {
				if f.TestString(code) {
					confirmed[source] = struct{}{}
					break
				}
			}

			if len(confirmed) >= minConfirmations {
				return true
			}
		}
	}

	return false
}

func (b *BloomIndex) Close() {

}
