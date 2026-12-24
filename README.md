# Ieum Backend (`ieum-backend`)

Backend API Go, migrasi PostgreSQL (`goose`), dan orkestrasi layanan untuk **Ieum (`이음`)** — aplikasi pembelajaran bahasa Korea dan persiapan **TOPIK**.

Repositori utama frontend: [`Ryusaaa/ieum`](https://github.com/Ryusaaa/ieum)

---

## Ringkasan Arsitektur

- **HTTP Router:** Go `1.22` dengan `chi/v5` di prefix `/v1` (`cmd/api` & `internal/httpapi`).
- **Database & Migrasi:** PostgreSQL (`pgx/v5`) + migrasi SQL embedded (`migrations/embed.go`) dengan `goose` (`00001`–`00008`) yang berjalan otomatis saat aplikasi menyala:
  - `00001_init_users_profiles.sql` — akun pengguna & profil dasar
  - `00002_profile_stats_language_social.sql` — level, EXP, streak harian, pilihan bahasa (`id`/`en`/`ko`), relasi teman & feed
  - `00003_refresh_tokens.sql` — rotasi refresh token
  - `00004_hangul_vocab_srs.sql` — kosakata & kartu SRS SM-2
  - `00005_learning_path_topik.sql` — jalur belajar & percobaan simulasi TOPIK
  - `00006_seed_learning_content.sql` — seed kosakata & unit awal
  - `00007_tutor_sandbox_and_social.sql` — konfigurasi Sandbox Personalisasi AI Tutor & feed sosial
  - `00008_content_books_and_items.sql` — katalog buku referensi & item pembelajaran terstruktur (`content_books`, `content_items`)
- **Autentikasi:** Password `argon2id`, access token JWT berumur pendek, serta rotasi refresh token (`refresh_tokens`).
- **AI Tutor (`internal/tutor`):** Streaming Server-Sent Events (`/v1/tutor/stream`, termasuk `mode: "translate"`), guardrails topik ketat & stream sanitizer `<think>`, fallback offline `FakeProvider`, integrasi `AgnesProvider` (OpenAI-compatible), serta **Sandbox Personalisasi Tutor**.
- **Real-Time Social WebSocket (`/v1/social/ws`):** Hub WebSocket (`gorilla/websocket`) untuk sinkronisasi instan tambah teman dan feed belajar.
- **CLI Konten (`cmd/import-books` & `cmd/translate-books`):** Impor buku referensi tanpa gambar biner serta terjemahan massal kosakata idempoten ke `meaning_id`.
- **Siap Cloud Deploy:** `Dockerfile` menyertakan `ca-certificates` untuk koneksi TLS ke Neon Postgres & Agnes AI, serta `config.go` mendukung fallback variabel `PORT` dari Koyeb/Render.

---

## Struktur Direktori

```text
ieum-backend/
├── cmd/api/                  # Titik masuk binary server HTTP
├── internal/
│   ├── auth/                 # Argon2id hashing & penerbitan JWT/refresh token
│   ├── config/               # Loader variabel lingkungan (.env / OS env)
│   ├── database/             # Pool koneksi PostgreSQL pgx/v5
│   ├── domain/               # Model domain & struktur respons
│   ├── httpapi/              # Router chi/v5, middleware auth, handler & unit test
│   ├── migrate/              # Runner Goose embedded migrations
│   ├── repository/           # Query PostgreSQL terstruktur
│   ├── service/              # Logika bisnis profil, SRS, TOPIK, sosial
│   └── tutor/                # Provider AI (Agnes/Fake), SSE streaming, sandbox prompt
├── migrations/               # Skema SQL 00001–00007 + embed.go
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
| `POST /v1/auth/login` | Publik | Login & terbitkan JWT + refresh token |
| `POST /v1/auth/refresh` | Publik | Rotasi refresh token |
| `POST /v1/auth/logout` | Publik | Revoke refresh token |
| `GET /v1/vocab` | Publik | Daftar kosakata (`?topik_level=`) |
| `GET /v1/profile` | Bearer | Ambil profil `@username`, target TOPIK, bahasa, & statistik |
| `PATCH /v1/profile` | Bearer | Perbarui nama, target TOPIK, bahasa, & `avatar_config` |
| `POST /v1/vocab` | Bearer | Tambah kosakata buatan pengguna |
| `GET /v1/srs/due` | Bearer | Kartu SRS yang jatuh tempo |
| `POST /v1/srs/sync` | Bearer | Sinkronisasi log review SRS offline secara idempoten |
| `GET /v1/learning-path` | Bearer | Daftar unit kurikulum dan progres pengguna |
| `POST /v1/topik/attempts` | Bearer | Simpan skor simulasi TOPIK |
| `POST /v1/tutor/stream` | Bearer | Streaming balasan AI Tutor via Server-Sent Events (SSE) |
| `GET /v1/tutor/sandbox` | Bearer | Ambil konfigurasi Sandbox Personalisasi AI Tutor |
| `PUT /v1/tutor/sandbox` | Bearer | Simpan konfigurasi Sandbox Personalisasi AI Tutor |
| `POST /v1/tutor/sandbox/preview` | Bearer | Uji coba respons AI Tutor dengan profil sandbox aktif |
| `GET /v1/stats/summary` | Bearer | Ringkasan statistik belajar & skor kesiapan TOPIK |
| `GET /v1/social/friends` | Bearer | Daftar teman pengguna |
| `POST /v1/social/friends` | Bearer | Tambah teman berdasarkan `@username` |
| `GET /v1/social/feeds` | Bearer | Ambil timeline feed progres belajar & cheer |
| `POST /v1/social/feeds` | Bearer | Kirim catatan progres atau `cheer` ke timeline sosial |
| `GET /v1/social/ws` | Bearer / `?token=` | WebSocket real-time untuk event teman & feed |
| `GET /v1/content/books` | Bearer | Daftar katalog buku pembelajaran (`ETag` & rate-limit) |
| `GET /v1/content/books/{slug}` | Bearer | Metadata buku tertentu |
| `GET /v1/content/books/{slug}/items` | Bearer | Halaman item buku (`after`, `limit`, `since_version`) |

---

## Menjalankan Secara Lokal

### 1. Salin & Atur `.env`

```powershell
cp .env.example .env
```

Variabel penting pada `.env`:
- `APP_PORT=8080`
- `DATABASE_URL=postgres://ieum:ieum_dev@localhost:5433/ieum?sslmode=disable` (atau sesuaikan port PostgreSQL lokal)
- `JWT_ACCESS_SECRET` & `JWT_REFRESH_SECRET`
- `AI_PROVIDER=agnes` (atau `fake` untuk mode mock offline) dengan `AI_BASE_URL`, `AI_MODEL`, dan `AI_API_KEY`

### 2. Mode Manual (Host Go + PostgreSQL Lokal)

Pastikan service PostgreSQL berjalan dan database target siap, lalu jalankan:

```powershell
go run ./cmd/api
```

### 3. Mode Docker Compose (PostgreSQL di port `5433` + API `8080`)

```powershell
docker compose up -d --build
```

---

## Pengujian & Verifikasi CI

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/check.ps1
```

Skrip lokal menjalankan `gofmt -l .`, `go vet ./...`, `golangci-lint run` (jika tersedia), dan `go test (-race) ./...`. Pipeline GitHub Actions di [`.github/workflows/ci.yml`](.github/workflows/ci.yml) menjalankan pengecekan yang sama bersama service `postgres:16-alpine` pada setiap push dan pull request ke `main`.

---

## Lisensi & Hak Cipta

Hak Cipta © 2026 **Ryusaaa**.  
Dirilis di bawah lisensi **MIT** — lihat berkas [`LICENSE`](LICENSE) untuk ketentuan lengkap.
