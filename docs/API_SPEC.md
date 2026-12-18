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

## Content Books & Paginated Items (Bearer JWT)

Seluruh endpoint di bawah `/v1/content` wajib menggunakan `Authorization: Bearer <access_token>` dan dibatasi per `user_id` melalui rate limiter (`CONTENT_RATE_LIMIT_PER_MIN`, default `60` permintaan/menit).

### Aturan Akses & Visibility
- Setiap buku memiliki `visibility`: `"private"` (default impor) atau `"public"`.
- Daftar UUID pengguna pemilik yang boleh mengakses buku `private` dikonfigurasi lewat env `CONTENT_ALLOWED_USER_IDS` (format CSV UUID). Bila kosong, tidak ada akun yang dapat mengakses buku `private`.
- Item berstatus `needs_review` disimpan di database untuk audit tetapi **tidak pernah** dikirim melalui endpoint API (hanya `status = 'ok'`).
- Urutan evaluasi keamanan ketat:
  1. `401 Unauthorized` — tanpa/invalid/expired JWT.
  2. `429 Too Many Requests` — melebihi batas `CONTENT_RATE_LIMIT_PER_MIN` (menyertakan header `Retry-After: 1`).
  3. `404 Not Found` (slug tidak ditemukan) atau `403 Forbidden` (akun biasa mengakses buku `private`). Pengecekan ini **selalu dievaluasi sebelum `If-None-Match`** agar tidak membocorkan keberadaan/versi buku `private` lewat `304`.
  4. `304 Not Modified` — bila `If-None-Match` cocok dengan `ETag` respons.
  5. `200 OK` — menyertakan `ETag`, `Cache-Control: private, no-cache`, `Vary: Accept-Encoding, Authorization`, serta `Content-Encoding: gzip` bila klien mengirim `Accept-Encoding: gzip`.

### Endpoints
- `GET /v1/content/books`
  - Akun biasa hanya menerima buku `visibility = "public"`; akun pada `CONTENT_ALLOWED_USER_IDS` menerima buku `public` + `private` terurut `slug ASC`.
  - Mendukung `ETag` + `If-None-Match` (`304`) dan `Accept-Encoding: gzip`.
  - `200`: `{"books":[ContentBook, ...]}`
- `GET /v1/content/books/{slug}`
  - Mengembalikan metadata satu buku (`ContentBook`).
  - Mendukung `ETag` + `If-None-Match` (`304`) dan `Accept-Encoding: gzip`.
  - `403` bila buku `private` dan pengguna bukan anggota `CONTENT_ALLOWED_USER_IDS`; `404` bila `slug` tidak ditemukan.
- `GET /v1/content/books/{slug}/items?after=0&limit=50&since_version=0&type=&chapter=`
  - Query params:
    - `after` (integer `>= 0`, default `0`): kursor posisi terakhir (`position > after`).
    - `limit` (integer, default `50`, di-clamp ke `1..200`).
    - `since_version` (integer `>= 0`, default `0`): bila `> 0`, hanya mengembalikan item dengan `version > since_version`.
    - `type` (opsional): filter tipe item (`kartu_kosakata`, `soal_pilihan`, `soal_tata_bahasa`, `teks_bacaan`).
    - `chapter` (opsional): filter bab.
  - Mendukung `ETag` + `If-None-Match` (`304` tanpa perlu memuat baris item) dan `Accept-Encoding: gzip`.
  - `200`:
    ```json
    {
      "book_slug": "vocab_1500_intermediate",
      "book_version": 1,
      "items": [
        {
          "id": "uuid",
          "book_id": "uuid",
          "chapter": "1과",
          "position": 1,
          "type": "kartu_kosakata",
          "payload": {"hangul": "가계부", "meaning_en": "household ledger"},
          "content_hash": "64-hex-sha256",
          "status": "ok",
          "version": 1
        }
      ],
      "next_after": 1,
      "has_more": false
    }
    ```
  - Kode status: `200`, `304`, `400`, `401`, `403`, `404`, `429`.
