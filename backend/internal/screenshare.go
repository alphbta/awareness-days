package internal

import (
	"errors"
	"net/http"

	"backend/internal/schemas"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

func canShareScreen(userID, hostID string) bool { return userID == hostID }

// @Summary Кто может показывать экран на встрече
// @Description Сейчас право есть только у ведущего встречи. `canShare` - относится к текущему пользователю,
// @Description `allowed` все, кому разрешено (чтобы фронт показал кнопку демонстрации только им).
// @Tags meetings
// @Security BearerAuth
// @Produce json
// @Param token path string true "Токен из ссылки на встречу"
// @Success 200 {object} schemas.ScreenShareResponse
// @Failure 401 "unauthorized"
// @Failure 403 "role is not assigned yet"
// @Failure 404 "meeting not found"
// @Failure 500 "could not load meeting"
// @Router /api/meetings/{token}/screen-share [get]
func (a *API) meetingScreenShare(w http.ResponseWriter, r *http.Request) {
	host, err := a.meetingHost(r)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "meeting not found")
		return
	}
	if err != nil {
		writeError(w, 500, "could not load meeting")
		return
	}
	writeJSON(w, 200, schemas.ScreenShareResponse{
		CanShare: canShareScreen(currentUser(r).UserID, host.ID),
		Allowed:  []schemas.ScreenShareUser{{ID: host.ID, DisplayName: host.DisplayName}},
	})
}

// @Summary Токен для видеозвонка (LiveKit)
// @Description Камеру и микрофон может публиковать любой участник, экран (`screen_share`) - только тот,
// @Description кому это разрешено (см. /screen-share): остальным LiveKit откажет в публикации экрана.
// @Tags meetings
// @Security BearerAuth
// @Produce json
// @Param token path string true "Токен из ссылки на встречу"
// @Success 200 {object} schemas.VideoTokenResponse
// @Failure 401 "unauthorized"
// @Failure 403 "role is not assigned yet"
// @Failure 404 "meeting not found"
// @Failure 500 "could not issue video token"
// @Failure 503 "video is not configured"
// @Router /api/meetings/{token}/video-token [get]
func (a *API) meetingVideoToken(w http.ResponseWriter, r *http.Request) {
	if a.cfg.Video == nil {
		writeError(w, 503, "video is not configured")
		return
	}
	var meetingID string
	var hostID string
	err := a.db.QueryRow(r.Context(),
		`SELECT id::text, host_id::text FROM meetings WHERE link_token=$1`, chi.URLParam(r, "token"),
	).Scan(&meetingID, &hostID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "meeting not found")
		return
	}
	if err != nil {
		writeError(w, 500, "could not load meeting")
		return
	}

	c := currentUser(r)
	uid, name := c.UserID, c.Name
	if !c.Guest {
		if err := a.db.QueryRow(r.Context(), `SELECT display_name FROM users WHERE id=$1`, uid).Scan(&name); err != nil {
			writeError(w, 401, "user not found")
			return
		}
	}

	share := !c.Guest && canShareScreen(uid, hostID)
	roomName := "meeting-" + meetingID
	token, serverURL, err := a.cfg.Video.Token(roomName, uid, name, share)
	if err != nil {
		writeError(w, 500, "could not issue video token")
		return
	}
	writeJSON(w, 200, schemas.VideoTokenResponse{
		Token: token, ServerURL: serverURL, RoomName: roomName, CanShareScreen: share,
	})
}

func (a *API) meetingHost(r *http.Request) (MeetingHost, error) {
	var h MeetingHost
	err := a.db.QueryRow(r.Context(),
		`SELECT u.id::text, u.display_name
		 FROM meetings m JOIN users u ON u.id = m.host_id
		 WHERE m.link_token = $1`, chi.URLParam(r, "token"),
	).Scan(&h.ID, &h.DisplayName)
	return h, err
}
