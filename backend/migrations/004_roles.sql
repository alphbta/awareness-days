-- Новые пользователи регистрируются без роли ('') — её назначает администратор.
-- Уже существующие пользователи сохраняют свои роли.
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_role_check;
ALTER TABLE users ALTER COLUMN role SET DEFAULT '';
ALTER TABLE users ADD CONSTRAINT users_role_check CHECK (role IN ('', 'member', 'organizer', 'admin'));
