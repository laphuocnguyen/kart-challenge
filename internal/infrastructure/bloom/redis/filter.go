package redis

import (
	"bufio"
	"compress/gzip"
	"context"
	"fmt"
	"log"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"kart-challenge/internal/util/database/redis"
)

// Config holds loader configuration
type Config struct {
	Files         []string
	RedisHost     string
	RedisPort     string
	RedisPassword string
	ReaderWorkers int // Number of file readers (default: 1 per file)
	WriterWorkers int // Number of Redis writers (default: 32)
	ChannelSize   int // Size of code channel buffer
	BatchSize     int // Batch size for reading
}

// CodeBatch represents a batch of codes to write
type CodeBatch struct {
	Codes     []string
	FileID    string
	FilterKey string
}

// Stats tracks processing statistics
type Stats struct {
	TotalCodes     atomic.Int64
	TotalBatches   atomic.Int64
	ProcessedFiles atomic.Int64
	Errors         atomic.Int64
	StartTime      time.Time
}

type PromotionIndexLoader struct {
	sourceIDs   []string
	bloomClient *redis.BloomClient
	redisClient *redis.RedisClient
	config      Config

	// Pipeline channels
	codeBatches chan CodeBatch

	// Context for cancellation
	ctx    context.Context
	cancel context.CancelFunc

	// Stats
	stats *Stats
}

type promoJob struct {
	code     string
	sourceID string
}

func New(config Config) (*PromotionIndexLoader, error) {
	// Connect to RedisBloom
	bloomClient, err := redis.NewBloomClient(
		config.RedisHost,
		config.RedisPort,
		config.RedisPassword,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to RedisBloom: %w", err)
	}

	// Connect to Redis
	redisClient, err := redis.NewRedisClient(
		config.RedisHost,
		config.RedisPort,
		config.RedisPassword,
	)
	if err != nil {
		bloomClient.Close()
		return nil, fmt.Errorf("failed to connect to Redis: %w", err)
	}

	ctx, cancel := context.WithCancel(context.Background())

	loader := &PromotionIndexLoader{
		config:      config,
		bloomClient: bloomClient,
		redisClient: redisClient,
		codeBatches: make(chan CodeBatch, config.ChannelSize),
		ctx:         ctx,
		cancel:      cancel,
		stats: &Stats{
			StartTime: time.Now(),
		},
	}

	return loader, nil
}

func (l *PromotionIndexLoader) LoadSources(files []string) error {
	log.Printf("Starting pipeline loader...")
	log.Printf("Files: %d", len(l.config.Files))
	log.Printf("Reader goroutines: %d", l.config.ReaderWorkers)
	log.Printf("Writer goroutines: %d", l.config.WriterWorkers)
	log.Printf("Channel buffer: %d batches", l.config.ChannelSize)

	// Start stats monitor
	// go l.monitorStats()

	// Wait groups
	var readersWg sync.WaitGroup
	var writersWg sync.WaitGroup

	// Start writer goroutines (32+ workers)
	for i := 0; i < l.config.WriterWorkers; i++ {
		writersWg.Add(1)
		go l.writer(i+1, &writersWg)
	}

	// Start reader goroutines (1 per file)
	for i, filePath := range l.config.Files {
		readersWg.Add(1)
		fileID := fmt.Sprintf("file_%d", i+1)
		l.sourceIDs = append(l.sourceIDs, fileID)
		go l.reader(fileID, filePath, &readersWg)
	}

	// Wait for all readers to finish
	go func() {
		readersWg.Wait()
		close(l.codeBatches) // Signal writers to stop
		log.Println("All readers finished, closing channel...")
	}()

	// Wait for all writers to finish
	writersWg.Wait()

	// Print final stats
	l.printFinalStats()
	return nil
}

func (l *PromotionIndexLoader) IsPromotionCodeValid(code string, minSources int) bool {
	if minSources <= 0 {
		minSources = 1
	}

	matchedSources := make([]string, 0)

	for _, sourceID := range l.sourceIDs {
		filterKey := bloomKey(sourceID)
		exists, err := l.bloomClient.Exists(filterKey, code)
		if err != nil {
			log.Printf("bloom check failed (%s): %v", sourceID, err)
			continue
		}

		if exists {
			matchedSources = append(matchedSources, sourceID)
		}
	}

	return len(matchedSources) >= minSources

	// if len(matchedSources) < minSources {
	// 	return false
	// }

	// exactKey := exactPromoKey(code)
	// sources, err := l.redisClient.SMembers(exactKey)
	// if err != nil {
	// 	return false
	// }

	// return len(sources) >= minSources
}

func bloomKey(sourceID string) string {
	return fmt.Sprintf("bloom:file:%s", sourceID)
}

func exactPromoKey(code string) string {
	return fmt.Sprintf("promo:%s", code)
}

