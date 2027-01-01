# Ieum Backend (`ieum-backend`)

Backend API Go, migrasi PostgreSQL (`goose`), dan orkestrasi layanan real-time untuk **Ieum (`이음`)** — aplikasi pembelajaran bahasa Korea dan persiapan **TOPIK**.

Repositori utama frontend: [`Ryusaaa/ieum`](https://github.com/Ryusaaa/ieum) (`v0.4.2`)

![Ieum v0.4.2 App Preview](https://raw.githubusercontent.com/Ryusaaa/ieum/main/docs/images/ieum_app_preview_v042.jpg)

---

## Ringkasan Arsitektur & Progres (`v0.4.2`)

- **HTTP Router:** Go `1.22+` dengan `chi/v5` di prefix `/v1` (`cmd/api` & `internal/httpapi`).
- **Database & Migrasi (`goose` `00001`–`00011`):** PostgreSQL (`pgx/v5`) dengan migrasi SQL embedded (`migrations/embed.go`) yang berjalan otomatis saat aplikasi menyala:
  - `00001_init_users_profiles.sql` — akun pengguna & profil dasar
  - `00002_profile_stats_language_social.sql` — level, EXP, streak harian, bahasa (`id`/`en`/`ko`), relasi teman & feed
  - `00003_refresh_tokens.sql` — rotasi refresh token
  - `00004_hangul_vocab_srs.sql` — kosakata & kartu SRS SM-2
  - `00005_learning_path_topik.sql` — jalur belajar & percobaan simulasi TOPIK
  - `00006_seed_learning_content.sql` — seed kosakata & unit awal
  - `00007_tutor_sandbox_and_social.sql` — Sandbox Personalisasi AI Tutor & feed sosial
  - `00008_content_books_and_items.sql` — katalog buku referensi & item pembelajaran terstruktur (`content_books`, `content_items`)
  - `00009_content_ownership_and_import_jobs.sql` — kepemilikan buku (`owner_id`, `rights_basis`), `item_key` idempoten, soft-delete (`deleted_at`), dan tabel `import_jobs`
  - `00010_import_job_drafts.sql` — draf hasil ekstraksi impor dokumen sebelum publikasi
  - `00011_auth_identities.sql` — identitas login eksternal (`auth_identities` untuk **Google Sign-In**, `password_hash` opsional)
- **Autentikasi & Google OAuth:** Password `argon2id`, access token JWT berumur pendek, rotasi refresh token (`refresh_tokens`), serta verifikasi ID Token Google RS256 (`GOOGLE_CLIENT_ID`) melalui `/v1/auth/google` dan penautan akun `/v1/auth/google/link`.
- **AI Tutor v0.4 (`internal/tutor`):**
  - Endpoint `/v1/tutor/turns` (SSE + model-agnostic router), `/v1/tutor/quota` (kuota harian chat & sesi suara), serta `/v1/tutor/voice/sessions` untuk mode suara (`Ngobrol`).
  - Endpoint `/v1/tutor/stream` (termasuk `mode: "translate"`), guardrails topik ketat, stream sanitizer `<think>`, fallback `FakeProvider`, integrasi `AgnesProvider`, dan **Sandbox Personalisasi Tutor**.
- **Pipeline Impor Buku Pribadi (`/v1/content/imports`):** Unggah dokumen pribadi, tinjau/sunting draf item, publikasi ke pustaka privat pengguna, atau batalkan job impor.
- **Real-Time Social WebSocket (`/v1/social/ws`):** Hub WebSocket (`gorilla/websocket`) untuk sinkronisasi instan permintaan teman (`/v1/social/friends/respond`), daftar teman, dan feed belajar.
- **CLI Konten (`cmd/import-books` & `cmd/translate-books`):** Impor buku referensi serta terjemahan massal kosakata idempoten ke `meaning_id`.

---

## Struktur Direktori

```text
ieum-backend/
├── cmd/
│   ├── api/                  # Titik masuk binary server HTTP
│   ├── import-books/         # CLI impor buku pembelajaran
│   └── translate-books/      # CLI terjemahan kosakata massal
├── internal/
│   ├── auth/                 # Argon2id, JWT/refresh token, & Google ID token verifier
│   ├── bookimport/           # Pipeline ekstraksi & draf impor buku
│   ├── config/               # Loader variabel lingkungan (.env / OS env)
│   ├── database/             # Pool koneksi PostgreSQL pgx/v5
│   ├── domain/               # Model domain & struktur respons
│   ├── httpapi/              # Router chi/v5, middleware auth, handler & unit test
│   ├── migrate/              # Runner Goose embedded migrations
│   ├── repository/           # Query PostgreSQL terstruktur + integration test
│   ├── service/              # Logika bisnis profil, SRS, TOPIK, sosial
│   └── tutor/                # Provider AI (Agnes/Fake), SSE turns, quota, voice, sandbox
├── migrations/               # Skema SQL 00001–00011 + embed.go
├── scripts/check.ps1         # Gerbang kualitas lokal (gofmt, go vet, go test)
├── .github/workflows/ci.yml  # CI GitHub Actions (PostgreSQL 16 + go test -race)
├── Dockerfile & docker-compose.yml
└── LICENSE
```

---

## Daftar Endpoint `/v1`

| Method & Path | Auth | Fungsi |
|---|---|---|
| `GET /v1/health` | Publik | Health check server dan koneksi PostgreSQL |
| `POST /v1/auth/register` | Publik | Registrasi akun + inisialisasi profil, stats, & sandbox |
| `POST /v1/auth/login` | Publik | Login email/password & terbitkan JWT + refresh token |
| `POST /v1/auth/google` | Publik | Masuk/daftar menggunakan Google ID Token (`409 link_required` jika email sudah terdaftar) |
| `POST /v1/auth/google/link` | Publik | Menautkan akun Google ke akun password yang sudah ada |
| `POST /v1/auth/refresh` | Publik | Rotasi refresh token |
| `POST /v1/auth/logout` | Publik | Revoke refresh token |
| `GET /v1/vocab` | Publik | Daftar kosakata (`?topik_level=`) |
| `GET /v1/social/ws` | Bearer / `?token=` | WebSocket real-time untuk event teman & feed |
| `GET /v1/profile` | Bearer | Ambil profil `@username`, target TOPIK, bahasa, & statistik |
| `PATCH /v1/profile` | Bearer | Perbarui nama, target TOPIK, bahasa, & `avatar_config` |
| `POST /v1/vocab` | Bearer | Tambah kosakata buatan pengguna |
| `GET /v1/srs/due` | Bearer | Kartu SRS yang jatuh tempo |
| `POST /v1/srs/sync` | Bearer | Sinkronisasi log review SRS offline secara idempoten |
| `GET /v1/learning-path` | Bearer | Daftar unit kurikulum dan progres pengguna |
| `POST /v1/topik/attempts` | Bearer | Simpan skor simulasi TOPIK |
| `POST /v1/tutor/stream` | Bearer | Streaming balasan AI Tutor (SSE) & terjemahan |
| `POST /v1/tutor/turns` | Bearer | Giliran percakapan AI Tutor v0.4 (SSE + kuota) |
| `GET /v1/tutor/quota` | Bearer | Status kuota harian chat & menit suara |
| `POST /v1/tutor/voice/sessions` | Bearer | Mulai sesi suara AI Tutor |
| `POST /v1/tutor/voice/sessions/{id}/events` | Bearer | Catat event sesi suara |
| `DELETE /v1/tutor/voice/sessions/{id}` | Bearer | Tutup sesi suara |
| `GET /v1/tutor/sandbox` | Bearer | Ambil konfigurasi Sandbox Personalisasi AI Tutor |
| `PUT /v1/tutor/sandbox` | Bearer | Simpan konfigurasi Sandbox Personalisasi AI Tutor |
| `POST /v1/tutor/sandbox/preview` | Bearer | Uji coba respons AI Tutor dengan profil sandbox aktif |
| `GET /v1/stats/summary` | Bearer | Ringkasan statistik belajar & skor kesiapan TOPIK |
| `GET /v1/social/friends` | Bearer | Daftar teman & permintaan masuk/keluar |
| `POST /v1/social/friends` | Bearer | Kirim permintaan teman berdasarkan `@username` |
| `POST /v1/social/friends/respond` | Bearer | Terima atau tolak permintaan pertemanan |
| `GET /v1/social/feeds` | Bearer | Ambil timeline feed progres belajar & cheer |
| `POST /v1/social/feeds` | Bearer | Kirim catatan progres atau `cheer` ke timeline sosial |
| `GET /v1/content/books` | Bearer | Daftar katalog buku pembelajaran (`ETag` & rate-limit) |
| `GET /v1/content/books/{slug}` | Bearer | Metadata buku tertentu |
| `GET /v1/content/books/{slug}/items` | Bearer | Halaman item buku (`after`, `limit`, `since_version`) |
| `GET /v1/content/imports` | Bearer | Daftar job impor buku pribadi |
| `POST /v1/content/imports` | Bearer | Buat job impor dokumen pribadi baru |
| `GET /v1/content/imports/{id}` | Bearer | Detail status & progres job impor |
| `GET /v1/content/imports/{id}/review` | Bearer | Daftar item draf hasil ekstraksi untuk ditinjau |
| `PATCH /v1/content/imports/{id}/items/{item_key}` | Bearer | Sunting item draf sebelum publikasi |
| `POST /v1/content/imports/{id}/publish` | Bearer | Publikasikan draf menjadi buku pribadi |
| `DELETE /v1/content/imports/{id}` | Bearer | Batalkan/hapus job impor |

---

## Variabel Lingkungan (`.env` / Railway Production)

```env
APP_ENV=production
APP_PORT=8080
DATABASE_URL=postgres://ieum:ieum_dev@localhost:5433/ieum?sslmode=disable
JWT_ACCESS_SECRET=change_me_access_secret
JWT_REFRESH_SECRET=change_me_refresh_secret
AI_PROVIDER=agnes
AI_BASE_URL=https://apihub.agnes-ai.com/v1
AI_MODEL=agnes-3.0-flash
AI_API_KEY=your_api_key
CONTENT_ALLOWED_USER_IDS=
CONTENT_RATE_LIMIT_PER_MIN=60
GOOGLE_CLIENT_ID=your_web_client_id.apps.googleusercontent.com
```

---

## Menjalankan Secara Lokal & Pengujian CI

- **Mode Manual:** `go run ./cmd/api` (pastikan PostgreSQL berjalan dan `.env` terisi).
- **Mode Docker Compose:** `docker compose up -d --build` (PostgreSQL di port `5433` + API `8080`).
- **Gerbang Kualitas Lokal:**
  ```powershell
  powershell -NoProfile -ExecutionPolicy Bypass -File scripts/check.ps1
  ```
- **CI GitHub Actions:** [`.github/workflows/ci.yml`](.github/workflows/ci.yml) menjalankan `gofmt`, `go vet`, dan `go test -race ./...` dengan `postgres:16-alpine` pada setiap push dan pull request ke `main` (lulus 100%).

---

## Lisensi & Hak Cipta

Hak Cipta © 2026 **Ryusaaa**.  
Dirilis di bawah lisensi **MIT** — lihat berkas [`LICENSE`](LICENSE) untuk ketentuan lengkap.