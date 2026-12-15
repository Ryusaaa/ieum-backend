# Git Tracking and Testing Rules

Status dokumen: Proposed sampai pengguna menyetujui. Berlaku untuk semua pekerjaan baru di kedua repositori. Letakkan salinan identik di `docs/GIT_AND_TESTING_RULES.md` pada masing-masing repositori dan rujuk dari `AGENTS.md`.

## 1. Repositori

| Repositori | Peran (usulan, dikonfirmasi pengguna lewat URL) | URL |
|---|---|---|
| `ieum` | Aplikasi Flutter, aset visual, dokumentasi desain | https://github.com/Ryusaaa/ieum.git |
| `ieum-backend` | Backend Go, PostgreSQL, Docker | https://github.com/Ryusaaa/ieum-backend.git |

Pembagian peran ini adalah kesimpulan dari dua URL tersebut dan belum dikonfirmasi eksplisit. Agent harus menanyakannya sekali sebelum menaruh kode di salah satunya.

Kontrak API adalah satu sumber kebenaran di `ieum-backend`. Aplikasi mengikuti kontrak itu.

## 2. Aturan inti

1. **Setiap fitur baru dan setiap perubahan di-commit dan di-push.** Tidak ada pekerjaan yang berhenti hanya di mesin lokal. Tugas belum selesai sebelum commit-nya ada di remote.
2. **Setiap fitur dan setiap perbaikan bug punya unit test.** Tes ditulis bersama kodenya, bukan belakangan.
3. **Tes harus hijau sebelum push.** Jangan push kode yang gagal build, lint, atau tes.
4. **Laporan jujur.** Sebut perintah yang dijalankan dan hasilnya. Jangan menyatakan "lulus" tanpa menjalankannya.

## 3. Alur kerja per perubahan

1. Pastikan `main` mutakhir (`git pull`).
2. Buat branch dari `main`: `feat/<topik>`, `fix/<topik>`, `refactor/<topik>`, `test/<topik>`, `docs/<topik>`, `assets/<topik>`, atau `chore/<topik>`. Nama pendek, huruf kecil, tanda hubung.
3. Tulis tes dan kode. Commit kecil dan atomik.
4. Jalankan gerbang kualitas (bagian 6) sampai hijau.
5. `git push -u origin <branch>`.
6. Gabungkan ke `main` lewat pull request setelah gerbang hijau dan pengguna menyetujui. Untuk perubahan dokumentasi kecil, pengguna boleh mengizinkan merge langsung.
7. Hapus branch yang sudah digabung.

Fitur yang menyentuh kedua repositori memakai nama branch yang sama di keduanya, dan deskripsi PR saling menautkan.

## 4. Commit

- Format Conventional Commits: `feat:`, `fix:`, `refactor:`, `test:`, `docs:`, `assets:`, `chore:`, `build:`, `ci:`.
- Baris judul maksimal sekitar 72 karakter, kalimat perintah, tanpa titik di akhir. Contoh: `feat: schedule next review with FSRS`.
- Satu commit satu maksud. Jangan mencampur refaktor dengan fitur.
- Bahasa pesan commit: Inggris, dipakai konsisten di kedua repositori (usulan; pengguna boleh menggantinya).
- Jangan commit: rahasia, `.env`, kunci API, build artifact, `node_modules`, cache, file besar yang tidak perlu. Siapkan `.gitignore` dan `.env.example` sejak awal.
- Jangan `git push --force` ke `main`. Jangan menulis ulang riwayat yang sudah di-push. Jangan memakai `--no-verify` untuk melewati hook.
- Jika aset biner besar mulai membuat repositori berat, laporkan dan usulkan Git LFS; jangan mengaktifkannya tanpa persetujuan.

## 5. Unit test

### Wajib

| Jenis perubahan | Tes yang wajib |
|---|---|
| Fitur baru | Tes untuk logika bisnis dan jalur gagalnya |
| Perbaikan bug | Tes yang **gagal lebih dulu** dan mereproduksi bug, baru perbaikan, tes lalu lulus |
| Refaktor | Tes yang ada tetap lulus tanpa diubah; tambah tes bila cakupan kurang |
| Perubahan kontrak API | Tes kontrak di backend dan pembaruan tes klien di aplikasi |

