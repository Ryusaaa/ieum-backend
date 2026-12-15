# Ieum Backend (`ieum-backend`)

Backend API Go, migrasi PostgreSQL (`goose`), dan konfigurasi Docker untuk aplikasi belajar bahasa Korea **Ieum (이음)**.

## Ringkasan Arsitektur

- **HTTP Router:** Go `chi/v5` di prefix `/v1`.
- **Database:** PostgreSQL 16 via `pgx/v5`, migrasi SQL embedded (`migrations/embed.go`) dengan `goose` (`00001`–`00005`) yang otomatis dijalankan saat server start.
- **Autentikasi:** Password `argon2id`, access token JWT pendek, dan rotasi refresh token (`refresh_tokens`).
- **Domain:** Profil & bahasa (`id`/`en`/`ko`), statistik belajar (`level`, `exp`, `streak_days`), SRS SM-2 (`srs_cards`, `srs_review_logs`), jalur belajar & percobaan TOPIK (`learning_units`, `topik_attempts`), serta AI Tutor SSE (`FakeProvider` dan `AgnesProvider`).

## Endpoint `/v1`

| Method & Path | Auth | Fungsi |
|---|---|---|
| `GET /v1/health` | Publik | Health check server dan koneksi PostgreSQL |
| `POST /v1/auth/register` | Publik | Registrasi akun + buat profil awal & stats |
| `POST /v1/auth/login` | Publik | Login dan terbitkan pasangan JWT + refresh token |
| `POST /v1/auth/refresh` | Publik | Rotasi refresh token |
| `POST /v1/auth/logout` | Publik | Revoke refresh token |
| `GET /v1/vocab` | Publik | Daftar kosakata (`?topik_level=`) |
| `GET /v1/profile` | Bearer | Ambil profil, target TOPIK, bahasa, & statistik |
| `PATCH /v1/profile` | Bearer | Perbarui nama, target TOPIK, bahasa, & `avatar_config` |
| `POST /v1/vocab` | Bearer | Tambah kosakata buatan pengguna |
| `GET /v1/srs/due` | Bearer | Kartu SRS yang jatuh tempo |
| `POST /v1/srs/sync` | Bearer | Sinkronisasi log review SRS offline secara idempoten |
| `GET /v1/learning-path` | Bearer | Daftar unit kurikulum dan progres pengguna |
| `POST /v1/topik/attempts` | Bearer | Simpan skor simulasi TOPIK |
| `POST /v1/tutor/stream` | Bearer | Streaming balasan AI Tutor via Server-Sent Events (SSE) |
| `GET /v1/stats/summary` | Bearer | Ringkasan statistik belajar & kesiapan TOPIK |

## Konfigurasi & Menjalankan Lokal

1. Salin konfigurasi contoh (`.env` bersifat rahasia dan diabaikan oleh Git):

```powershell
cp .env.example .env
```

2. Variabel penting pada `.env`:
   - `APP_PORT=8080`
   - `DATABASE_URL=postgres://ieum:ieum_dev@localhost:5433/ieum?sslmode=disable` (untuk host Windows dengan port Compose `5433`)
   - `JWT_ACCESS_SECRET` & `JWT_REFRESH_SECRET`
   - `AI_PROVIDER=fake` (atau `agnes` dengan `AI_BASE_URL`, `AI_MODEL`, dan `AI_API_KEY`)

3. Jalankan dengan Docker Compose (PostgreSQL di port host `5433`, API di `8080`):

```powershell
docker compose up -d --build
```

Atau jalankan server Go langsung dari host setelah container `postgres` menyala:

```powershell
go run ./cmd/api
```

## Pengujian & Gerbang Kualitas

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/check.ps1
```

Skrip tersebut menjalankan `gofmt -l .`, `go vet ./...`, `golangci-lint run` (jika tersedia), dan `go test (-race) ./...`.
