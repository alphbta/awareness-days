package internal

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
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

// @Summary Видеозапись встречи
// @Description Отдаёт файл записи с поддержкой Range (перемотка в плеере). JWT можно передать в query: `?token=<jwt>`.
// @Tags meetings
// @Security BearerAuth
// @Param token path string true "Токен из ссылки на встречу"
// @Success 200 {file} binary
// @Success 206 {file} binary
// @Failure 401 "unauthorized"
// @Failure 403 "role is not assigned yet"
// @Failure 404 "recording not found"
// @Failure 500 "could not load recording"
// @Router /api/meetings/{token}/recording [get]
func (a *API) meetingRecording(w http.ResponseWriter, r *http.Request) {
	var file string
	err := a.db.QueryRow(r.Context(),
		`SELECT mm.recording_file
		 FROM meetings m JOIN meeting_materials mm ON mm.meeting_id = m.id
		 WHERE m.link_token = $1 AND mm.recording_file <> ''`, chi.URLParam(r, "token"),
	).Scan(&file)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "recording not found")
		return
	}
	if err != nil {
		writeError(w, 500, "could not load recording")
		return
	}

	name := filepath.Base(file)
	f, err := os.Open(filepath.Join(a.cfg.RecordingsDir, name))
	if err != nil {
		writeError(w, 404, "recording not found")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		writeError(w, 404, "recording not found")
		return
	}
	http.ServeContent(w, r, name, st.ModTime(), f)
}
