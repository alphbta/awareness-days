package internal

import (
	"backend/internal/schemas"
	"net/http"
)

// @Summary Список ведущих
// @Description Отсортирован по алфавиту.
// @Tags users
// @Security BearerAuth
// @Produce json
// @Success 200 {array} schemas.UserResponse
// @Failure 401 "unauthorized"
// @Failure 500 "could not load meetings"
// @Router /api/users [get]
func (a *API) listUsers(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Query(r.Context(),
		`SELECT id::text, display_name 
		FROM users 
		WHERE role='organizer'
		ORDER BY display_name ASC`,
	)
	if err != nil {
		writeError(w, 500, "could not load users")
		return
	}
	defer rows.Close()

	users := make([]schemas.UserResponse, 0)
	for rows.Next() {
		var u schemas.UserResponse
		if err := rows.Scan(&u.ID, &u.DisplayName); err != nil {
			writeError(w, 500, "could not load users")
			return
		}
		users = append(users, u)
	}
	if rows.Err() != nil {
		writeError(w, 500, "could not load users")
		return
	}
	writeJSON(w, 200, users)
}
