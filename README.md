# Цифровые дни информирования

Проект состоит из Go API, PostgreSQL и React frontend.

## Запуск

### 1. Запустить инфраструктуру (БД, LiveKit, MinIO)

Скопируйте `backend/.env.example` в `backend/.env`, задайте пароль MinIO и из корня проекта выполните:

```bash
docker compose --env-file backend/.env up -d
```

`--env-file` нужен, потому что compose подставляет `MINIO_ROOT_USER/PASSWORD` из `backend/.env`, а не из корня

### 2. Запустить backend

```bash
cd backend
go run ./cmd/api
```

Backend по умолчанию слушает `http://localhost:8080`.

При необходимости создайте `backend/.env`:

```env
DATABASE_URL=postgres://app:app@localhost:5432/awareness_days?sslmode=disable
JWT_SECRET=replace-this-secret
API_ADDR=:8080
WEB_ORIGIN=http://localhost:5173
TRANSCRIBE_URL=http://localhost:8000
```

Полный список переменных (S3, Whisper, Ollama) - в `backend/.env.example`.

### 3. Запустить frontend

В отдельном терминале:

```bash
cd frontend
npm install
npm run dev
```

Откройте `http://localhost:5173`.

Vite проксирует `/api` и `/healthz` на `http://localhost:8080`.
Если backend находится на другом адресе, создайте `frontend/.env` на основе `.env.example` и укажите `VITE_API_URL`.

## Что реализовано

- Вход по электронной почте и паролю.
- Регистрация с именем, электронной почтой и паролем.
- Проверка введённых данных на клиенте.
- Отображение ошибок backend.
- Показ/скрытие пароля.
- Сохранение JWT и восстановление сессии через `GET /api/me`.
- Выход из аккаунта.
- Адаптивная вёрстка для компьютеров, планшетов и телефонов.

## API, с которым работает frontend

- `POST /api/auth/login` — `{ "email": "...", "password": "..." }`
- `POST /api/auth/register` — `{ "email": "...", "password": "...", "displayName": "..." }`
- `GET /api/me` — заголовок `Authorization: Bearer <token>`

Для регистрации backend требует пароль длиной не менее 10 символов.

## Проверка активности участников (WebSocket)

Ведущий конкретной встречи (тот, кого выбрали при создании) отправляет в комнату `{"type":"presence_check","timeoutSec":30}` (`timeoutSec` 5–300, по умолчанию 30). Всем в комнате приходит `{"type":"presence_check","checkId":"...","timeoutSec":30,"expiresAt":"..."}`: участникам нужно показать кнопку, по нажатию отправить `{"type":"presence_confirm","checkId":"..."}`.

Не подтвердившие за отведённое время отключаются от встречи: соединение закрывается с кодом `4001` и причиной `inactive`. Ведущий не проверяется. Подтверждение с любой вкладки пользователя засчитывается для всех его вкладок. Ошибки (`only the meeting host can start…`, `a presence check is already running`) приходят событием `{"type":"error"}`.

## Список подключённых и демонстрация экрана

**Список подключённых** приходит по WebSocket событием `{"type":"participants","participants":[{"id","displayName","role","isHost","canShareScreen"}]}`: всем в комнате при каждом входе и выходе, в том числе самому вошедшему. Ведущий идёт первым, остальные по имени, несколько вкладок одного аккаунта дают одну запись. Список хранится в памяти комнаты (`Presence`), в БД его нет.

**Кто может показывать экран.** Правило: только ведущий встречи (тот, кого выбрали при создании). `GET /api/meetings/{token}/screen-share` возвращает `{ "canShare": true|false, "allowed": [{ "id", "displayName" }] }`: `canShare` для текущего пользователя, `allowed` для всех, кому разрешено. Кнопку «Показать экран» нужно показывать только при `canShare: true` (то же значение лежит в `canShareScreen` каждого участника списка).

**Токен видеозвонка.** `GET /api/meetings/{token}/video-token` возвращает `{ token, serverURL, roomName, canShareScreen }` для LiveKit (нужны `LIVEKIT_API_KEY`, `LIVEKIT_API_SECRET`, `LIVEKIT_URL`, иначе 503). Камеру и микрофон публикует любой участник, публикацию экрана LiveKit разрешает только тому, кому это разрешено по правилу выше, так что обойти ограничение на клиенте нельзя.

## Запись, расшифровка и протокол: всё хранится в S3

Файлы встреч **не лежат в папке бэкенда**, а хранятся в S3 (MinIO) в трёх приватных бакетах:

