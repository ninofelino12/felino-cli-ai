# Membuat Tools Chat

Chat memakai function calling OpenRouter. Tools didefinisikan di `main.go`.

## Langkah menambah tool

1. Tambah skema tool ke `chatTools` (nama, deskripsi, parameter).
2. Tambah case di `executeTool(name, argsJSON)` untuk menjalankan aksi dan mengembalikan hasil string.
3. Gunakan `safePath` agar path tetap di dalam folder kerja.

## Contoh: save_file

- Nama: `save_file`
- Argumen: `path` (string), `content` (string)
- Aksi: membuat folder induk, menulis file, mengembalikan `saved file: <path>`

## Keamanan

- `safePath` menolak path di luar `os.Getwd()`.
- Tool berjalan sinkron di command latar belakang dan hasilnya dikirim ke model.

## Catatan

- Model harus mendukung tool calling, jika tidak OpenRouter dapat mengembalikan error.
- Hasil tool dikirim sebagai pesan `role: tool` dalam loop request.
- UI menampilkan hasil tool sebagai pesan `tool:` di chat.
