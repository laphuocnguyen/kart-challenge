package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"time"

	handlers "kart-challenge/internal/api/handler"
	"kart-challenge/internal/domain/entity"

	cache "kart-challenge/internal/infrastructure/bloom/memory"
	cacheRedis "kart-challenge/internal/infrastructure/bloom/redis"
	"kart-challenge/internal/middleware"
	"kart-challenge/internal/util/config"
	"kart-challenge/internal/util/database/mysql"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	absPath, err := filepath.Abs(".")
	if err != nil {
		log.Fatalf("failed to resolve base path: %v", err)
	}

	// ---- Load config
	cfg := config.LoadConfig(filepath.Join(absPath, "config.ini"))

	// ---- Init database
	db := mysql.Connect(cfg.Database)
	if err := db.AutoMigrate(&entity.Product{}, &entity.Order{}, &entity.OrderItem{}); err != nil {
		log.Fatalf("auto migrate failed: %v", err)
	}

	promotionFiles := []string{
		"./promotiondata/couponbase1.gz",
		"./promotiondata/couponbase2.gz",
		"./promotiondata/couponbase3.gz",
	}

	// ---- Promotion cache (memory / redis)
	promotionCache, err := initPromotionCache(cfg, promotionFiles)
	if err != nil {
		log.Fatalf("Init promotion cache failed: %v", err)
	}
	defer promotionCache.Close()

	go preloadPromotionCache(ctx, promotionCache, promotionFiles)

	// ---- Start server metric logger
	go logServerMetrics(ctx)

	// ---- HTTP server
	router := setupRouter(db, promotionCache, absPath)
	log.Printf("server listening on :%s", cfg.App.Port)

	if err := router.Run(":" + cfg.App.Port); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}

func initPromotionCache(cfg *config.Config, files []string) (handlers.Cache, error) {
	switch cfg.Promotion.Backend {
	case "redis":
		return createRedisBloomCache(files)
	case "memory":
		fallthrough
	default:
		return createMemoryBloomCache()
	}
}

func createMemoryBloomCache() (handlers.Cache, error) {
	return cache.New(), nil
}

func createRedisBloomCache(files []string) (handlers.Cache, error) {

	redisHost := flag.String("redis-host", "redis", "Redis host")
	redisPort := flag.String("redis-port", "6379", "Redis port")
	writerInstances := max(1, runtime.GOMAXPROCS(0)-1)
	// Parse flags
	writers := flag.Int("writers", writerInstances, "Number of Redis writer goroutines")
	channelSize := flag.Int("lchannel-size", writerInstances*2, "Code batch channel buffer size")
	batchSize := flag.Int("batch-size", 100000, "Batch size for reading")
	flag.Parse()

	config := cacheRedis.Config{
		Files:         files,
		RedisHost:     *redisHost,
		RedisPort:     *redisPort,
		ReaderWorkers: len(files), // 1 reader per file
		WriterWorkers: *writers,
		ChannelSize:   *channelSize,
		BatchSize:     *batchSize,
	}

	return cacheRedis.New(config)
}

func setupRouter(db any, promotionCache handlers.Cache, basePath string) *gin.Engine {
	r := gin.Default()
	r.Use(middleware.CORSMiddleware())

	api := r.Group("/api")
	gormDB, ok := db.(*gorm.DB)
	if !ok {
		log.Fatal("db is not *gorm.DB")
	}
	handler := handlers.NewHandler(
		handlers.WithDB(gormDB),
		handlers.WithInfo(handlers.InfoOption{
			BasePath:       basePath,
			PromotionCache: promotionCache,
		}),
	)

	api.GET("/product", handler.ListProducts())
	api.GET("/product/:productId", handler.GetProduct())
	api.POST("/product", middleware.APIKeyAuth(), handler.CreateProduct())
	api.POST("/order", middleware.APIKeyAuth(), handler.PlaceOrder())

	return r
}

func preloadPromotionCache(ctx context.Context, promotionCache handlers.Cache, files []string) {
	start := time.Now()
	log.Printf("loading promotion cache...")

	if err := promotionCache.LoadSources(files); err != nil {
		log.Printf("promotion cache load failed: %v", err)
		return
	}

	log.Printf("promotion cache loaded in %s", time.Since(start))

	<-ctx.Done()
}

func logServerMetrics(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			log.Printf(
				"[RUNTIME] goroutines=%d cpu=%d heap=%dMB sys=%dMB gc=%d",
				runtime.NumGoroutine(),
				runtime.GOMAXPROCS(0),
				m.HeapAlloc/1024/1024,
				m.Sys/1024/1024,
				m.NumGC,
			)
		}
	}
}

func showServerStats() {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	for range ticker.C {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		allocMB := float64(m.Alloc) / 1024 / 1024
		totalMB := float64(m.TotalAlloc) / 1024 / 1024
		sysMB := float64(m.Sys) / 1024 / 1024
		numGC := m.NumGC
		numGoroutine := runtime.NumGoroutine()
		numCPU := runtime.NumCPU()
		fmt.Printf("[STATS] Goroutines: %d | CPUs: %d | Alloc: %.2f MB | TotalAlloc: %.2f MB | Sys: %.2f MB | GCs: %d\n",
			numGoroutine, numCPU, allocMB, totalMB, sysMB, numGC)
	}
}