| Бакет (env) | По умолчанию | Что лежит | Формат |
|---|---|---|---|
| `MINIO_BUCKET` | `recordings` | запись встречи | `<id встречи>/<дата_время>.mp4` |
| `MINIO_BUCKET_TRANSCRIPTS` | `transcripts` | расшифровка | `<id встречи>/<дата_время>.txt` |
| `MINIO_BUCKET_PROTOCOLS` | `protocols` | протокол | `<id встречи>/<дата_время>.md` |

В таблицах БД (`meeting_recordings.object_key`, `meeting_materials.recording_key / transcript_key / protocol_key`) лежат только **ключи объектов**. Бакеты создаются бэкендом при старте и всегда приватные (публичный доступ, если он был выдан раньше, снимается). Наружу API отдаёт **временные ссылки (presigned, ~1 час)**, подписанные для `MINIO_PUBLIC_ENDPOINT`: этот адрес должен открываться из браузера.

### Поток

1. Ведущий: `POST /api/meetings/{token}/record` - бэкенд запускает LiveKit Egress, который сам пишет mp4 в бакет записей (S3-доступ egress получает из `LIVEKIT_MINIO_ENDPOINT`, внутри docker-сети это `http://minio:9000`).
2. Ведущий: `DELETE /api/meetings/{token}/record` - отвечает `202` сразу. Фоновый наблюдатель ждёт, пока egress дозагрузит файл, затем сохраняет запись в `meeting_recordings` и ставит материалы в статус `pending`. Если запись не остановили вручную, она завершится вместе с комнатой, и то же произойдёт автоматически.
3. Воркер (`internal/materials`) берёт `pending`, **стримит запись из S3 в Whisper** (без временных файлов на диске), кладёт расшифровку `.txt` в бакет транскриптов.
4. Протокол: сначала пробуется локальная LLM через Ollama (конспект + решения), при любой ошибке или если `LLM_URL` не задан - запасной разбор по правилам (`protocol.RuleBased`). Результат `.md` кладётся в бакет протоколов. В футере протокола указано, чем он сделан.

`GET /api/meetings/{token}/materials` возвращает:

```json
{
  "title": "...", "description": "...",
  "recordingUrl": "http://localhost:9000/recordings/<id>/<ts>.mp4?X-Amz-...",
  "transcriptUrl": "http://localhost:9000/transcripts/<id>/<ts>.txt?X-Amz-...",
  "protocolUrl": "http://localhost:9000/protocols/<id>/<ts>.md?X-Amz-...",
  "transcript": "текст (то же, что в .txt)", "protocol": "# Протокол ... (Markdown)",
  "status": "none | pending | processing | done | failed"
}
```

Ссылки пустые, пока файла нет. Они протухают через час, при открытии страницы запрашивайте материалы заново. `GET /api/meetings/{token}/recordings` — список записей встречи (новые первыми) с временными ссылками. Запись и остановка доступны только ведущему встречи (`403` для остальных, `503`, если LiveKit или S3 не настроены).

### Бесплатные модели

**Расшифровка** - Whisper через speaches (локально, бесплатно): `docker compose --env-file backend/.env --profile transcription up -d whisper`, `TRANSCRIBE_URL=http://localhost:8000`. Модель скачивается при первой расшифровке; на CPU это примерно в реальном времени.

**Конспект** - локальная LLM через Ollama:

```bash
docker compose --env-file backend/.env --profile llm up -d ollama
docker compose exec ollama ollama pull qwen2.5:7b
# backend/.env: LLM_URL=http://localhost:11434
```

`LLM_MODEL` (по умолчанию `qwen2.5:7b`; более лёгкая - `qwen2.5:3b`, точнее - `qwen2.5:14b`) и `LLM_NUM_CTX` (окно контекста, по умолчанию 16384; нужно ~10 ГБ ОЗУ для 7b). Длинные расшифровки режутся на куски и сворачиваются в два этапа. Качество на русском стоит проверить на ваших встречах. Если Ollama недоступна, протокол строится по правилам, ничего не ломается.

Статус `failed`: причина в `meeting_materials.error`; чтобы повторить: `UPDATE meeting_materials SET status='pending' WHERE meeting_id='...'`.

### Ограничения

- Если у встречи несколько записей, расшифровывается последняя.
- Если бэкенд перезапустить во время записи, файл всё равно окажется в S3, но в БД не зарегистрируется (активные записи хранятся в памяти).
- MinIO Community Edition больше не развивается (репозиторий в архиве, официальные образы не публикуются). В compose используется бесплатный образ Chainguard `cgr.dev/chainguard/minio:latest` (тег только `latest`). Код использует только стандартный S3 API, так что MinIO можно заменить на Garage или SeaweedFS, изменив `MINIO_*` и сервис в compose.

## Генерация API-спецификации

Перейдите в папку `/backend` и выполните команду:
```bash
swag init -g internal/api.go
```