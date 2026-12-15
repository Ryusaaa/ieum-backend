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
