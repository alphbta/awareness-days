package schemas

import "time"

type UserResponse struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
}

type AdminUserResponse struct {
	ID          string    `json:"id"`
	Email       string    `json:"email"`
	DisplayName string    `json:"displayName"`
	Role        string    `json:"role"`
	CreatedAt   time.Time `json:"createdAt"`
}

type SetRoleRequest struct {
	Role string `json:"role" example:"organizer"`
}
