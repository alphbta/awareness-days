package internal

import (
	"log"

	"backend/internal/recording"
	"backend/internal/room"
	"backend/internal/room/pgstore"
	"backend/internal/storage"

	"github.com/jackc/pgx/v5/pgxpool"
)

const chatHistoryLimit = 100

type Config struct {
	JWTSecret string
	PublicURL string
	Video     room.VideoProvider
	Store     *storage.Store // S3-хранилище файлов встреч; nil, если не настроено
}

type API struct {
	db       *pgxpool.Pool
	cfg      Config
	rooms    *room.Manager
	recorder *recording.Recorder
}

func NewAPI(db *pgxpool.Pool, cfg Config) *API {
	if cfg.JWTSecret == "" {
		log.Println("WARNING: JWT_SECRET is empty; tokens will be signed with an empty key")
	}
	return &API{
		db:    db,
		cfg:   cfg,
		rooms: room.NewManager(pgstore.New(db), cfg.Video, chatHistoryLimit),
	}
}

func (a *API) SetRecorder(r *recording.Recorder) { a.recorder = r }
