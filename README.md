# codex-cli

Aplikasi terminal (TUI) berbasis Go untuk mengelola tabel `codex.items` di Neon Postgres dan chat dengan OpenRouter.

## Menjalankan

```bash
env GOMODCACHE=/home/ninofelino12/go1.23/pkg/mod go build -o codex-cli .
./codex-cli
```

## Environment

- `DATABASE_URL` / `NEON_DATABASE_URL` / `POSTGRES_URL` untuk Neon.
- `OPENROUTER_API_KEY` untuk chat.

## Fitur

- Sidebar menampilkan title item, panel detail menampilkan isi item.
- CRUD item: tambah, edit, hapus.
- Chat OpenRouter dengan pilihan model gratis.
- Model terpilih disimpan di `codex.app_settings`.
- Riwayat chat dimuat dari `codex.chat_messages`.
- Tools chat: `save_file`, `read_file`, `list_dir`.

## Tombol

Layar daftar: `a` tambah, `e` edit, `d` hapus, `r` refresh, `c` chat, `q` keluar, panah atas/bawah pindah.

Layar chat: `Enter` kirim, `Up/Down` riwayat, `Ctrl+P` pilih model, `Esc` kembali.

Form: `Tab`/`Shift+Tab` pindah, `Ctrl+S` simpan, `Esc` batal.

Pilih model: `Up/Down` pindah, `Enter` pilih, `Esc` batal.

## Dokumentasi Tools

Lihat `docs/tools.md`.
