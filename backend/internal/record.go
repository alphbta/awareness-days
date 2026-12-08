package internal

import (
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"
)

// @Summary Начать запись встречи
// @Description Запускает запись (Egress) для указанной встречи. Доступно только хосту встречи.
// @Tags meetings
// @Security BearerAuth
// @Param token path string true "Токен из ссылки на встречу"
// @Success 204 "recording started"
// @Failure 401 "unauthorized"
// @Failure 403 "only host can record"
// @Failure 404 "meeting not found"
// @Failure 409 "room is not active"
// @Failure 500 "could not start recording"
// @Router /api/meetings/{token}/record [post]
func (a *API) meetingRecordStart(w http.ResponseWriter, r *http.Request) {
	claims := currentUser(r)

	var meetingID, hostID string
	if err := a.db.QueryRow(r.Context(),
		`SELECT id::text, host_id::text FROM meetings WHERE link_token=$1`,
		chi.URLParam(r, "token"),
	).Scan(&meetingID, &hostID); err != nil {
		writeError(w, 404, "meeting not found")
		return
	}
	if claims.UserID != hostID {
		writeError(w, 403, "only host can record")
		return
	}

	rm, ok := a.rooms.Get(meetingID)
	if !ok {
		writeError(w, 409, "room is not active")
		return
	}

	err := rm.StartRecording(r.Context(), rm.VideoRoomName())
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// @Summary Остановить запись встречи
// @Description Останавливает активную запись, дожидается завершения Egress и сохраняет информацию о записи в БД. Доступно только хосту встречи.
// @Tags meetings
// @Security BearerAuth
// @Param token path string true "Токен из ссылки на встречу"
// @Success 204 "recording stopped and saved"
// @Failure 401 "unauthorized"
// @Failure 403 "only host can record"
// @Failure 404 "meeting not found"
// @Failure 409 "room is not active"
// @Failure 500 "could not stop recording"
// @Router /api/meetings/{token}/record [delete]
func (a *API) meetingRecordStop(w http.ResponseWriter, r *http.Request) {
	claims := currentUser(r)

	var meetingID, hostID string
	if err := a.db.QueryRow(r.Context(),
		`SELECT id::text, host_id::text FROM meetings WHERE link_token=$1`,
		chi.URLParam(r, "token"),
	).Scan(&meetingID, &hostID); err != nil {
		writeError(w, 404, "meeting not found")
		return
	}
	if claims.UserID != hostID {
		writeError(w, 403, "only host can record")
		return
	}

	rm, ok := a.rooms.Get(meetingID)
	if !ok {
		writeError(w, 409, "room is not active")
		return
	}
	recordData, err := rm.StopRecording(r.Context())
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	_, err = a.db.Exec(r.Context(),
		`INSERT INTO meeting_recordings (meeting_id, link, started_at, ended_at) VALUES ($1, $2, $3, $4)`,
		meetingID, recordData.Link, recordData.StartedAt, recordData.EndedAt)
	if err != nil {
		writeError(w, 500, fmt.Sprintf("failed to save recording: %v", err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
