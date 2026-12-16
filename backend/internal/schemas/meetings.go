package schemas

import "time"

type CreateMeetingRequest struct {
	Title       string    `json:"title" example:"День информирования: кибербезопасность"`
	Description string    `json:"description" example:"Разбираем основные угрозы и способы защиты"`
	StartsAt    time.Time `json:"startsAt" example:"2026-12-01T10:00:00+05:00"`
	HostID      string    `json:"hostId" example:"3f1c0c3e-6a3b-4c53-9d63-3a0f8d3c3a11"`
}

type MeetingMaterialsResponse struct {
	Title         string `json:"title"`
	Description   string `json:"description"`
	RecordingURL  string `json:"recordingUrl"`
	TranscriptURL string `json:"transcriptUrl"`
	ProtocolURL   string `json:"protocolUrl"`
	Transcript    string `json:"transcript"`
	Protocol      string `json:"protocol"`
	Status        string `json:"status" enums:"none,pending,processing,done,failed"`
}

type ScreenShareUser struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
}

type ScreenShareResponse struct {
	CanShare bool              `json:"canShare"`
	Allowed  []ScreenShareUser `json:"allowed"`
}

type VideoTokenResponse struct {
	Token          string `json:"token"`
	ServerURL      string `json:"serverURL"`
	RoomName       string `json:"roomName"`
	CanShareScreen bool   `json:"canShareScreen"`
}

type Recording struct {
	ID        string    `json:"id"`
	Link      string    `json:"link"`
	StartedAt time.Time `json:"startedAt"`
	EndedAt   time.Time `json:"endedAt"`
}
