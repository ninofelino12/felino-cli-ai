# Dokumentasi Tabel Neon (Codex) pada felinoserver

Aplikasi `felinoserver` menyimpan data "codex" (catatan coding: judul, URL GitHub, keperluan, tag, isi) ke database Neon/Postgres. Dokumen ini menjelaskan skema, koneksi, dan cara pakai dari sisi aplikasi.

## Koneksi

- Variabel lingkungan (di `.env`, gitignored):
  - `DATABASE_URL` (utama), atau `NEON_DATABASE_URL`, atau `POSTGRES_URL`.
  - Format: `postgres://user:pass@host/db?sslmode=require`.
- Kode: `config.go` memuat salah satu variabel di atas lewat `getenv("DATABASE_URL", "NEON_DATABASE_URL", "POSTGRES_URL")`.
- `db.go` membuka koneksi dengan `pgx.Connect` dan membuat skema/tabel bila belum ada.

## Skema dan tabel

- Skema: `codex`
- Tabel: `codex.items`

Kolom:

| Kolom | Tipe | Keterangan |
|---|---|---|
| `id` | `serial` (PK) | ID unik, auto-increment. |
| `title` | `text` NOT NULL | Judul item (wajib). |
| `content` | `text` NOT NULL DEFAULT '' | Isi/catatan coding. |
| `github_url` | `text` NOT NULL DEFAULT '' | Alamat repositori GitHub. |
| `purpose` | `text` NOT NULL DEFAULT '' | Keperluan coding. |
| `tags` | `text[]` NOT NULL DEFAULT '{}' | Tag, contoh: `html`, `go`, `esp32`. |
| `created_at` | `timestamptz` NOT NULL DEFAULT now() | Waktu dibuat. |
| `updated_at` | `timestamptz` NOT NULL DEFAULT now() | Waktu terakhir diubah. |

SQL pembuatan (otomatis oleh `initDB`):

```sql
CREATE SCHEMA IF NOT EXISTS codex;

CREATE TABLE IF NOT EXISTS codex.items (
  id serial PRIMARY KEY,
  title text NOT NULL,
  content text NOT NULL DEFAULT '',
  github_url text NOT NULL DEFAULT '',
  purpose text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  tags text[] NOT NULL DEFAULT '{}'
);

ALTER TABLE codex.items ADD COLUMN IF NOT EXISTS tags text[] NOT NULL DEFAULT '{}';
```

## Tag yang didukung

UI panel Codex menyediakan tag: `html`, `go`, `esp32`. Tag lain bisa diketik manual (dipisah koma) dan akan disimpan sebagai elemen array.

## Endpoint API (dilindungi basic auth)

Base path: `/api/codex` dan `/api/codex/{id}`.

- `GET /api/codex` — daftar semua item (urutan `id DESC`).
  - Respons: `{ "items": [ { id, title, content, github_url, purpose, tags, created_at, updated_at }, ... ] }`.
- `POST /api/codex` — buat item baru.
  - Body JSON: `{ "title", "content", "github_url", "purpose", "tags": ["go"] }`.
  - `title` wajib (selain itu error 400).
  - Respons 201: objek item yang dibuat.
- `GET /api/codex/{id}` — ambil satu item.
- `PUT /api/codex/{id}` — perbarui item.
  - Body sama seperti POST.
  - Respons: objek item yang diperbarui.
- `DELETE /api/codex/{id}` — hapus item.
  - Respons: `{ "deleted": <jumlah baris> }`.

Jika `DATABASE_URL` tidak diset, endpoint mengembalikan 503 "database not configured".

## Alur di UI

Panel "Codex" di drawer:
- Form: Judul, GitHub URL, Keperluan, Tag (koma), Isi.
- Tombol "Simpan": membuat item baru (POST) bila belum memilih item; memperbarui (PUT) bila sedang mengedit. Setelah berhasil, daftar dimuat ulang dan isi form tetap (untuk verifikasi).
- Tombol "Tambah": mereset form untuk item baru.
- Tombol "Edit" pada item: memuat data item ke form dan masuk mode edit.
- Tombol "Hapus" pada item: menghapus item lalu memuat ulang daftar.

## Catatan operasional

- Tabel dan skema dibuat otomatis saat aplikasi start (`initDB`), sehingga tidak perlu migrasi manual.
- Koneksi Neon membutuhkan `sslmode=require` pada URL.
- `.env` tidak ikut commit; pastikan `DATABASE_URL`/`NEON_DATABASE_URL` terisi agar panel Codex berfungsi.
- Data disimpan di Neon, bukan di browser; `localStorage` hanya untuk catatan cepat (`go_ttyd_quick_notes`) dan setup terminal.