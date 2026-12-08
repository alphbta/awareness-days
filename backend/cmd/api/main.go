package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"backend/internal"
	"backend/internal/materials"
	"backend/internal/storage"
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

		RecordingsDir: env("RECORDINGS_DIR", "./recordings"),
	}

	if key, secret, url := os.Getenv("LIVEKIT_API_KEY"), os.Getenv("LIVEKIT_API_SECRET"), os.Getenv("LIVEKIT_URL"); key != "" && secret != "" && url != "" {
		cfg.Video = webrtc.NewLiveKitProvider(key, secret, url)
		cfg.Egress = lksdk.NewEgressClient(url, key, secret)
	}

	storage, err := storage.NewStorageService()
	if err != nil {
		log.Println("create video storage error:", err)
	}
	api := internal.NewAPI(db, cfg, storage)

	worker := &materials.Worker{DB: db, Dir: cfg.RecordingsDir}
	if u := os.Getenv("TRANSCRIBE_URL"); u != "" {
		worker.Transcriber = transcribe.New(u,
			env("TRANSCRIBE_MODEL", "Systran/faster-whisper-small"),
			env("TRANSCRIBE_LANGUAGE", "ru"),
			os.Getenv("TRANSCRIBE_API_KEY"))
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

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