### Sifat tes

- Deterministik: tanpa jaringan nyata, jam diinjeksi, acak diberi seed.
- Layanan eksternal (penyedia AI, penyimpanan) dibuat di belakang antarmuka dan diganti fake di tes.
- Mandiri: satu tes tidak bergantung pada urutan tes lain.
- Nama tes menyebut perilaku, mis. `TestScheduleReview_AgainResetsInterval`, `reviewIntervalResetsAfterAgain`. Tes juga tanpa komentar.
- Dilarang: menghapus, menonaktifkan (`skip`), atau melonggarkan tes yang gagal agar lulus. Perbaiki penyebabnya atau laporkan.

### Go (`ieum-backend`)

- `go test ./...` dengan `-race`; tes berbentuk table-driven.
- Handler diuji dengan `httptest`.
- Repository diuji terhadap PostgreSQL asli di Docker (bukan mock) agar bug query dan migrasi tertangkap. Cara persisnya diputuskan di T0.
- Migrasi diuji: naik dari kosong sampai terbaru berhasil.

### Flutter (`ieum`)

- `flutter test` untuk logika murni (penjadwal SRS, penilaian jawaban, serialisasi avatar, perakitan sprite) dan widget test untuk komponen UI bersama.
- Pemetaan model API diuji terhadap contoh respons kontrak.
- Integration test ditambahkan pada tahap fitur yang menjelang rilis, bukan di awal.

### Cakupan

Cakupan dihitung dan dilaporkan di tiap PR (`go test -cover`, `flutter test --coverage`). Ambang minimum untuk logika domain: 80% (Proposed; pengguna boleh mengubah). Mengejar angka dengan tes kosong dilarang.

## 6. Gerbang kualitas sebelum push

Buat satu skrip per repositori, `scripts/check.ps1`, yang berjalan di Windows + PowerShell dan berhenti pada kegagalan pertama.

| Repositori | Perintah |
|---|---|
| `ieum-backend` | `gofmt -l .` (harus kosong), `go vet ./...`, `golangci-lint run`, `go test -race ./...` |
| `ieum` | `dart format --set-exit-if-changed .`, `flutter analyze`, `flutter test` |

Hook `pre-push` (di `.githooks/`, diaktifkan dengan `git config core.hooksPath .githooks`) memanggil skrip yang sama. CI GitHub Actions (`.github/workflows/ci.yml`) menjalankan perintah yang sama pada setiap push dan pull request. Hook dan CI dibuat di tahap T1 dan berstatus Proposed sampai disetujui. Hook tidak boleh dilewati.

## 7. Definisi selesai untuk setiap perubahan

- [ ] Kode dan tes ditulis, sesuai standar kode di `AGENTS.md` (tanpa komentar, modular).
- [ ] Gerbang kualitas hijau, dengan hasil nyata yang dilaporkan.
- [ ] Dokumen terkait diperbarui (`DESIGN_DECISIONS.md`, `API_SPEC`/OpenAPI, `README.md`) bila perlu.
- [ ] Commit sesuai format dan sudah di-push.
- [ ] Laporan memuat nama branch, hash commit, perintah tes yang dijalankan, hasilnya, dan apa yang belum diuji.

## 8. Saat push atau tes gagal

- Push ditolak atau autentikasi gagal: laporkan pesan error asli dan berhenti. Jangan mencari jalan memutar atau meminta kredensial di chat.
- Remote sudah berisi riwayat yang tidak dikenal: jangan menimpa. Laporkan isinya dan minta keputusan.
- Tes gagal karena kode kamu: perbaiki. Tes gagal karena lingkungan (mis. Docker tidak berjalan): laporkan jelas dan jangan menandai hijau.

## 9. Pengaturan awal repositori (sekali)

Sebelum commit pertama di tiap repositori, periksa `git remote -v`, cabang default, dan apakah remote kosong. Tambahkan `.gitignore`, `.gitattributes` (normalisasi akhir baris, penting di Windows), `.env.example`, dan `README.md`. Jangan mengasumsikan isi remote.
