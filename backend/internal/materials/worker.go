package materials

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"backend/internal/protocol"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Transcriber interface {
	Transcribe(ctx context.Context, path string) (string, error)
}

type Worker struct {
	DB          *pgxpool.Pool
	Dir         string
	Transcriber Transcriber
	Interval    time.Duration
	Settle      time.Duration
	JobTimeout  time.Duration
}

var recordingRe = regexp.MustCompile(
	`(?i)^meeting-([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})(?:[-_.].*)?\.(mp4|mkv|webm|mov|ogg|mp3|m4a|wav)$`)

func (w *Worker) Run(ctx context.Context) {
	if w.Interval <= 0 {
		w.Interval = 30 * time.Second
	}
	if w.Settle <= 0 {
		w.Settle = 2 * time.Minute
	}
	if w.JobTimeout <= 0 {
		w.JobTimeout = 3 * time.Hour
	}
	if w.Transcriber == nil {
		log.Println("materials: TRANSCRIBE_URL is not set, recordings are registered but not transcribed")
	}

	if _, err := w.DB.Exec(ctx,
		`UPDATE meeting_materials SET status='pending', updated_at=now() WHERE status='processing'`); err != nil {
		log.Printf("materials: reset stale jobs: %v", err)
	}

	ticker := time.NewTicker(w.Interval)
	defer ticker.Stop()
	for {
		w.scan(ctx)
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

func pickRecordings(entries []os.DirEntry, now time.Time, settle time.Duration) map[string]string {
	type cand struct {
		name string
		mod  time.Time
	}
	best := map[string]cand{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		m := recordingRe.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		info, err := e.Info()
		if err != nil || now.Sub(info.ModTime()) < settle || info.Size() == 0 {
			continue
		}
		id := strings.ToLower(m[1])
		if c, ok := best[id]; !ok || info.ModTime().After(c.mod) {
			best[id] = cand{e.Name(), info.ModTime()}
		}
	}
	out := make(map[string]string, len(best))
	for id, c := range best {
		out[id] = c.name
	}
	return out
}

func (w *Worker) scan(ctx context.Context) {
	entries, err := os.ReadDir(w.Dir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Printf("materials: read %s: %v", w.Dir, err)
		}
		return
	}
	for id, file := range pickRecordings(entries, time.Now(), w.Settle) {
		if _, err := w.DB.Exec(ctx,
			`INSERT INTO meeting_materials(meeting_id, recording_file)
			 SELECT id, $2 FROM meetings WHERE id = $1
			 ON CONFLICT (meeting_id) DO NOTHING`, id, file); err != nil {
			log.Printf("materials: register %s: %v", file, err)
		}
	}
}

func (w *Worker) processOne(ctx context.Context) bool {
	var id, file string
	err := w.DB.QueryRow(ctx,
		`UPDATE meeting_materials SET status='processing', error='', updated_at=now()
		 WHERE meeting_id = (
		     SELECT meeting_id FROM meeting_materials
		     WHERE status='pending' AND recording_file <> ''
		     ORDER BY updated_at LIMIT 1
		     FOR UPDATE SKIP LOCKED)
		 RETURNING meeting_id::text, recording_file`).Scan(&id, &file)
	if errors.Is(err, pgx.ErrNoRows) {
		return false
	}
	if err != nil {
		log.Printf("materials: take job: %v", err)
		return false
	}

	jobCtx, cancel := context.WithTimeout(ctx, w.JobTimeout)
	defer cancel()

	log.Printf("materials: transcribing %s", file)
	text, err := w.Transcriber.Transcribe(jobCtx, filepath.Join(w.Dir, filepath.Base(file)))
	if err != nil {
		w.finish(ctx, id, "", "", err)
		return ctx.Err() == nil
	}
	in, err := w.protocolInput(jobCtx, id)
	if err != nil {
		w.finish(ctx, id, text, "", err)
		return ctx.Err() == nil
	}
	in.Transcript = text
	w.finish(ctx, id, text, protocol.Build(in), nil)
	log.Printf("materials: done %s", file)
	return true
}

func (w *Worker) finish(ctx context.Context, id, transcript, proto string, jobErr error) {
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
		 SET transcript=$2, protocol=$3, status=$4, error=$5, updated_at=now()
		 WHERE meeting_id=$1`, id, transcript, proto, status, msg); err != nil {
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
		`SELECT u.display_name, c.body
		 FROM chat_messages c JOIN users u ON u.id = c.author_id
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