// reader reads a file and sends batches to the channel
func (l *PromotionIndexLoader) reader(fileID, filePath string, wg *sync.WaitGroup) {
	defer wg.Done()

	log.Printf("[Reader %s] Starting to read %s", fileID, filePath)

	// Open file
	f, err := os.Open(filePath)
	if err != nil {
		log.Printf("[Reader %s] Failed to open file: %v", fileID, err)
		l.stats.Errors.Add(1)
		return
	}
	defer f.Close()

	// Create gzip reader
	gz, err := gzip.NewReader(f)
	if err != nil {
		log.Printf("[Reader %s] Failed to create gzip reader: %v", fileID, err)
		l.stats.Errors.Add(1)
		return
	}
	defer gz.Close()

	// Scanner with large buffer
	scanner := bufio.NewScanner(gz)
	buf := make([]byte, 0, 64*1024)
	scanner.Buffer(buf, 1024*1024)

	// Reserve Bloom Filter for this file
	filterKey := fmt.Sprintf("bloom:file:%s", fileID)
	if err := l.bloomClient.Reserve(filterKey, 0.0000001, 100_000_000); err != nil {
		if err.Error() != "ERR item exists" {
			log.Printf("[Reader %s] Failed to reserve BF: %v", fileID, err)
			l.stats.Errors.Add(1)
			return
		}
	}

	batch := make([]string, 0, l.config.BatchSize)
	localCount := int64(0)

	for scanner.Scan() {
		select {
		case <-l.ctx.Done():
			log.Printf("[Reader %s] Cancelled", fileID)
			return
		default:
		}

		code := strings.TrimSpace(scanner.Text())
		if code == "" {
			continue
		}

		batch = append(batch, code)
		localCount++

		// Send batch when full
		if len(batch) >= l.config.BatchSize {
			l.sendBatch(CodeBatch{
				Codes:     batch,
				FileID:    fileID,
				FilterKey: filterKey,
			})

			batch = make([]string, 0, l.config.BatchSize)

			// Update stats
			l.stats.TotalCodes.Add(int64(l.config.BatchSize))
		}
	}

	if err := scanner.Err(); err != nil {
		log.Printf("[Reader %s] Scanner error: %v", fileID, err)
		l.stats.Errors.Add(1)
	}

	// Send remaining batch
	if len(batch) > 0 {
		l.sendBatch(CodeBatch{
			Codes:     batch,
			FileID:    fileID,
			FilterKey: filterKey,
		})
		l.stats.TotalCodes.Add(int64(len(batch)))
	}

	l.stats.ProcessedFiles.Add(1)
	log.Printf("[Reader %s] Finished: %d codes read", fileID, localCount)
}

// sendBatch sends a batch to the channel (with backpressure handling)
func (l *PromotionIndexLoader) sendBatch(batch CodeBatch) {
	select {
	case <-l.ctx.Done():
		return
	case l.codeBatches <- batch:
		l.stats.TotalBatches.Add(1)
	}
}

// writer reads batches from channel and writes to Redis
func (l *PromotionIndexLoader) writer(id int, wg *sync.WaitGroup) {
	defer wg.Done()

	log.Printf("[Writer #%d] Started", id)

	localBatches := int64(0)
	localCodes := int64(0)

	for batch := range l.codeBatches {
		select {
		case <-l.ctx.Done():
			log.Printf("[Writer #%d] Cancelled", id)
			return
		default:
		}

		// Write to RedisBloom
		if err := l.writeBatch(batch); err != nil {
			log.Printf("[Writer #%d] Error writing batch for %s: %v",
				id, batch.FileID, err)
			l.stats.Errors.Add(1)
			continue
		}

		localBatches++
		localCodes += int64(len(batch.Codes))

		// Log progress every 100 batches
		if localBatches%100 == 0 {
			log.Printf("[Writer #%d] Progress: %d batches, %d codes",
				id, localBatches, localCodes)
		}
	}

	log.Printf("[Writer #%d] Finished: %d batches, %d codes",
		id, localBatches, localCodes)
}

// writeBatch writes a batch to Redis
func (l *PromotionIndexLoader) writeBatch(batch CodeBatch) error {
	// Step 1: Add to Bloom Filter (smaller batches for better performance)
	bloomBatchSize := 1000
	for i := 0; i < len(batch.Codes); i += bloomBatchSize {
		end := i + bloomBatchSize
		if end > len(batch.Codes) {
			end = len(batch.Codes)
		}

		subBatch := batch.Codes[i:end]
		if _, err := l.bloomClient.AddMulti(batch.FilterKey, subBatch); err != nil {
			return fmt.Errorf("failed to add to bloom filter: %w", err)
		}
	}

	// Step 2: Store exact codes
	// if err := l.storeExactBatch(batch.Codes, batch.FileID); err != nil {
	// 	return fmt.Errorf("failed to store exact codes: %w", err)
	// }

	return nil
}

