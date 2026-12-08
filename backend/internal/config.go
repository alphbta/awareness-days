package internal

import (
	"log"

	"backend/internal/room"
	"backend/internal/room/pgstore"
	"backend/internal/storage"

	"github.com/jackc/pgx/v5/pgxpool"
	lksdk "github.com/livekit/server-sdk-go/v2"
)

const chatHistoryLimit = 100

type Config struct {
	JWTSecret     string
	PublicURL     string
	Video         room.VideoProvider
	RecordingsDir string
	Egress        *lksdk.EgressClient
}

type API struct {
	db      *pgxpool.Pool
	cfg     Config
	rooms   *room.Manager
	storage *storage.StorageService
}

func NewAPI(db *pgxpool.Pool, cfg Config, storage *storage.StorageService) *API {
	if cfg.JWTSecret == "" {
		log.Println("WARNING: JWT_SECRET is empty; tokens will be signed with an empty key")
	}
	return &API{
		db:      db,
		cfg:     cfg,
		rooms:   room.NewManager(pgstore.New(db), cfg.Video, cfg.Egress, chatHistoryLimit),
		storage: storage,
	}
}
