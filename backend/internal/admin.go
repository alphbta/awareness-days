package internal

import (
	"errors"
	"net/http"
	"strings"

	"backend/internal/schemas"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// @Summary Список всех пользователей (для администратора)
// @Description Сначала пользователи без роли, затем остальные от новых к старым.
// @Tags admin
// @Security BearerAuth
// @Produce json
// @Success 200 {array} schemas.AdminUserResponse
// @Failure 401 "unauthorized"
// @Failure 403 "forbidden"
// @Failure 500 "could not load users"
// @Router /api/admin/users [get]
func (a *API) adminListUsers(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Query(r.Context(),
		`SELECT id::text, email, display_name, role, created_at
		 FROM users
		 ORDER BY (role = '') DESC, created_at DESC`)
	if err != nil {
		writeError(w, 500, "could not load users")
		return
	}
	defer rows.Close()

	users := make([]schemas.AdminUserResponse, 0)
	for rows.Next() {
		var u schemas.AdminUserResponse
		if err := rows.Scan(&u.ID, &u.Email, &u.DisplayName, &u.Role, &u.CreatedAt); err != nil {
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

// @Summary Назначить роль пользователю (для администратора)
// @Description Эндпоинт для страницы админа, если она появится. Обновлять роль можно в БД.
// @Description Роль member или organizer. Роль администратора через API не выдаётся и не меняется.
// @Description Новая роль действует сразу: сервер читает роль из БД при каждом запросе.
// @Tags admin
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param id path string true "ID пользователя"
// @Param role body schemas.SetRoleRequest true "Новая роль"
// @Success 200 {object} schemas.AdminUserResponse
// @Failure 400 "invalid json / invalid user id / role must be member or organizer"
// @Failure 401 "unauthorized"
// @Failure 403 "forbidden"
// @Failure 404 "user not found"
// @Failure 500 "could not update role"
// @Router /api/users/{id}/role [patch]
func (a *API) setUserRole(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !uuidRe.MatchString(id) {
		writeError(w, 400, "invalid user id")
		return
	}
	var in schemas.SetRoleRequest
	if decode(r, &in) != nil {
		writeError(w, 400, "invalid json")
		return
	}
	in.Role = strings.ToLower(strings.TrimSpace(in.Role))
	if in.Role != "member" && in.Role != "organizer" {
		writeError(w, 400, "role must be member or organizer")
		return
	}

	var u schemas.AdminUserResponse
	err := a.db.QueryRow(r.Context(),
		`UPDATE users SET role = $2
		 WHERE id = $1 AND role <> 'admin'
		 RETURNING id::text, email, display_name, role, created_at`,
		id, in.Role,
	).Scan(&u.ID, &u.Email, &u.DisplayName, &u.Role, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "user not found")
		return
	}
	if err != nil {
		writeError(w, 500, "could not update role")
		return
	}
	writeJSON(w, 200, u)
}
