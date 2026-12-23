package internal

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"strings"

	_ "backend/docs"
	"backend/internal/guest"

	"github.com/go-chi/chi/v5"
	httpSwagger "github.com/swaggo/http-swagger"
)

// @title Awareness Days
// @version 1.0
// @description API для управления мероприятием "Дни информирования"
// @host localhost:8080
// @BasePath /
// @schemes http
// @securityDefinitions.apikey BearerAuth
// @in header
// @name Authorization
// @description Формат: Bearer <token>
// @security BearerAuth
func (a *API) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(cors, recoverer)

	r.Get("/health", healthCheck)
	r.Get("/swagger/*", httpSwagger.Handler(
		httpSwagger.URL("/swagger/doc.json")))

	r.Route("/api", func(r chi.Router) {
		r.Post("/auth/register", a.register)
		r.Post("/auth/login", a.login)
		r.Post("/auth/guest", a.guestLogin)

		r.Group(func(r chi.Router) {
			r.Use(a.authMiddleware)
			r.Get("/me", a.me)

			r.Group(func(r chi.Router) {
				r.Use(requireRole("member", "organizer", "admin"))
				r.Get("/meetings/{token}/ws", a.meetingWS)
				r.Get("/meetings/{token}/materials", a.meetingMaterials)
				r.Get("/meetings/{token}/screen-share", a.meetingScreenShare)
				r.Get("/meetings/{token}/video-token", a.meetingVideoToken)
				r.Get("/meetings/{token}/recordings", a.meetingRecordings)
			})

			r.Group(func(r chi.Router) {
				r.Use(requireRegistered, requireRole("member", "organizer", "admin"))
				r.Get("/meetings", a.listMeetings)
				r.Get("/users", a.listUsers)
				r.Post("/meetings", a.createMeeting)

				r.Post("/meetings/{token}/record", a.meetingRecordStart)
				r.Delete("/meetings/{token}/record", a.meetingRecordStop)
			})

			r.Group(func(r chi.Router) {
				r.Use(requireRole("admin"))
				r.Get("/admin/users", a.adminListUsers)
				r.Patch("/users/{id}/role", a.setUserRole)
			})
		})
	})

	return r
}

func cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := os.Getenv("WEB_ORIGIN")
		if origin == "" {
			origin = "http://localhost:5173"
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Vary", "Origin")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				log.Printf("panic: %v", v)
				writeError(w, 500, "internal server error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (a *API) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token == "" {
			token = r.URL.Query().Get("token")
		}
		claims, err := a.parseToken(token)
		if err != nil {
			writeError(w, 401, "unauthorized")
			return
		}

		if claims.Guest {
			if !guest.IsID(claims.UserID) || claims.Name == "" {
				writeError(w, 401, "unauthorized")
				return
			}
			claims.Role = roleMember
		} else if err := a.db.QueryRow(r.Context(), `SELECT role FROM users WHERE id=$1`, claims.UserID).Scan(&claims.Role); err != nil {
			writeError(w, 401, "user not found")
			return
		}
		ctx := context.WithValue(r.Context(), userKey, claims)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func requireRole(roles ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c := currentUser(r)
			for _, role := range roles {
				if c.Role == role {
					next.ServeHTTP(w, r)
					return
				}
			}
			if c.Role == "" {
				writeError(w, 403, "role is not assigned yet")
				return
			}
			writeError(w, 403, "forbidden")
		})
	}
}

func requireRegistered(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c := currentUser(r); c == nil || c.Guest {
			writeError(w, 403, "registration required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func currentUser(r *http.Request) *Claims {
	c, _ := r.Context().Value(userKey).(*Claims)
	return c
}

func decode(r *http.Request, v any) error {
	defer r.Body.Close()
	return json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// @Summary Проверка здоровья сервиса
// @Tags health
// @Success 200 {object} map[string]string "Сервис работает"
// @Router /health [get]
func healthCheck(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, 200, map[string]string{"status": "ok"})
}
