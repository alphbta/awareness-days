-- Запись встречи: ссылка на запись, время начала и конца
CREATE TABLE meeting_recordings (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    meeting_id   UUID NOT NULL REFERENCES meetings(id) ON DELETE CASCADE,
    link  TEXT NOT NULL,  
    started_at   TIMESTAMPTZ NOT NULL,
    ended_at     TIMESTAMPTZ NOT NULL
);

CREATE INDEX idx_recordings_meeting ON meeting_recordings(meeting_id);