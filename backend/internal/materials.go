package internal

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"backend/internal/schemas"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// linkTTL - срок жизни временных ссылок на файлы в S3.
const linkTTL = time.Hour

// @Summary Материалы встречи: запись, расшифровка и протокол
// @Description Возвращает название и описание встречи, временные ссылки на видеозапись, расшифровку (.txt) и протокол (.md).
// @Description Файлы лежат в S3 (три бакета), ссылки действуют около часа - для скачивания запрашивайте материалы заново.
// @Description `status`: none: записи ещё нет, pending: запись есть, ждёт расшифровки (или расшифровка не настроена),
// @Description processing: идёт расшифровка, done: всё готово, failed: расшифровка не удалась.
// @Description Поля `transcript` и `protocol` содержат тот же текст, что и файлы; пустые, пока status не done.
// @Tags meetings
// @Security BearerAuth
// @Produce json
// @Param token path string true "Токен из ссылки на встречу"
// @Success 200 {object} schemas.MeetingMaterialsResponse
// @Failure 401 "unauthorized"
// @Failure 403 "role is not assigned yet"
// @Failure 404 "meeting not found"
// @Failure 500 "could not load materials"
// @Router /api/meetings/{token}/materials [get]
func (a *API) meetingMaterials(w http.ResponseWriter, r *http.Request) {
	var res schemas.MeetingMaterialsResponse
	var recKey, trKey, prKey string
	err := a.db.QueryRow(r.Context(),
		`SELECT m.title, m.description,
		        COALESCE(mm.recording_key, ''), COALESCE(mm.transcript_key, ''),
		        COALESCE(mm.protocol_key, ''), COALESCE(mm.status, 'none')
		 FROM meetings m
		 LEFT JOIN meeting_materials mm ON mm.meeting_id = m.id
		 WHERE m.link_token = $1`, chi.URLParam(r, "token"),
	).Scan(&res.Title, &res.Description, &recKey, &trKey, &prKey, &res.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "meeting not found")
		return
	}
	if err != nil {
		writeError(w, 500, "could not load materials")
		return
	}

	if st := a.cfg.Store; st != nil {
		ctx := r.Context()
		res.RecordingURL = a.link(recKey, func(k string) (string, error) { return st.RecordingURL(ctx, k, linkTTL) })
		res.TranscriptURL = a.link(trKey, func(k string) (string, error) { return st.TranscriptURL(ctx, k, linkTTL) })
		res.ProtocolURL = a.link(prKey, func(k string) (string, error) { return st.ProtocolURL(ctx, k, linkTTL) })
		if res.Status == "done" {
			res.Transcript = a.text(ctx, trKey, st.GetTranscript)
			res.Protocol = a.text(ctx, prKey, st.GetProtocol)
		}
	}
	writeJSON(w, 200, res)
}

func (a *API) link(key string, sign func(string) (string, error)) string {
	if key == "" {
		return ""
	}
	u, err := sign(key)
	if err != nil {
		log.Printf("presign %s: %v", key, err)
		return ""
	}
	return u
}

func (a *API) text(ctx context.Context, key string, get func(context.Context, string) (string, error)) string {
	if key == "" {
		return ""
	}
	t, err := get(ctx, key)
	if err != nil {
		log.Printf("read %s: %v", key, err)
	}
	return t
}

// @Summary Список записей встречи
// @Description Возвращает массив записей встречи (новые первыми). `link` - временная ссылка на файл в S3 (около часа).
// @Tags meetings
// @Security BearerAuth
// @Produce json
// @Param token path string true "Токен из ссылки на встречу"
// @Success 200 {array} schemas.Recording
// @Failure 401 "unauthorized"
// @Failure 404 "meeting not found"
// @Failure 500 "could not load recordings"
// @Router /api/meetings/{token}/recordings [get]
func (a *API) meetingRecordings(w http.ResponseWriter, r *http.Request) {
	var meetingID string
	err := a.db.QueryRow(r.Context(),
		`SELECT id::text FROM meetings WHERE link_token = $1`,
		chi.URLParam(r, "token"),
	).Scan(&meetingID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "meeting not found")
		return
	}
	if err != nil {
		writeError(w, 500, "could not load meeting")
		return
	}

	rows, err := a.db.Query(r.Context(),
		`SELECT id::text, object_key, started_at, ended_at
		 FROM meeting_recordings
		 WHERE meeting_id = $1
		 ORDER BY started_at DESC`, meetingID)
	if err != nil {
		writeError(w, 500, "could not load recordings")
		return
	}
	defer rows.Close()

	recordings := make([]schemas.Recording, 0)
	for rows.Next() {
		var rec schemas.Recording
		var key string
		if err := rows.Scan(&rec.ID, &key, &rec.StartedAt, &rec.EndedAt); err != nil {
			writeError(w, 500, "could not load recordings")
			return
		}
		if st := a.cfg.Store; st != nil {
			rec.Link = a.link(key, func(k string) (string, error) { return st.RecordingURL(r.Context(), k, linkTTL) })
		}
		recordings = append(recordings, rec)
	}
	if rows.Err() != nil {
		writeError(w, 500, "could not load recordings")
		return
	}
	writeJSON(w, 200, recordings)
}
