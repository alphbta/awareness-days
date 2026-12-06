-- Материалы встречи: запись, расшифровка и протокол (по одной строке на встречу).
-- status: pending - ждёт расшифровки, processing - в работе, done - готово, failed - ошибка (см. error).
CREATE TABLE IF NOT EXISTS meeting_materials (
  meeting_id UUID PRIMARY KEY REFERENCES meetings(id) ON DELETE CASCADE,
  recording_file TEXT NOT NULL DEFAULT '',
  transcript TEXT NOT NULL DEFAULT '',
  protocol TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'processing', 'done', 'failed')),
  error TEXT NOT NULL DEFAULT '',
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS meeting_materials_status_idx ON meeting_materials (status, updated_at);
