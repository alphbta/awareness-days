package internal

import (
	"errors"
	"net/http"
	"strings"

	"backend/internal/schemas"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

func (a *API) recordingURL(token string) string {
	return strings.TrimRight(a.cfg.PublicURL, "/") + "/api/meetings/" + token + "/recording"
}

// @Summary Материалы встречи: запись, расшифровка и протокол
// @Description Возвращает название и описание встречи, ссылку на видеозапись, расшифровку и протокол.
// @Description `status`: none: записи ещё нет, pending: запись есть, ждёт расшифровки (или расшифровка не настроена),
// @Description processing: идёт расшифровка, done: всё готово, failed: расшифровка не удалась.
// @Description Расшифровка и протокол с пустыми строками, пока status не done. Протокол в формате Markdown.
// @Description Ссылка `recordingUrl` защищена: для тега <video> передавайте JWT в query, `?token=<jwt>`.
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
	token := chi.URLParam(r, "token")

	var res schemas.MeetingMaterialsResponse
	var file string
	err := a.db.QueryRow(r.Context(),
		`SELECT m.title, m.description,
		        COALESCE(mm.recording_file, ''), COALESCE(mm.transcript, ''),
		        COALESCE(mm.protocol, ''), COALESCE(mm.status, 'none')
		 FROM meetings m
		 LEFT JOIN meeting_materials mm ON mm.meeting_id = m.id
		 WHERE m.link_token = $1`, token,
	).Scan(&res.Title, &res.Description, &file, &res.Transcript, &res.Protocol, &res.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "meeting not found")
		return
	}
	if err != nil {
		writeError(w, 500, "could not load materials")
		return
	}
	if file != "" {
		res.RecordingURL = a.recordingURL(token)
	}
	writeJSON(w, 200, res)
}

// @Summary Список записей встречи
// @Description Возвращает массив записей для встречи. JWT можно передать в query: `?token=<jwt>`.
// @Tags meetings
// @Security BearerAuth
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
		`SELECT id::text, link, started_at, ended_at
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
		if err := rows.Scan(&rec.ID, &rec.Link, &rec.StartedAt, &rec.EndedAt); err != nil {
			writeError(w, 500, "could not load recordings")
			return
		}
		recordings = append(recordings, rec)
	}
	if rows.Err() != nil {
		writeError(w, 500, "could not load recordings")
		return
	}

	writeJSON(w, 200, recordings)
}
