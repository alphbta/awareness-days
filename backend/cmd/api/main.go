package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"backend/internal"
	"backend/internal/materials"
	"backend/internal/recording"
	"backend/internal/storage"
	"backend/internal/summarize"
	"backend/internal/transcribe"
	"backend/internal/webrtc"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"

	lksdk "github.com/livekit/server-sdk-go/v2"
)

func main() {
	_ = godotenv.Load()
	ctx := context.Background()

	db, err := pgxpool.New(ctx, env("DATABASE_URL", "postgres://app:app@localhost:5432/awareness_days?sslmode=disable"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	if err := db.Ping(ctx); err != nil {
		log.Fatal(err)
	}

	cfg := internal.Config{
		JWTSecret: env("JWT_SECRET", "change-me-in-production"),
		PublicURL: env("WEB_ORIGIN", "http://localhost:5173"),
	}

	livekitURL, lkKey, lkSecret := os.Getenv("LIVEKIT_URL"), os.Getenv("LIVEKIT_API_KEY"), os.Getenv("LIVEKIT_API_SECRET")
	if lkKey != "" && lkSecret != "" && livekitURL != "" {
		cfg.Video = webrtc.NewLiveKitProvider(lkKey, lkSecret, livekitURL)
	}

	storeCfg := storage.Config{
		Endpoint:          os.Getenv("MINIO_ENDPOINT"),
		PublicEndpoint:    os.Getenv("MINIO_PUBLIC_ENDPOINT"),
		AccessKey:         os.Getenv("MINIO_ROOT_USER"),
		SecretKey:         os.Getenv("MINIO_ROOT_PASSWORD"),
		UseSSL:            os.Getenv("MINIO_USE_SSL") == "true",
		BucketRecordings:  env("MINIO_BUCKET", "recordings"),
		BucketTranscripts: env("MINIO_BUCKET_TRANSCRIPTS", "transcripts"),
		BucketProtocols:   env("MINIO_BUCKET_PROTOCOLS", "protocols"),
	}
	store := connectStorage(ctx, storeCfg)
	cfg.Store = store

	api := internal.NewAPI(db, cfg)

	if cfg.Video != nil && store != nil {
		api.SetRecorder(recording.New(
			lksdk.NewEgressClient(livekitURL, lkKey, lkSecret),
			recording.S3{
				AccessKey: storeCfg.AccessKey,
				Secret:    storeCfg.SecretKey,
				// адрес MinIO так, как его видит контейнер egress (внутри docker-сети)
				Endpoint: env("LIVEKIT_MINIO_ENDPOINT", "http://minio:9000"),
				Bucket:   storeCfg.BucketRecordings,
			},
			api.RecordingFinished))
	} else {
		log.Println("recording is disabled: LiveKit or S3 storage is not configured")
	}

	worker := &materials.Worker{DB: db}
	if store != nil {
		worker.Files = store
	}
	if u := os.Getenv("TRANSCRIBE_URL"); u != "" {
		worker.Transcriber = transcribe.New(u,
			env("TRANSCRIBE_MODEL", "Systran/faster-whisper-small"),
			env("TRANSCRIBE_LANGUAGE", "ru"),
			os.Getenv("TRANSCRIBE_API_KEY"))
	}
	if u := os.Getenv("LLM_URL"); u != "" {
		numCtx, _ := strconv.Atoi(env("LLM_NUM_CTX", "16384"))
		worker.Summarizer = summarize.New(u, env("LLM_MODEL", "qwen2.5:7b"), numCtx)
	}
	workerCtx, stopWorker := context.WithCancel(ctx)
	defer stopWorker()
	go worker.Run(workerCtx)

	srv := &http.Server{
		Addr:              env("API_ADDR", ":8080"),
		Handler:           api.Router(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		log.Printf("API listening on %s", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	stopWorker()

	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdown)
}

func connectStorage(ctx context.Context, cfg storage.Config) *storage.Store {
	if cfg.Endpoint == "" {
		log.Println("S3 storage is disabled: MINIO_ENDPOINT is not set")
		return nil
	}
	var lastErr error
	for i := 0; i < 10; i++ {
		c, cancel := context.WithTimeout(ctx, 10*time.Second)
		st, err := storage.New(c, cfg)
		cancel()
		if err == nil {
			log.Println("S3 storage connected")
			return st
		}
		lastErr = err
		time.Sleep(3 * time.Second)
	}
	log.Printf("S3 storage is unavailable, recordings are disabled: %v", lastErr)
	return nil
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
