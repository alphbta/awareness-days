package internal

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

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

	egressID, err := rm.StartRecording(r.Context(), rm.VideoRoomName())
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]string{"egressId": egressID})
}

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

	if err := rm.StopRecording(r.Context()); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
