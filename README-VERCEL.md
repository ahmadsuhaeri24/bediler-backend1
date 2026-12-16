# Bediler Backend — Vercel Go Functions

## Perubahan utama
- Backend diubah menjadi satu Vercel Go Function catch-all di `api/[...path].go`.
- Tidak lagi menjalankan `http.ListenAndServe` atau proses server jangka panjang.
- Koneksi menggunakan database MySQL yang sudah dibuat di cPanel; backend tidak mencoba `CREATE DATABASE`.
- Folder kerja runtime diarahkan ke `/tmp/bediler` (sementara), bukan folder project yang read-only.
- Seed akun/demo dan impor legacy otomatis dimatikan (`DB_AUTO_SEED=false`).
- Gambar lama disediakan sebagai aset statis di `public/uploads`.
- Endpoint upload gambar mengembalikan HTTP 503 sampai `CLOUDINARY_URL` disiapkan. Ini mencegah upload yang terlihat berhasil tetapi hilang saat function berhenti.

## Environment Variables Vercel
Isi di Project → Settings → Environment Variables:
- `DB_DRIVER=mysql`
- `DB_HOST`, `DB_PORT=3306`, `DB_USER`, `DB_PASS`, `DB_NAME` sesuai MySQL cPanel yang sebenarnya.
- `JWT_SECRET`: secret acak panjang, bukan nilai contoh.
- `FRONTEND_URL=https://demo.bedilerindonesia.com`
- `DATA_DIR=/tmp/bediler`
- `DB_AUTO_MIGRATE=false` pada awal deploy. Ubah ke `true` hanya setelah backup dan setelah memastikan user MySQL memiliki izin ALTER/CREATE. Migrasi yang ada bersifat penambahan tabel/kolom.
- `DB_AUTO_SEED=false`

## Kondisi database sebelum deploy
`DB_AUTO_MIGRATE` default `false`. Pastikan tabel aplikasi `gm_*` yang dibutuhkan sudah ada. Jika belum, backup database cPanel terlebih dahulu, lalu aktifkan `DB_AUTO_MIGRATE=true` untuk satu deployment; proses ini hanya membuat tabel yang belum ada dan menambah kolom yang belum ada. `DB_AUTO_SEED` harus tetap `false`, sehingga akun demo, produk demo, dan impor legacy tidak dijalankan otomatis. Endpoint sinkronisasi legacy tetap tersedia secara manual di panel admin.

## Penting: akses MySQL dari Vercel Hobby
Vercel Hobby tidak memberi outbound IP statis. Jika cPanel hanya mengizinkan remote MySQL dari IP yang di-whitelist, koneksi masih akan ditolak. Jangan membuka MySQL ke semua IP (`%`) untuk database berisi data nyata. Gunakan koneksi privat/allowlist resmi dari provider atau HTTPS database bridge yang diautentikasi dan dibatasi.

## Gambar
File gambar lama yang ada dalam source tetap dilayani dari `/uploads/...`. Upload baru dinonaktifkan sementara sampai Cloudinary atau object storage lain dikonfigurasi. Jangan mengaktifkan upload ke `/tmp` sebagai penyimpanan permanen.


## Cloudinary image storage
Set `CLOUDINARY_URL` in Vercel Environment Variables using the credential URL from Cloudinary (`cloudinary://API_KEY:API_SECRET@CLOUD_NAME`). The backend signs uploads server-side and stores product, slider, campaign, brand, and avatar images in Cloudinary. Keep this variable secret and redeploy after changing it.
