# Ieum API Specification (`/v1`)

Status dokumen: In Progress (T1 & T2 endpoints). Sumber kebenaran kontrak berada di `ieum-backend`.

## Health
- `GET /v1/health` → `200 {"status":"ok","database":"connected"}` atau `503 {"status":"degraded","database":"unavailable"}`

## Auth
- `POST /v1/auth/register`
  - Body: `{"email","password","display_name","target_topik_level","preferred_language"}`
  - `201`: `{"tokens":{"access_token","refresh_token"},"profile":{...}}`
- `POST /v1/auth/login`
  - Body: `{"email","password"}` → `200`: `{"tokens":{...},"profile":{...}}`
- `POST /v1/auth/refresh`
  - Body: `{"refresh_token"}` → `200`: `{"access_token","refresh_token"}`
- `POST /v1/auth/logout`
  - Body: `{"refresh_token"}` → `204`

## Profile & Stats (Bearer JWT)
- `GET /v1/profile` → `200`:
  ```json
  {
    "user_id": "uuid",
    "display_name": "Sari",
    "target_topik_level": 2,
    "preferred_language": "id",
    "avatar_config": {"base": "default", "preset": "preset_01", "palette": {"background": "#26346E", "accent": "#F7D46E"}},
    "stats": {"level": 1, "exp": 0, "streak_days": 0, "longest_streak_days": 0}
  }
  ```
- `PATCH /v1/profile`
  - Body: `{"display_name","target_topik_level","preferred_language","avatar_config"}`
  - `preferred_language`: `"id"` | `"en"` | `"ko"`
  - `avatar_config.preset`: `"default"` | `"preset_01"` | `"preset_02"` | `"preset_03"`

## Vocabulary & SRS Offline-First
- `GET /v1/vocab?topik_level=1` → `200 {"items":[...]}`
- `POST /v1/vocab` (Bearer JWT) → `201 VocabItem` (membuat kartu SRS awal untuk pengguna)
- `GET /v1/srs/due` (Bearer JWT) → `200 {"cards":[...]}`
- `POST /v1/srs/sync` (Bearer JWT)
  - Body: `{"events":[{"client_event_id","card_id","grade","reviewed_at"}]}`
  - Aturan konflik: tiap review offline membawa `client_event_id` (UUID); `ON CONFLICT (client_event_id) DO NOTHING` memastikan sinkronisasi ulang aman dan idempoten, dengan urutan pemrosesan mengikuti `reviewed_at`.

## AI Tutor Streaming SSE
- `POST /v1/tutor/stream` (Bearer JWT)
  - Body: `{"prompt":"...","language":"id"}`
  - Response: `text/event-stream`, baris `data: {"token":"..."}` diikuti `data: [DONE]`.

## Study Stats & TOPIK Readiness
- `GET /v1/stats/summary` (Bearer JWT) → `200 StudySummary` (`level`, `exp`, `streak_days`, `total_cards`, `due_cards`, `mastered_cards`, `topik_attempts`, `avg_topik_score`, `readiness_percent`)
