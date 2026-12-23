package materials

import (
	"context"
	"errors"
	"log"
	"time"

	"backend/internal/protocol"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Worker struct {
	DB          *pgxpool.Pool
	Files       Files
	Transcriber Transcriber
	Summarizer  Summarizer // может быть nil: тогда только разбор по правилам
	Interval    time.Duration
	JobTimeout  time.Duration
}

func (w *Worker) Run(ctx context.Context) {
	if w.Interval <= 0 {
		w.Interval = 30 * time.Second
	}
	if w.JobTimeout <= 0 {
		w.JobTimeout = 3 * time.Hour
	}
	if w.Files == nil {
		log.Println("materials: S3 storage is not configured, recordings will not be processed")
		return
	}
	if w.Transcriber == nil {
		log.Println("materials: TRANSCRIBE_URL is not set, recordings are saved but not transcribed")
	}
	if w.Summarizer == nil {
		log.Println("materials: LLM_URL is not set, protocol is built by rules only")
	}

	if _, err := w.DB.Exec(ctx,
		`UPDATE meeting_materials SET status='pending', updated_at=now() WHERE status='processing'`); err != nil {
		log.Printf("materials: reset stale jobs: %v", err)
	}

	ticker := time.NewTicker(w.Interval)
	defer ticker.Stop()
	for {
		if w.Transcriber != nil {
			for ctx.Err() == nil && w.processOne(ctx) {
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (w *Worker) processOne(ctx context.Context) bool {
	var id, recKey string
	err := w.DB.QueryRow(ctx,
		`UPDATE meeting_materials SET status='processing', error='', updated_at=now()
		 WHERE meeting_id = (
		     SELECT meeting_id FROM meeting_materials
		     WHERE status='pending' AND recording_key <> ''
		     ORDER BY updated_at LIMIT 1
		     FOR UPDATE SKIP LOCKED)
		 RETURNING meeting_id::text, recording_key`).Scan(&id, &recKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return false
	}
	if err != nil {
		log.Printf("materials: take job: %v", err)
		return false
	}

	jobCtx, cancel := context.WithTimeout(ctx, w.JobTimeout)
	defer cancel()

	log.Printf("materials: processing %s", recKey)
	in, err := w.protocolInput(jobCtx, id)
	if err == nil {
		var out Output
		out, err = Process(jobCtx, w.Files, w.Transcriber, w.Summarizer, recKey, in)
		if err == nil {
			w.finish(ctx, id, out.TranscriptKey, out.ProtocolKey, nil)
			log.Printf("materials: done %s", recKey)
			return true
		}
	}
	w.finish(ctx, id, "", "", err)
	return ctx.Err() == nil
}

func (w *Worker) finish(ctx context.Context, id, transcriptKey, protocolKey string, jobErr error) {
	if ctx.Err() != nil {
		return
	}
	status, msg := "done", ""
	if jobErr != nil {
		status, msg = "failed", jobErr.Error()
		log.Printf("materials: %s failed: %v", id, jobErr)
	}
	saveCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := w.DB.Exec(saveCtx,
		`UPDATE meeting_materials
		 SET transcript_key=$2, protocol_key=$3, status=$4, error=$5, updated_at=now()
		 WHERE meeting_id=$1`, id, transcriptKey, protocolKey, status, msg); err != nil {
		log.Printf("materials: save %s: %v", id, err)
	}
}

func (w *Worker) protocolInput(ctx context.Context, meetingID string) (protocol.Input, error) {
	var in protocol.Input
	err := w.DB.QueryRow(ctx,
		`SELECT m.title, m.description, m.starts_at, u.display_name
		 FROM meetings m JOIN users u ON u.id = m.host_id
		 WHERE m.id = $1`, meetingID).Scan(&in.Title, &in.Description, &in.StartsAt, &in.Host)
	if err != nil {
		return in, err
	}
	rows, err := w.DB.Query(ctx,
		`SELECT COALESCE(u.display_name, c.guest_name), c.body
		 FROM chat_messages c LEFT JOIN users u ON u.id = c.author_id
		 WHERE c.meeting_id = $1 AND c.channel = 'questions'
		 ORDER BY c.id LIMIT 200`, meetingID)
	if err != nil {
		return in, err
	}
	defer rows.Close()
	for rows.Next() {
		var q protocol.Question
		if err := rows.Scan(&q.Author, &q.Text); err != nil {
			return in, err
		}
		in.Questions = append(in.Questions, q)
	}
	return in, rows.Err()
}
