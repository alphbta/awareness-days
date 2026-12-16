package internal

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"backend/internal/recording"

	"github.com/go-chi/chi/v5"
)

func (a *API) hostMeeting(w http.ResponseWriter, r *http.Request) (meetingID string, ok bool) {
	claims := currentUser(r)
	var hostID string
	if err := a.db.QueryRow(r.Context(),
		`SELECT id::text, host_id::text FROM meetings WHERE link_token=$1`,
		chi.URLParam(r, "token"),
	).Scan(&meetingID, &hostID); err != nil {
		writeError(w, 404, "meeting not found")
		return "", false
	}
	if claims == nil || claims.UserID != hostID {
		writeError(w, 403, "only host can record")
		return "", false
	}
	if a.recorder == nil || a.cfg.Store == nil {
		writeError(w, 503, "recording is not configured")
		return "", false
	}
	return meetingID, true
}

// @Summary Начать запись встречи
// @Description Запускает запись комнаты (LiveKit Egress), файл загружается в S3-бакет записей.
// @Description Доступно только ведущему встречи. После остановки запись попадает в список записей,
// @Description а затем автоматически расшифровывается и превращается в протокол.
// @Tags meetings
// @Security BearerAuth
// @Param token path string true "Токен из ссылки на встречу"
// @Success 204 "recording started"
// @Failure 401 "unauthorized"
// @Failure 403 "only host can record"
// @Failure 404 "meeting not found"
// @Failure 409 "recording already started"
// @Failure 500 "could not start recording"
// @Failure 503 "recording is not configured"
// @Router /api/meetings/{token}/record [post]
func (a *API) meetingRecordStart(w http.ResponseWriter, r *http.Request) {
	meetingID, ok := a.hostMeeting(w, r)
	if !ok {
		return
	}
	_, err := a.recorder.Start(r.Context(), meetingID, "meeting-"+meetingID)
	switch {
	case errors.Is(err, recording.ErrAlreadyRecording):
		writeError(w, 409, "recording already started")
	case err != nil:
		log.Printf("record start %s: %v", meetingID, err)
		writeError(w, 500, "could not start recording")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// @Summary Остановить запись встречи
// @Description Просит остановить запись и сразу отвечает 202. Файл догружается в S3 в фоне:
// @Description когда он готов, запись появляется в `/recordings`, а материалы встречи получают статус `pending`.
// @Description Если ведущий не остановит запись, она завершится вместе с комнатой.
// @Tags meetings
// @Security BearerAuth
// @Param token path string true "Токен из ссылки на встречу"
// @Success 202 "stopping, the file will appear shortly"
// @Failure 401 "unauthorized"
// @Failure 403 "only host can record"
// @Failure 404 "meeting not found"
// @Failure 409 "recording is not active"
// @Failure 500 "could not stop recording"
// @Failure 503 "recording is not configured"
// @Router /api/meetings/{token}/record [delete]
func (a *API) meetingRecordStop(w http.ResponseWriter, r *http.Request) {
	meetingID, ok := a.hostMeeting(w, r)
	if !ok {
		return
	}
	err := a.recorder.Stop(r.Context(), meetingID)
	switch {
	case errors.Is(err, recording.ErrNotRecording):
		writeError(w, 409, "recording is not active")
	case err != nil:
		log.Printf("record stop %s: %v", meetingID, err)
		writeError(w, 500, "could not stop recording")
	default:
		w.WriteHeader(http.StatusAccepted)
	}
}

func (a *API) RecordingFinished(res recording.Result) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	tx, err := a.db.Begin(ctx)
	if err != nil {
		log.Printf("recording finished %s: %v", res.Key, err)
		return
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx,
		`INSERT INTO meeting_recordings (meeting_id, object_key, started_at, ended_at)
		 VALUES ($1, $2, $3, $4)`,
		res.MeetingID, res.Key, res.StartedAt, res.EndedAt); err != nil {
		log.Printf("recording finished %s: save recording: %v", res.Key, err)
		return
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO meeting_materials (meeting_id, recording_key, status)
		 VALUES ($1, $2, 'pending')
		 ON CONFLICT (meeting_id) DO UPDATE
		 SET recording_key=EXCLUDED.recording_key, transcript_key='', protocol_key='',
		     status='pending', error='', updated_at=now()`,
		res.MeetingID, res.Key); err != nil {
		log.Printf("recording finished %s: queue materials: %v", res.Key, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		log.Printf("recording finished %s: commit: %v", res.Key, err)
	}
}
