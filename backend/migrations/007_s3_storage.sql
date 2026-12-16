-- Файлы встреч лежат в S3 (MinIO), в БД остаются только ключи объектов.
-- Cтарые колонки с локальным файлом и текстами удаляются (данные dev-окружения).

ALTER TABLE meeting_recordings ADD COLUMN IF NOT EXISTS object_key TEXT NOT NULL DEFAULT '';
ALTER TABLE meeting_recordings DROP COLUMN IF EXISTS link;

ALTER TABLE meeting_materials ADD COLUMN IF NOT EXISTS recording_key  TEXT NOT NULL DEFAULT '';
ALTER TABLE meeting_materials ADD COLUMN IF NOT EXISTS transcript_key TEXT NOT NULL DEFAULT '';
ALTER TABLE meeting_materials ADD COLUMN IF NOT EXISTS protocol_key   TEXT NOT NULL DEFAULT '';
ALTER TABLE meeting_materials DROP COLUMN IF EXISTS recording_file;
ALTER TABLE meeting_materials DROP COLUMN IF EXISTS transcript;
ALTER TABLE meeting_materials DROP COLUMN IF EXISTS protocol;
