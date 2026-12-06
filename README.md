# Цифровые дни информирования

Проект состоит из Go API, PostgreSQL и React frontend.

## Запуск

### 1. Запустить базу данных

Из корня проекта:

```bash
docker compose up -d
```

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

## Материалы встречи: запись, расшифровка, протокол

`GET /api/meetings/{token}/materials` (нужна назначенная роль) возвращает:

```json
{
  "title": "...", "description": "...",
  "recordingUrl": "http://localhost:5173/api/meetings/<token>/recording",
  "transcript": "полный текст встречи",
  "protocol": "# Протокол встречи ... (Markdown)",
  "status": "none | pending | processing | done | failed"
}
```

`transcript` и `protocol` пустые, пока `status` не `done`; `recordingUrl` пустой, пока записи нет. Сама запись отдаётся через `GET /api/meetings/{token}/recording` (с поддержкой перемотки). Для тега `<video>` JWT передаётся в query: `<video src="{recordingUrl}?token=<jwt>">`.

### Как это работает

1. **Запись.** LiveKit egress пишет файл в `backend/recordings`. Имя файла должно начинаться с `meeting-<id встречи>` (так называется комната LiveKit, `Room.VideoRoomName`), для egress подходит шаблон пути `/out/{room_name}-{time}.mp4`.
2. **Регистрация.** Фоновый обработчик (`internal/materials`) раз в 30 секунд просматривает папку, находит законченные файлы (не менялись 2 минуты) и привязывает их к встречам. После этого `recordingUrl` уже работает.
3. **Расшифровка.** Если задан `TRANSCRIBE_URL`, запись отправляется на локальный Whisper (бесплатный, работает на локальном сервере, данные никуда не уходят).
4. **Протокол.** Строится автоматически из названия, описания, ведущего, расшифровки и вопросов из чата `questions`: краткое содержание (самые «насыщенные» предложения), решения и поручения (поиск формулировок «решили», «необходимо», «до конца…» и т. п.) и список вопросов ведущему. Это разбор по правилам, а не ии, поэтому протокол стоит просмотреть и отредактировать.

### Запуск Whisper

```bash
docker compose --profile transcription up -d whisper
```

В `backend/.env`:

```
TRANSCRIBE_URL=http://localhost:8000
# необязательно:
TRANSCRIBE_MODEL=Systran/faster-whisper-small   # medium точнее, но медленнее; base/tiny быстрее
TRANSCRIBE_LANGUAGE=ru
RECORDINGS_DIR=./recordings
```

Модель скачивается при первой расшифровке. На CPU расшифровка идёт примерно со скоростью реального времени, часовая встреча может обрабатываться десятки минут. Пока идёт расшифровка, `status` = `processing`.

Статус `failed`: причина записана в `meeting_materials.error`; чтобы повторить, выполните `UPDATE meeting_materials SET status='pending' WHERE meeting_id='...'`. Без `TRANSCRIBE_URL` записи только регистрируются и остаются в статусе `pending`. Миграция `backend/migrations/005_meeting_materials.sql` на уже созданной БД применяется вручную.

## Генерация API-спецификации

Перейдите в папку `/backend` и выполните команду:
```bash
swag init -g internal/api.go
```