ALTER TABLE chat_messages ALTER COLUMN author_id DROP NOT NULL;
ALTER TABLE chat_messages ADD COLUMN IF NOT EXISTS guest_id   TEXT NOT NULL DEFAULT '';
ALTER TABLE chat_messages ADD COLUMN IF NOT EXISTS guest_name TEXT NOT NULL DEFAULT '';

ALTER TABLE chat_messages DROP CONSTRAINT IF EXISTS chat_messages_author_check;
ALTER TABLE chat_messages ADD CONSTRAINT chat_messages_author_check
  CHECK (author_id IS NOT NULL OR (guest_id <> '' AND guest_name <> ''));