// storeExactBatch stores exact codes in Redis Sets with chunking
func (l *PromotionIndexLoader) storeExactBatch(codes []string, fileID string) error {
	// Split into smaller chunks to avoid timeout
	chunkSize := 1000 // ← Process 1000 codes at a time

	for i := 0; i < len(codes); i += chunkSize {
		end := i + chunkSize
		if end > len(codes) {
			end = len(codes)
		}

		chunk := codes[i:end]

		// Process chunk with retry
		if err := l.storeChunkWithRetry(chunk, fileID, 3); err != nil {
			return fmt.Errorf("failed to store chunk at offset %d: %w", i, err)
		}
	}

	return nil
}

// storeChunkWithRetry stores a chunk with automatic retry
func (l *PromotionIndexLoader) storeChunkWithRetry(codes []string, fileID string, maxRetries int) error {
	var lastErr error

	for attempt := 0; attempt < maxRetries; attempt++ {
		if attempt > 0 {
			// Exponential backoff
			backoff := time.Duration(attempt) * 500 * time.Millisecond
			log.Printf("Retry attempt %d after %v", attempt, backoff)
			time.Sleep(backoff)
		}

		if err := l.storeChunk(codes, fileID); err != nil {
			lastErr = err
			log.Printf("Attempt %d failed: %v", attempt+1, err)
			continue
		}

		// Success
		return nil
	}

	return fmt.Errorf("all retry attempts failed: %w", lastErr)
}

// storeChunk stores a single chunk
func (l *PromotionIndexLoader) storeChunk(codes []string, fileID string) error {
	pipe := l.redisClient.Pipeline()
	ctx := l.redisClient.GetContext()

	for _, code := range codes {
		key := fmt.Sprintf("promo:%s", code)
		pipe.SAdd(ctx, key, fileID)
		pipe.Expire(ctx, key, 30*24*time.Hour)
	}

	// Execute with context timeout
	ctxWithTimeout, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	_, err := pipe.Exec(ctxWithTimeout)
	return err
}

// monitorStats monitors and prints stats periodically
func (l *PromotionIndexLoader) monitorStats() {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-l.ctx.Done():
			return
		case <-ticker.C:
			l.printCurrentStats()
		}
	}
}

// printCurrentStats prints current statistics
func (l *PromotionIndexLoader) printCurrentStats() {
	elapsed := time.Since(l.stats.StartTime)
	totalCodes := l.stats.TotalCodes.Load()
	totalBatches := l.stats.TotalBatches.Load()
	processedFiles := l.stats.ProcessedFiles.Load()
	errors := l.stats.Errors.Load()

	codesPerSec := float64(totalCodes) / elapsed.Seconds()

	log.Printf("\n%s", strings.Repeat("=", 80))
	log.Printf("PROGRESS UPDATE - Elapsed: %v", elapsed.Round(time.Second))
	log.Printf("Files: %d/%d processed", processedFiles, len(l.config.Files))
	log.Printf("Codes: %d (%.0f codes/sec)", totalCodes, codesPerSec)
	log.Printf("Batches: %d", totalBatches)
	log.Printf("Channel: %d/%d batches queued",
		len(l.codeBatches), l.config.ChannelSize)
	log.Printf("Errors: %d", errors)
	log.Printf("Goroutines: %d active", runtime.NumGoroutine())
	log.Printf("%s\n", strings.Repeat("=", 80))
}

// printFinalStats prints final statistics
func (l *PromotionIndexLoader) printFinalStats() {
	elapsed := time.Since(l.stats.StartTime)
	totalCodes := l.stats.TotalCodes.Load()
	totalBatches := l.stats.TotalBatches.Load()
	errors := l.stats.Errors.Load()

	codesPerSec := float64(totalCodes) / elapsed.Seconds()

	fmt.Printf("\n%s\n", strings.Repeat("=", 80))
	fmt.Println("FINAL SUMMARY")
	fmt.Printf("%s\n", strings.Repeat("=", 80))
	fmt.Printf("Total Files: %d\n", len(l.config.Files))
	fmt.Printf("Total Codes: %d\n", totalCodes)
	fmt.Printf("Total Batches: %d\n", totalBatches)
	fmt.Printf("Total Duration: %v\n", elapsed.Round(time.Second))
	fmt.Printf("Average Speed: %.0f codes/sec\n", codesPerSec)
	fmt.Printf("Peak Goroutines: %d\n", runtime.NumGoroutine())
	fmt.Printf("Errors: %d\n", errors)
	fmt.Printf("%s\n", strings.Repeat("=", 80))
}

// Close closes all connections
func (l *PromotionIndexLoader) Close() {
	l.cancel()
	if l.bloomClient != nil {
		l.bloomClient.Close()
	}
	if l.redisClient != nil {
		l.redisClient.Close()
	}
}
