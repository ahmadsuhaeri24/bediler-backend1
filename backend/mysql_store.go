package backend

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"html"
	"log"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	mysql "github.com/go-sql-driver/mysql"
)

type MySQLStore struct {
	db            *sql.DB
	host          string
	port          string
	user          string
	dbName        string
	dataDir       string
	legacyImgBase string
}

func sanitizeDBName(name string) string {
	var b strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "bedileri_toko"
	}
	return b.String()
}

func NewMySQLStore(host, port, user, pass, dbName, dataDir, legacyImgBase string) (*MySQLStore, error) {
	dbName = sanitizeDBName(dbName)
	// Database harus sudah dibuat melalui cPanel. Jangan membuat database baru dari fungsi serverless.
	// dataDir hanya dipakai untuk kompatibilitas path lama; Vercel menyediakan /tmp yang sementara.
	if strings.TrimSpace(dataDir) == "" {
		dataDir = filepath.Join(os.TempDir(), "bediler")
	}

	// Koneksi langsung ke database yang sudah ada dengan timeout agar
	// fungsi serverless tidak menggantung saat MySQL tidak dapat dijangkau.
	cfg := mysql.Config{
		AllowNativePasswords: true,
		User:                 user,
		Passwd:               pass,
		Net:                  "tcp",
		Addr:                 net.JoinHostPort(host, port),
		DBName:               dbName,
		ParseTime:            true,
		Loc:                  time.Local,
		Timeout:              5 * time.Second,
		ReadTimeout:          10 * time.Second,
		WriteTimeout:         10 * time.Second,
		Params: map[string]string{
			"charset": "utf8mb4",
		},
	}

	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return nil, fmt.Errorf("gagal membuka database %s: %w", dbName, err)
	}
	db.SetMaxOpenConns(5)
	db.SetMaxIdleConns(2)
	db.SetConnMaxLifetime(3 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("gagal ping database MySQL %s: %w", dbName, err)
	}

	ms := &MySQLStore{
		db:            db,
		host:          host,
		port:          port,
		user:          user,
		dbName:        dbName,
		dataDir:       dataDir,
		legacyImgBase: strings.TrimRight(strings.TrimSpace(legacyImgBase), "/"),
	}

	// Migrasi skema bersifat aditif (CREATE IF NOT EXISTS / ADD COLUMN), tidak menghapus data.
	if strings.EqualFold(os.Getenv("DB_AUTO_MIGRATE"), "true") {
		if err := ms.ensureSchema(); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("gagal menyiapkan skema MySQL: %w", err)
		}
	}
	// Seed/demo dan impor legacy TIDAK berjalan otomatis pada production.
	if strings.EqualFold(os.Getenv("DB_AUTO_SEED"), "true") {
		if err := ms.bootstrapInitialData(); err != nil {
			log.Printf("[MySQL] Peringatan seed awal: %v", err)
		}
	}

	return ms, nil
}

func (m *MySQLStore) ensureSchema() error {
	ddls := []string{
		`CREATE TABLE IF NOT EXISTS gm_users (
			id VARCHAR(64) PRIMARY KEY,
			nama VARCHAR(190) NOT NULL,
			email VARCHAR(190) NOT NULL UNIQUE,
			no_hp VARCHAR(64) NOT NULL DEFAULT '',
			password_hash TEXT NOT NULL,
			role VARCHAR(20) NOT NULL DEFAULT 'user',
			auth_provider VARCHAR(20) NOT NULL DEFAULT 'local',
			google_sub VARCHAR(190) NOT NULL DEFAULT '',
			avatar TEXT NOT NULL,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			INDEX idx_gm_users_role (role)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,

		`CREATE TABLE IF NOT EXISTS gm_categories (
			id INT AUTO_INCREMENT PRIMARY KEY,
			legacy_id INT NOT NULL DEFAULT 0,
			slug VARCHAR(160) NOT NULL UNIQUE,
			nama VARCHAR(160) NOT NULL,
			icon VARCHAR(255) NOT NULL DEFAULT ''
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,

		`CREATE TABLE IF NOT EXISTS gm_products (
			id VARCHAR(64) PRIMARY KEY,
			legacy_id INT NOT NULL DEFAULT 0,
			slug VARCHAR(220) NOT NULL UNIQUE,
			nama VARCHAR(255) NOT NULL,
			kategori VARCHAR(120) NOT NULL,
			harga BIGINT NOT NULL,
			original_price BIGINT NOT NULL DEFAULT 0,
			variants_json LONGTEXT NOT NULL DEFAULT '[]',
			berat_gram INT NOT NULL DEFAULT 500,
			stok INT NOT NULL DEFAULT 0,
			toko_nama VARCHAR(160) NOT NULL DEFAULT '',
			toko_kota VARCHAR(120) NOT NULL DEFAULT 'Jakarta Pusat',
			deskripsi MEDIUMTEXT NOT NULL,
			foto TEXT NOT NULL,
			fotos_json LONGTEXT NOT NULL DEFAULT '[]',
			aktif TINYINT(1) NOT NULL DEFAULT 1,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			INDEX idx_gm_products_kategori (kategori),
			INDEX idx_gm_products_aktif (aktif)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,

		`CREATE TABLE IF NOT EXISTS gm_vouchers (
			id VARCHAR(64) PRIMARY KEY,
			code VARCHAR(80) NOT NULL UNIQUE,
			type VARCHAR(24) NOT NULL,
			value BIGINT NOT NULL,
			max_discount BIGINT NOT NULL DEFAULT 0,
			min_purchase BIGINT NOT NULL DEFAULT 0,
			usage_limit INT NOT NULL DEFAULT 0,
			per_user_limit INT NOT NULL DEFAULT 0,
			start_date DATETIME NULL,
			end_date DATETIME NULL,
			allow_stacking TINYINT(1) NOT NULL DEFAULT 0,
			active TINYINT(1) NOT NULL DEFAULT 1,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			INDEX idx_gm_vouchers_active_dates (active, start_date, end_date)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,

		`CREATE TABLE IF NOT EXISTS gm_voucher_redemptions (
			id BIGINT AUTO_INCREMENT PRIMARY KEY,
			voucher_code VARCHAR(80) NOT NULL,
			order_id VARCHAR(64) NOT NULL UNIQUE,
			user_id VARCHAR(64) NOT NULL DEFAULT '',
			buyer_email VARCHAR(190) NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			INDEX idx_gm_voucher_redemptions_code (voucher_code),
			INDEX idx_gm_voucher_redemptions_user (voucher_code, user_id),
			INDEX idx_gm_voucher_redemptions_email (voucher_code, buyer_email)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,

		`CREATE TABLE IF NOT EXISTS gm_orders (
			id VARCHAR(64) PRIMARY KEY,
			user_id VARCHAR(64) NOT NULL DEFAULT '',
			buyer_email VARCHAR(190) NOT NULL DEFAULT '',
			status VARCHAR(40) NOT NULL,
			items_json LONGTEXT NOT NULL,
			buyer_json LONGTEXT NOT NULL,
			shipping_json LONGTEXT NOT NULL,
			payment_json LONGTEXT NOT NULL,
			tracking_json LONGTEXT NOT NULL,
			subtotal BIGINT NOT NULL DEFAULT 0,
			shipping_fee BIGINT NOT NULL DEFAULT 0,
			unique_code BIGINT NOT NULL DEFAULT 0,
			grand_total BIGINT NOT NULL DEFAULT 0,
			voucher_code VARCHAR(80) NOT NULL DEFAULT '',
			product_discount BIGINT NOT NULL DEFAULT 0,
			voucher_discount BIGINT NOT NULL DEFAULT 0,
			delivered_at DATETIME NULL,
			completed_at DATETIME NULL,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			INDEX idx_gm_orders_user_id (user_id),
			INDEX idx_gm_orders_buyer_email (buyer_email),
			INDEX idx_gm_orders_status (status),
			INDEX idx_gm_orders_created_at (created_at)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,

		`CREATE TABLE IF NOT EXISTS gm_settings (
			setting_key VARCHAR(64) PRIMARY KEY,
			value_json LONGTEXT NOT NULL,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,

		`CREATE TABLE IF NOT EXISTS gm_sliders (
			id VARCHAR(64) PRIMARY KEY,
			judul VARCHAR(255) NOT NULL DEFAULT '',
			subjudul TEXT NOT NULL,
			badge VARCHAR(80) NOT NULL DEFAULT '',
			gambar TEXT NOT NULL,
			link_url TEXT NOT NULL,
			cta_text VARCHAR(80) NOT NULL DEFAULT '',
			show_overlay TINYINT(1) NOT NULL DEFAULT 1,
			urutan INT NOT NULL DEFAULT 1,
			aktif TINYINT(1) NOT NULL DEFAULT 1,
			start_at DATETIME NULL,
			end_at DATETIME NULL,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			INDEX idx_gm_sliders_aktif_urutan (aktif, urutan),
			INDEX idx_gm_sliders_dates (start_at, end_at)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,

		`CREATE TABLE IF NOT EXISTS gm_campaigns (
			id VARCHAR(64) PRIMARY KEY,
			judul VARCHAR(255) NOT NULL,
			pesan MEDIUMTEXT NOT NULL,
			channel VARCHAR(20) NOT NULL DEFAULT 'both',
			target VARCHAR(30) NOT NULL DEFAULT 'all',
			custom_targets TEXT NOT NULL,
			gambar TEXT NOT NULL,
			link_url TEXT NOT NULL,
			cta_text VARCHAR(100) NOT NULL DEFAULT '',
			status VARCHAR(24) NOT NULL DEFAULT 'DRAFT',
			total_targets INT NOT NULL DEFAULT 0,
			sent_email INT NOT NULL DEFAULT 0,
			failed_email INT NOT NULL DEFAULT 0,
			sent_wa INT NOT NULL DEFAULT 0,
			failed_wa INT NOT NULL DEFAULT 0,
			logs_json LONGTEXT NOT NULL,
			last_sent_at DATETIME NULL,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			INDEX idx_gm_campaigns_status (status),
			INDEX idx_gm_campaigns_created (created_at)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
	}

	for _, ddl := range ddls {
		if _, err := m.db.Exec(ddl); err != nil {
			return err
		}
	}
	// Migrasi aman untuk database lama: tambah kolom baru tanpa menghapus data.
	_, _ = m.db.Exec("ALTER TABLE gm_products ADD COLUMN fotos_json LONGTEXT NOT NULL DEFAULT '[]'")
	_, _ = m.db.Exec("ALTER TABLE gm_products ADD COLUMN original_price BIGINT NOT NULL DEFAULT 0")
	_, _ = m.db.Exec("ALTER TABLE gm_products ADD COLUMN variants_json LONGTEXT NOT NULL DEFAULT '[]'")
	_, _ = m.db.Exec("ALTER TABLE gm_orders ADD COLUMN voucher_code VARCHAR(80) NOT NULL DEFAULT ''")
	_, _ = m.db.Exec("ALTER TABLE gm_orders ADD COLUMN product_discount BIGINT NOT NULL DEFAULT 0")
	_, _ = m.db.Exec("ALTER TABLE gm_orders ADD COLUMN voucher_discount BIGINT NOT NULL DEFAULT 0")
	return nil
}

func (m *MySQLStore) tableExists(tableName string) bool {
	var cnt int
	err := m.db.QueryRow(
		`SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = ?`,
		tableName,
	).Scan(&cnt)
	return err == nil && cnt > 0
}

func (m *MySQLStore) tableCount(tableName string) int {
	if !m.tableExists(tableName) {
		return 0
	}
	var cnt int
	_ = m.db.QueryRow("SELECT COUNT(*) FROM `" + tableName + "`").Scan(&cnt)
	return cnt
}

func (m *MySQLStore) bootstrapInitialData() error {
	// Pastikan akun admin & demo default selalu tersedia
	if m.tableCount("gm_users") == 0 {
		for _, u := range defaultUsers() {
			_ = m.CreateUser(u)
		}
	}

	// Pastikan settings awal tersedia
	if m.tableCount("gm_settings") == 0 {
		seed := defaultSeedData()
		_ = m.UpdateSettings(seed.Settings)
	}

	// Pastikan ada slider awal yang menarik jika gm_sliders masih kosong
	if m.tableCount("gm_sliders") == 0 {
		for _, sl := range defaultSliders() {
			_ = m.CreateSlider(sl)
		}
	}

	// Jika tabel blw_produk dari bedileri_toko.sql ada dan gm_products masih kosong,
	// otomatis impor seluruh data nyata dari bedileri_toko.sql ke gm_*!
	if m.tableExists("blw_produk") && m.tableCount("gm_products") == 0 {
		report, err := m.SyncFromLegacyBLW(false)
		if err != nil {
			return err
		}
		log.Printf("[MySQL] Auto-import dari bedileri_toko (blw_*): %d kategori, %d produk, %d pengguna, %d pesanan, %d rekening bank",
			report.CategoriesImported, report.ProductsImported, report.UsersImported, report.OrdersImported, report.BanksImported)
		return nil
	}

	// Jika belum ada blw_produk dan gm_products kosong, isi produk demo bawaan
	if m.tableCount("gm_products") == 0 {
		seed := defaultSeedData()
		for _, p := range seed.Products {
			_ = m.CreateProduct(p)
		}
	}
	return nil
}

func (m *MySQLStore) DriverName() string {
	return "mysql"
}

func (m *MySQLStore) DataDir() string {
	return m.dataDir
}

func (m *MySQLStore) DBStats() map[string]any {
	legacyDetected := m.tableExists("blw_produk")
	return map[string]any{
		"driver":            "mysql",
		"host":              m.host,
		"port":              m.port,
		"user":              m.user,
		"database":          m.dbName,
		"connected":         m.db.Ping() == nil,
		"products_count":    m.tableCount("gm_products"),
		"categories_count":  m.tableCount("gm_categories"),
		"users_count":       m.tableCount("gm_users"),
		"orders_count":      m.tableCount("gm_orders"),
		"sliders_count":     m.tableCount("gm_sliders"),
		"campaigns_count":   m.tableCount("gm_campaigns"),
		"legacy_detected":   legacyDetected,
		"legacy_products":   m.tableCount("blw_produk"),
		"legacy_categories": m.tableCount("blw_kategori"),
		"legacy_orders":     m.tableCount("blw_transaksi"),
		"legacy_users":      m.tableCount("blw_userdata"),
		"legacy_regions":    m.tableCount("blw_kec"),
		"legacy_img_base":   m.legacyImgBase,
	}
}

// =========================================================
// LEGACY IMPORT / SYNC FROM bedileri_toko.sql (blw_* tables)
// =========================================================

var (
	reHTMLBreaks = regexp.MustCompile(`(?i)<\s*(br|/p|/div|/li|/tr)\b[^>]*>`)
	reHTMLTags   = regexp.MustCompile(`<[^>]+>`)
	reMultiNL    = regexp.MustCompile(`\n{3,}`)
)

func cleanHTMLDescription(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	s := strings.ReplaceAll(raw, "\r\n", "\n")
	s = reHTMLBreaks.ReplaceAllString(s, "\n")
	s = reHTMLTags.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "\u00a0", " ")
	lines := strings.Split(s, "\n")
	cleaned := make([]string, 0, len(lines))
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if t != "" {
			cleaned = append(cleaned, t)
		}
	}
	out := strings.Join(cleaned, "\n")
	out = reMultiNL.ReplaceAllString(out, "\n\n")
	return strings.TrimSpace(out)
}

func parseLegacyDateTime(raw string) time.Time {
	s := strings.TrimSpace(raw)
	if s == "" || strings.HasPrefix(s, "0000-00-00") {
		return time.Now()
	}
	layouts := []string{
		"2006-01-02 15:04:05",
		time.RFC3339,
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t
		}
	}
	return time.Now()
}

func (m *MySQLStore) resolveLegacyProductPhoto(filename, nama, kategori string) string {
	fn := strings.TrimSpace(filename)
	if fn == "" {
		return defaultProductPhoto(nama, kategori)
	}
	if strings.HasPrefix(fn, "http://") || strings.HasPrefix(fn, "https://") || strings.HasPrefix(fn, "/") {
		return fn
	}
	// Jika file fisik ada di backend/data/uploads/products/<fn>, gunakan file lokal
	localPath := filepath.Join(m.dataDir, "uploads", "products", filepath.Base(fn))
	if _, err := os.Stat(localPath); err == nil {
		return "/uploads/products/" + filepath.Base(fn)
	}
	// Jika LEGACY_IMAGE_BASE_URL dikonfigurasi, arahkan ke sana (dengan fallback otomatis di frontend)
	if m.legacyImgBase != "" {
		return m.legacyImgBase + "/" + fn
	}
	return defaultProductPhoto(nama, kategori)
}

func (m *MySQLStore) SyncFromLegacyBLW(overwrite bool) (LegacyImportReport, error) {
	report := LegacyImportReport{}
	if !m.tableExists("blw_produk") {
		report.LegacyDetected = false
		report.Message = "Tabel blw_produk belum ditemukan di database " + m.dbName + ". Silakan impor file backend/database/bedileri_toko.sql ke MySQL terlebih dahulu."
		return report, nil
	}
	report.LegacyDetected = true

	// 1. Import Settings + Bank Accounts from blw_setting & blw_rekening
	st := m.GetSettings()
	storeName := st.StoreName
	if m.tableExists("blw_setting") {
		kv := map[string]string{}
		rows, err := m.db.Query(`SELECT COALESCE(field,''), COALESCE(value,'') FROM blw_setting`)
		if err == nil {
			for rows.Next() {
				var k, v string
				if rows.Scan(&k, &v) == nil {
					kv[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
				}
			}
			_ = rows.Close()
		}
		if v := kv["nama"]; v != "" {
			st.StoreName = v
			storeName = v
		}
		if v := kv["slogan"]; v != "" && (overwrite || st.StoreTagline == "") {
			st.StoreTagline = v
		}
		if st.LogoHeight < 24 || st.LogoHeight > 56 {
			st.LogoHeight = 36
		}
		if v := kv["alamat"]; v != "" {
			st.RajaOngkir.OriginLabel = v
		}
		if v := kv["rajaongkir"]; v != "" && st.RajaOngkir.APIKey == "" {
			st.RajaOngkir.APIKey = v
		}
		if v := kv["google_client_id"]; v != "" && st.GoogleOAuth.ClientID == "" {
			st.GoogleOAuth.ClientID = v
			st.GoogleOAuth.Enabled = kv["google_login"] != "0"
		}
		if v := kv["midtrans_server"]; v != "" && st.Midtrans.ServerKey == "" {
			st.Midtrans.ServerKey = v
			st.Midtrans.ClientKey = kv["midtrans_client"]
			st.Midtrans.Enabled = kv["payment_midtrans"] != "0"
			st.Midtrans.IsProduction = strings.Contains(kv["midtrans_snap"], "app.midtrans.com") && !strings.Contains(kv["midtrans_snap"], "sandbox")
		}
		if v := kv["email_server"]; v != "" && st.SMTP.Host == "" {
			st.SMTP.Host = v
			if p, err := strconv.Atoi(kv["email_port"]); err == nil && p > 0 {
				st.SMTP.Port = p
			} else {
				st.SMTP.Port = 465
			}
			st.SMTP.UseTLS = st.SMTP.Port == 465
			st.SMTP.FromEmail = kv["email_notif"]
			st.SMTP.Username = kv["email_notif"]
			st.SMTP.Password = kv["email_password"]
			st.SMTP.FromName = storeName
			st.SMTP.Enabled = true
		}
		if st.WAGateway.APIKey == "" {
			if v := kv["wablas"]; v != "" {
				st.WAGateway.Provider = "wablas"
				st.WAGateway.APIURL = kv["wablas_server"]
				st.WAGateway.APIKey = v
				st.WAGateway.SenderNumber = kv["wasap"]
				st.WAGateway.Enabled = true
			} else if v := kv["watzap_apikey"]; v != "" {
				st.WAGateway.Provider = "whacenter"
				st.WAGateway.APIURL = kv["watzap_domain"]
				st.WAGateway.APIKey = v
				st.WAGateway.DeviceID = v
				st.WAGateway.SenderNumber = kv["watzap_nomer"]
				st.WAGateway.Enabled = true
			}
		}
		report.SettingsImported = true
	}

	if m.tableExists("blw_rekening") && m.tableExists("blw_rekeningbank") {
		rows, err := m.db.Query(`
			SELECT r.id, COALESCE(b.nama, 'Bank Transfer'), COALESCE(r.norek, ''), COALESCE(r.atasnama, '')
			FROM blw_rekening r
			LEFT JOIN blw_rekeningbank b ON b.id = r.idbank
			WHERE r.usrid = 0
			ORDER BY r.id ASC`)
		if err == nil {
			banks := []ManualBank{}
			for rows.Next() {
				var bid int
				var bName, noRek, atasNama string
				if rows.Scan(&bid, &bName, &noRek, &atasNama) == nil && noRek != "" {
					banks = append(banks, ManualBank{
						ID:       fmt.Sprintf("blw-bank-%d", bid),
						Bank:     bName,
						NoRek:    noRek,
						AtasNama: atasNama,
						Aktif:    true,
					})
				}
			}
			_ = rows.Close()
			if len(banks) > 0 {
				st.Manual.Enabled = true
				st.Manual.Banks = banks
				report.BanksImported = len(banks)
			}
		}
	}
	if storeName == "" {
		storeName = "BEDILER INDONESIA"
		st.StoreName = storeName
	}
	_ = m.UpdateSettings(st)

	// 2. Import Categories from blw_kategori
	catNameByID := map[int]string{}
	if m.tableExists("blw_kategori") {
		rows, err := m.db.Query(`SELECT id, COALESCE(url,''), COALESCE(nama,''), COALESCE(icon,'') FROM blw_kategori ORDER BY id ASC`)
		if err == nil {
			for rows.Next() {
				var id int
				var urlSlug, nama, icon string
				if rows.Scan(&id, &urlSlug, &nama, &icon) == nil && strings.TrimSpace(nama) != "" {
					nama = strings.TrimSpace(nama)
					catNameByID[id] = nama
					slug := slugify(urlSlug)
					if slug == "" {
						slug = slugify(nama)
					}
					_, execErr := m.db.Exec(`
						INSERT INTO gm_categories (legacy_id, slug, nama, icon)
						VALUES (?, ?, ?, ?)
						ON DUPLICATE KEY UPDATE legacy_id=VALUES(legacy_id), nama=VALUES(nama), icon=VALUES(icon)`,
						id, slug, nama, icon)
					if execErr == nil {
						report.CategoriesImported++
					}
				}
			}
			_ = rows.Close()
		}
	}

	// 3. Load primary photos from blw_upload & variation min prices from blw_produkvariasi
	primaryPhotoByProd := map[int]string{}
	if m.tableExists("blw_upload") {
		rows, err := m.db.Query(`SELECT idproduk, jenis, COALESCE(nama,'') FROM blw_upload ORDER BY idproduk ASC, jenis DESC, id ASC`)
		if err == nil {
			for rows.Next() {
				var pid, jenis int
				var fn string
				if rows.Scan(&pid, &jenis, &fn) == nil && strings.TrimSpace(fn) != "" {
					if _, exists := primaryPhotoByProd[pid]; !exists {
						primaryPhotoByProd[pid] = strings.TrimSpace(fn)
					}
				}
			}
			_ = rows.Close()
		}
	}

	minVarPriceByProd := map[int]int64{}
	if m.tableExists("blw_produkvariasi") {
		rows, err := m.db.Query(`SELECT idproduk, MIN(harga) FROM blw_produkvariasi WHERE harga > 0 GROUP BY idproduk`)
		if err == nil {
			for rows.Next() {
				var pid int
				var minH int64
				if rows.Scan(&pid, &minH) == nil && minH > 0 {
					minVarPriceByProd[pid] = minH
				}
			}
			_ = rows.Close()
		}
	}

	// 4. Import Products from blw_produk
	prodMetaByLegacyID := map[int]Product{}
	rows, err := m.db.Query(`
		SELECT id, COALESCE(CAST(tglbuat AS CHAR), ''), COALESCE(nama,''), COALESCE(url,''),
		       COALESCE(deskripsi,''), idcat, berat, harga, stok, status
		FROM blw_produk
		ORDER BY id DESC`)
	if err == nil {
		for rows.Next() {
			var lid, idcat, berat, stok, status int
			var tglStr, nama, rawURL, desc string
			var harga int64
			if err := rows.Scan(&lid, &tglStr, &nama, &rawURL, &desc, &idcat, &berat, &harga, &stok, &status); err != nil {
				continue
			}
			nama = strings.TrimSpace(nama)
			if nama == "" {
				continue
			}
			kat := catNameByID[idcat]
			if kat == "" {
				kat = "Sparepart"
			}
			if harga <= 0 {
				if vp, ok := minVarPriceByProd[lid]; ok {
					harga = vp
				}
			}
			if berat <= 0 {
				berat = 250
			}
			if stok < 0 {
				stok = 0
			}
			slug := slugify(rawURL)
			if slug == "" {
				slug = fmt.Sprintf("%s-%d", slugify(nama), lid)
			}
			if len(slug) > 200 {
				slug = slug[:200]
			}
			prodID := fmt.Sprintf("blw-prod-%d", lid)
			foto := m.resolveLegacyProductPhoto(primaryPhotoByProd[lid], nama, kat)
			cleanDesc := cleanHTMLDescription(desc)
			createdAt := parseLegacyDateTime(tglStr)
			aktif := status == 1

			p := Product{
				ID:        prodID,
				Slug:      slug,
				Nama:      nama,
				Kategori:  kat,
				Harga:     harga,
				BeratGram: berat,
				Stok:      stok,
				TokoNama:  storeName,
				TokoKota:  "Jakarta Pusat",
				Deskripsi: cleanDesc,
				Foto:      foto,
				Aktif:     aktif,
				CreatedAt: createdAt,
			}
			prodMetaByLegacyID[lid] = p

			var query string
			if overwrite {
				query = `
					INSERT INTO gm_products (id, legacy_id, slug, nama, kategori, harga, original_price, variants_json, berat_gram, stok, toko_nama, toko_kota, deskripsi, foto, fotos_json, aktif, created_at)
					VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
					ON DUPLICATE KEY UPDATE
						nama=VALUES(nama), kategori=VALUES(kategori), harga=VALUES(harga),
						berat_gram=VALUES(berat_gram), stok=VALUES(stok), toko_nama=VALUES(toko_nama),
						deskripsi=VALUES(deskripsi), foto=VALUES(foto), fotos_json=VALUES(fotos_json), aktif=VALUES(aktif)`
			} else {
				query = `
					INSERT IGNORE INTO gm_products (id, legacy_id, slug, nama, kategori, harga, original_price, variants_json, berat_gram, stok, toko_nama, toko_kota, deskripsi, foto, fotos_json, aktif, created_at)
					VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
			}
			res, execErr := m.db.Exec(query,
				p.ID, lid, p.Slug, p.Nama, p.Kategori, p.Harga, p.BeratGram, p.Stok,
				p.TokoNama, p.TokoKota, p.Deskripsi, p.Foto, marshalProductPhotos(p.Fotos, p.Foto), boolToTiny(p.Aktif), p.CreatedAt)
			if execErr == nil {
				if aff, _ := res.RowsAffected(); aff > 0 {
					report.ProductsImported++
				}
			}
		}
		_ = rows.Close()
	}

	// 5. Import Users from blw_userdata + blw_profil
	legacyUserByID := map[int]User{}
	if m.tableExists("blw_userdata") {
		uRows, err := m.db.Query(`
			SELECT u.id, COALESCE(u.username,''), COALESCE(u.nohp,''), COALESCE(u.nama,''),
			       COALESCE(CAST(u.tgl AS CHAR), ''),
			       COALESCE(p.nohp,''), COALESCE(p.nama,''), COALESCE(p.foto,'')
			FROM blw_userdata u
			LEFT JOIN blw_profil p ON p.usrid = u.id
			ORDER BY u.id ASC`)
		if err == nil {
			for uRows.Next() {
				var uid int
				var email, nohp, nama, tglStr, pNohp, pNama, pFoto string
				if uRows.Scan(&uid, &email, &nohp, &nama, &tglStr, &pNohp, &pNama, &pFoto) != nil {
					continue
				}
				email = strings.ToLower(strings.TrimSpace(email))
				if email == "" || !strings.Contains(email, "@") {
					continue
				}
				if strings.TrimSpace(nama) == "" {
					nama = strings.TrimSpace(pNama)
				}
				if nama == "" {
					nama = strings.Split(email, "@")[0]
				}
				hp := strings.TrimSpace(nohp)
				if hp == "" {
					hp = strings.TrimSpace(pNohp)
				}
				avatar := strings.TrimSpace(pFoto)
				if avatar == "user.png" {
					avatar = ""
				}
				provider := "local"
				if strings.Contains(avatar, "googleusercontent.com") {
					provider = "google"
				}
				usr := User{
					ID:           fmt.Sprintf("blw-usr-%d", uid),
					Nama:         nama,
					Email:        email,
					NoHP:         hp,
					PasswordHash: "", // User lama bisa login via Gmail atau admin/reset
					Role:         "user",
					AuthProvider: provider,
					Avatar:       avatar,
					CreatedAt:    parseLegacyDateTime(tglStr),
				}
				legacyUserByID[uid] = usr
				res, execErr := m.db.Exec(`
					INSERT IGNORE INTO gm_users (id, nama, email, no_hp, password_hash, role, auth_provider, google_sub, avatar, created_at)
					VALUES (?, ?, ?, ?, ?, ?, ?, '', ?, ?)`,
					usr.ID, usr.Nama, usr.Email, usr.NoHP, usr.PasswordHash, usr.Role, usr.AuthProvider, usr.Avatar, usr.CreatedAt)
				if execErr == nil {
					if aff, _ := res.RowsAffected(); aff > 0 {
						report.UsersImported++
					}
				}
			}
			_ = uRows.Close()
		}
	}

	// 6. Import Historical Orders from blw_transaksi + blw_transaksiproduk + blw_pembayaran + blw_alamat + blw_kurir
	if m.tableExists("blw_transaksi") {
		kurirName := map[string]string{}
		if m.tableExists("blw_kurir") {
			if kr, err := m.db.Query(`SELECT id, COALESCE(nama,''), COALESCE(rajaongkir,'') FROM blw_kurir`); err == nil {
				for kr.Next() {
					var kid int
					var kn, kc string
					if kr.Scan(&kid, &kn, &kc) == nil {
						kurirName[strconv.Itoa(kid)] = kn
					}
				}
				_ = kr.Close()
			}
		}
		paketName := map[string]string{}
		if m.tableExists("blw_paket") {
			if pr, err := m.db.Query(`SELECT id, COALESCE(nama,'') FROM blw_paket`); err == nil {
				for pr.Next() {
					var pid int
					var pn string
					if pr.Scan(&pid, &pn) == nil {
						paketName[strconv.Itoa(pid)] = pn
					}
				}
				_ = pr.Close()
			}
		}

		type legacyAddr struct {
			Nama   string
			NoHP   string
			Alamat string
			Dest   string
			IDKec  int
		}
		addrByID := map[int]legacyAddr{}
		if m.tableExists("blw_alamat") {
			ar, err := m.db.Query(`
				SELECT a.id, COALESCE(a.nama,''), COALESCE(a.nohp,''), COALESCE(a.alamat,''), a.idkec,
				       COALESCE(kec.nama,''), COALESCE(kab.nama,''), COALESCE(prov.nama,'')
				FROM blw_alamat a
				LEFT JOIN blw_kec kec ON kec.id = a.idkec
				LEFT JOIN blw_kab kab ON kab.id = kec.idkab
				LEFT JOIN blw_prov prov ON prov.id = kab.idprov`)
			if err == nil {
				for ar.Next() {
					var aid, idkec int
					var anama, anohp, aalamat, kn, kbn, prn string
					if ar.Scan(&aid, &anama, &anohp, &aalamat, &idkec, &kn, &kbn, &prn) == nil {
						parts := []string{}
						for _, p := range []string{kn, kbn, prn} {
							if strings.TrimSpace(p) != "" {
								parts = append(parts, strings.TrimSpace(p))
							}
						}
						addrByID[aid] = legacyAddr{
							Nama:   strings.TrimSpace(anama),
							NoHP:   strings.TrimSpace(anohp),
							Alamat: strings.TrimSpace(strings.ReplaceAll(aalamat, "\r\n", ", ")),
							Dest:   strings.Join(parts, ", "),
							IDKec:  idkec,
						}
					}
				}
				_ = ar.Close()
			}
		}

		type legacyPay struct {
			Total       int64
			KodeBayar   int64
			MetodeBayar int
			Status      int
		}
		payByID := map[int]legacyPay{}
		if m.tableExists("blw_pembayaran") {
			if pr, err := m.db.Query(`SELECT id, total, kodebayar, metode_bayar, status FROM blw_pembayaran`); err == nil {
				for pr.Next() {
					var pid, metode, pstat int
					var total, kode int64
					if pr.Scan(&pid, &total, &kode, &metode, &pstat) == nil {
						payByID[pid] = legacyPay{Total: total, KodeBayar: kode, MetodeBayar: metode, Status: pstat}
					}
				}
				_ = pr.Close()
			}
		}

		itemsByTx := map[int][]OrderItem{}
		if m.tableExists("blw_transaksiproduk") {
			if tr, err := m.db.Query(`SELECT idtransaksi, idproduk, jumlah, harga FROM blw_transaksiproduk WHERE idtransaksi > 0`); err == nil {
				for tr.Next() {
					var txid, pid, qty int
					var harga int64
					if tr.Scan(&txid, &pid, &qty, &harga) == nil {
						pm, ok := prodMetaByLegacyID[pid]
						prodName := fmt.Sprintf("Produk #%d", pid)
						berat := 250
						foto := "/images/products/default-product.svg"
						prodID := fmt.Sprintf("blw-prod-%d", pid)
						if ok {
							prodName = pm.Nama
							berat = pm.BeratGram
							foto = pm.Foto
							prodID = pm.ID
						}
						if qty < 1 {
							qty = 1
						}
						itemsByTx[txid] = append(itemsByTx[txid], OrderItem{
							ProductID: prodID,
							Nama:      prodName,
							Harga:     harga,
							BeratGram: berat,
							Qty:       qty,
							Subtotal:  harga * int64(qty),
							Foto:      foto,
						})
					}
				}
				_ = tr.Close()
			}
		}

		txRows, err := m.db.Query(`
			SELECT id, COALESCE(orderid,''), COALESCE(CAST(tgl AS CHAR),''), COALESCE(CAST(tglupdate AS CHAR),''),
			       usrid, alamat, berat, ongkir, COALESCE(kurir,''), COALESCE(paket,''),
			       COALESCE(resi,''), status, idbayar, COALESCE(keterangan,'')
			FROM blw_transaksi
			ORDER BY id DESC`)
		if err == nil {
			for txRows.Next() {
				var txid, usrid, alamatID, berat, statusInt, idbayar int
				var ongkir int64
				var orderID, tglStr, updStr, kurirID, paketID, resi, ket string
				if txRows.Scan(&txid, &orderID, &tglStr, &updStr, &usrid, &alamatID, &berat, &ongkir, &kurirID, &paketID, &resi, &statusInt, &idbayar, &ket) != nil {
					continue
				}
				orderID = strings.TrimSpace(orderID)
				if orderID == "" {
					orderID = fmt.Sprintf("TRX-BLW-%d", txid)
				}

				statusStr := "PENDING_PAYMENT"
				switch statusInt {
				case 0:
					statusStr = "PENDING_PAYMENT"
				case 1:
					statusStr = "PROCESSING"
				case 2:
					statusStr = "SHIPPED"
				case 3:
					statusStr = "COMPLETED"
				case 4:
					statusStr = "CANCELLED"
				}

				lp := payByID[idbayar]
				payMethod := "manual"
				switch lp.MetodeBayar {
				case 4:
					payMethod = "midtrans"
				case 3:
					payMethod = "xendit"
				default:
					payMethod = "manual"
				}
				payStatus := "UNPAID"
				if lp.Status == 1 || statusStr == "PROCESSING" || statusStr == "SHIPPED" || statusStr == "COMPLETED" {
					payStatus = "PAID"
				} else if lp.Status == 3 || statusStr == "CANCELLED" {
					payStatus = "FAILED"
				}

				items := itemsByTx[txid]
				var sub int64
				for _, it := range items {
					sub += it.Subtotal
				}
				grand := lp.Total
				if grand <= 0 {
					grand = sub + ongkir + lp.KodeBayar
				}

				u := legacyUserByID[usrid]
				addr := addrByID[alamatID]
				buyerNama := addr.Nama
				if buyerNama == "" {
					buyerNama = u.Nama
				}
				if buyerNama == "" {
					buyerNama = "Pelanggan Bediler"
				}
				buyerHP := addr.NoHP
				if buyerHP == "" {
					buyerHP = u.NoHP
				}

				cName := kurirName[kurirID]
				if cName == "" {
					cName = "Kurir"
				}
				pName := paketName[paketID]
				if pName == "" {
					pName = "Reguler"
				}

				createdAt := parseLegacyDateTime(tglStr)
				updatedAt := parseLegacyDateTime(updStr)
				if updatedAt.Before(createdAt) {
					updatedAt = createdAt
				}
				var paidAt *time.Time
				if payStatus == "PAID" {
					t := createdAt
					paidAt = &t
				}
				var completedAt *time.Time
				if statusStr == "COMPLETED" {
					t := updatedAt
					completedAt = &t
				}

				ord := Order{
					ID:     orderID,
					UserID: u.ID,
					Status: statusStr,
					Items:  items,
					Buyer: BuyerInfo{
						Nama:             buyerNama,
						Email:            u.Email,
						NoHP:             buyerHP,
						Alamat:           addr.Alamat,
						DestinationID:    strconv.Itoa(addr.IDKec),
						DestinationLabel: addr.Dest,
						Catatan:          strings.TrimSpace(ket),
					},
					Shipping: ShippingInfo{
						CourierCode: strings.ToLower(cName),
						CourierName: cName,
						Service:     pName,
						Cost:        ongkir,
						WeightGram:  berat,
						Resi:        strings.TrimSpace(resi),
					},
					Payment: PaymentInfo{
						Method:      payMethod,
						Status:      payStatus,
						GatewayMode: "legacy",
						PaidAt:      paidAt,
					},
					Subtotal:    sub,
					ShippingFee: ongkir,
					UniqueCode:  lp.KodeBayar,
					GrandTotal:  grand,
					CompletedAt: completedAt,
					CreatedAt:   createdAt,
					UpdatedAt:   updatedAt,
				}
				ord = ensureOrderTracking(ord, st.RajaOngkir.OriginLabel)

				inserted, err := m.insertOrderIfMissing(ord)
				if err == nil && inserted {
					report.OrdersImported++
				}
			}
			_ = txRows.Close()
		}
	}

	report.Message = fmt.Sprintf(
		"Sinkronisasi selesai: %d kategori, %d produk, %d pengguna, %d pesanan, %d rekening bank disinkronkan dari tabel blw_*.",
		report.CategoriesImported, report.ProductsImported, report.UsersImported, report.OrdersImported, report.BanksImported,
	)
	return report, nil
}

func boolToTiny(v bool) int {
	if v {
		return 1
	}
	return 0
}

// =========================================================
// USERS (MySQL)
// =========================================================

func scanUserRow(row interface {
	Scan(dest ...any) error
}) (User, error) {
	var u User
	err := row.Scan(
		&u.ID, &u.Nama, &u.Email, &u.NoHP, &u.PasswordHash,
		&u.Role, &u.AuthProvider, &u.GoogleSub, &u.Avatar, &u.CreatedAt,
	)
	return u, err
}

func (m *MySQLStore) FindUserByEmail(email string) (User, bool) {
	email = strings.ToLower(strings.TrimSpace(email))
	row := m.db.QueryRow(`
		SELECT id, nama, email, no_hp, password_hash, role, auth_provider, google_sub, avatar, created_at
		FROM gm_users WHERE LOWER(email) = ? LIMIT 1`, email)
	u, err := scanUserRow(row)
	if err != nil {
		return User{}, false
	}
	return u, true
}

func (m *MySQLStore) FindUserByID(id string) (User, bool) {
	row := m.db.QueryRow(`
		SELECT id, nama, email, no_hp, password_hash, role, auth_provider, google_sub, avatar, created_at
		FROM gm_users WHERE id = ? LIMIT 1`, id)
	u, err := scanUserRow(row)
	if err != nil {
		return User{}, false
	}
	return u, true
}

func (m *MySQLStore) CreateUser(u User) error {
	u.Email = strings.ToLower(strings.TrimSpace(u.Email))
	if _, exists := m.FindUserByEmail(u.Email); exists {
		return fmt.Errorf("email sudah terdaftar")
	}
	if u.CreatedAt.IsZero() {
		u.CreatedAt = time.Now()
	}
	_, err := m.db.Exec(`
		INSERT INTO gm_users (id, nama, email, no_hp, password_hash, role, auth_provider, google_sub, avatar, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.Nama, u.Email, u.NoHP, u.PasswordHash, u.Role, u.AuthProvider, u.GoogleSub, u.Avatar, u.CreatedAt)
	return err
}

func (m *MySQLStore) UpsertGoogleUser(email, nama, googleSub, avatar string) (User, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if existing, ok := m.FindUserByEmail(email); ok {
		if existing.Role == "admin" {
			return User{}, fmt.Errorf("akun ini adalah akun Admin, silakan masuk melalui Portal Admin")
		}
		if existing.GoogleSub == "" && googleSub != "" {
			existing.GoogleSub = googleSub
		}
		if avatar != "" && existing.Avatar == "" {
			existing.Avatar = avatar
		}
		_, _ = m.db.Exec(`UPDATE gm_users SET google_sub=?, avatar=? WHERE id=?`, existing.GoogleSub, existing.Avatar, existing.ID)
		return existing, nil
	}
	newUser := User{
		ID:           fmt.Sprintf("usr-%d", time.Now().UnixMilli()),
		Nama:         nama,
		Email:        email,
		Role:         "user",
		AuthProvider: "google",
		GoogleSub:    googleSub,
		Avatar:       avatar,
		CreatedAt:    time.Now(),
	}
	if err := m.CreateUser(newUser); err != nil {
		return User{}, err
	}
	return newUser, nil
}

func (m *MySQLStore) UpdateUser(id string, fn func(*User) error) (User, error) {
	existing, ok := m.FindUserByID(id)
	if !ok {
		return User{}, fmt.Errorf("pengguna tidak ditemukan")
	}
	candidate := existing
	if err := fn(&candidate); err != nil {
		return User{}, err
	}
	candidate.Email = strings.ToLower(strings.TrimSpace(candidate.Email))
	if other, exists := m.FindUserByEmail(candidate.Email); exists && other.ID != id {
		return User{}, fmt.Errorf("email sudah digunakan akun lain")
	}
	_, err := m.db.Exec(`
		UPDATE gm_users
		SET nama=?, email=?, no_hp=?, password_hash=?, avatar=?
		WHERE id=?`,
		candidate.Nama, candidate.Email, candidate.NoHP, candidate.PasswordHash, candidate.Avatar, id)
	if err != nil {
		return User{}, err
	}
	return candidate, nil
}

func (m *MySQLStore) ListUsers() []SafeUser {
	rows, err := m.db.Query(`
		SELECT id, nama, email, no_hp, password_hash, role, auth_provider, google_sub, avatar, created_at
		FROM gm_users ORDER BY created_at DESC`)
	if err != nil {
		return []SafeUser{}
	}
	defer rows.Close()

	out := make([]SafeUser, 0)
	for rows.Next() {
		if u, err := scanUserRow(rows); err == nil {
			out = append(out, u.Safe())
		}
	}
	return out
}

// =========================================================
// CATEGORIES & PRODUCTS (MySQL)
// =========================================================

func (m *MySQLStore) ListCategories() []Category {
	counts := map[string]int{}
	if cr, err := m.db.Query(`SELECT kategori, COUNT(*) FROM gm_products WHERE aktif = 1 GROUP BY kategori`); err == nil {
		for cr.Next() {
			var k string
			var c int
			if cr.Scan(&k, &c) == nil {
				counts[strings.ToLower(strings.TrimSpace(k))] = c
			}
		}
		_ = cr.Close()
	}

	out := make([]Category, 0)
	seen := map[string]bool{}
	if rows, err := m.db.Query(`SELECT id, legacy_id, slug, nama, icon FROM gm_categories ORDER BY id ASC`); err == nil {
		for rows.Next() {
			var c Category
			if rows.Scan(&c.ID, &c.LegacyID, &c.Slug, &c.Nama, &c.Icon) == nil {
				low := strings.ToLower(strings.TrimSpace(c.Nama))
				c.Count = counts[low]
				seen[low] = true
				out = append(out, c)
			}
		}
		_ = rows.Close()
	}

	// Sertakan kategori tambahan yang dibuat di gm_products tetapi belum ada di gm_categories
	if rows, err := m.db.Query(`SELECT DISTINCT kategori FROM gm_products WHERE aktif = 1 ORDER BY kategori ASC`); err == nil {
		nextID := 1000
		for rows.Next() {
			var k string
			if rows.Scan(&k) == nil {
				k = strings.TrimSpace(k)
				low := strings.ToLower(k)
				if k != "" && !seen[low] {
					seen[low] = true
					nextID++
					out = append(out, Category{
						ID:    nextID,
						Slug:  slugify(k),
						Nama:  k,
						Count: counts[low],
					})
				}
			}
		}
		_ = rows.Close()
	}

	return out
}

func marshalProductPhotos(photos []string, main string) string {
	clean := make([]string, 0, len(photos)+1)
	seen := map[string]bool{}
	add := func(v string) {
		v = strings.TrimSpace(v)
		if v != "" && !seen[v] {
			seen[v] = true
			clean = append(clean, v)
		}
	}
	add(main)
	for _, v := range photos {
		add(v)
	}
	b, _ := json.Marshal(clean)
	return string(b)
}

func marshalJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func scanProductRow(row interface {
	Scan(dest ...any) error
}) (Product, error) {
	var p Product
	var aktifInt int
	var fotosJSON, variantsJSON string
	err := row.Scan(
		&p.ID, &p.Slug, &p.Nama, &p.Kategori, &p.Harga, &p.OriginalPrice, &variantsJSON, &p.BeratGram,
		&p.Stok, &p.TokoNama, &p.TokoKota, &p.Deskripsi, &p.Foto, &fotosJSON, &aktifInt, &p.CreatedAt,
	)
	p.Aktif = aktifInt != 0
	_ = json.Unmarshal([]byte(fotosJSON), &p.Fotos)
	_ = json.Unmarshal([]byte(variantsJSON), &p.Variants)
	if len(p.Fotos) == 0 && p.Foto != "" {
		p.Fotos = []string{p.Foto}
	}
	return p, err
}

func (m *MySQLStore) ListProducts(q, kategori string) []Product {
	q = strings.TrimSpace(q)
	kategori = strings.TrimSpace(kategori)

	where := []string{"aktif = 1"}
	args := []any{}
	if kategori != "" && !strings.EqualFold(kategori, "semua") {
		where = append(where, "LOWER(kategori) = LOWER(?)")
		args = append(args, kategori)
	}
	if q != "" {
		like := "%" + strings.ToLower(q) + "%"
		where = append(where, "(LOWER(nama) LIKE ? OR LOWER(deskripsi) LIKE ? OR LOWER(toko_nama) LIKE ? OR LOWER(kategori) LIKE ?)")
		args = append(args, like, like, like, like)
	}

	query := `SELECT id, slug, nama, kategori, harga, original_price, variants_json, berat_gram, stok, toko_nama, toko_kota, deskripsi, foto, fotos_json, aktif, created_at
		FROM gm_products WHERE ` + strings.Join(where, " AND ") + ` ORDER BY created_at DESC, id DESC`

	rows, err := m.db.Query(query, args...)
	if err != nil {
		return []Product{}
	}
	defer rows.Close()

	out := make([]Product, 0)
	for rows.Next() {
		if p, err := scanProductRow(rows); err == nil {
			out = append(out, p)
		}
	}
	return out
}

func (m *MySQLStore) ListAllProducts() []Product {
	rows, err := m.db.Query(`
		SELECT id, slug, nama, kategori, harga, original_price, variants_json, berat_gram, stok, toko_nama, toko_kota, deskripsi, foto, fotos_json, aktif, created_at
		FROM gm_products ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return []Product{}
	}
	defer rows.Close()

	out := make([]Product, 0)
	for rows.Next() {
		if p, err := scanProductRow(rows); err == nil {
			out = append(out, p)
		}
	}
	return out
}

func (m *MySQLStore) GetProductBySlug(slug string) (Product, bool) {
	row := m.db.QueryRow(`
		SELECT id, slug, nama, kategori, harga, original_price, variants_json, berat_gram, stok, toko_nama, toko_kota, deskripsi, foto, fotos_json, aktif, created_at
		FROM gm_products WHERE slug = ? OR id = ? LIMIT 1`, slug, slug)
	p, err := scanProductRow(row)
	if err != nil {
		return Product{}, false
	}
	return p, true
}

func (m *MySQLStore) GetProductByID(id string) (Product, bool) {
	row := m.db.QueryRow(`
		SELECT id, slug, nama, kategori, harga, original_price, variants_json, berat_gram, stok, toko_nama, toko_kota, deskripsi, foto, fotos_json, aktif, created_at
		FROM gm_products WHERE id = ? LIMIT 1`, id)
	p, err := scanProductRow(row)
	if err != nil {
		return Product{}, false
	}
	return p, true
}

func (m *MySQLStore) ensureCategoryExists(nama string) {
	nama = strings.TrimSpace(nama)
	if nama == "" {
		return
	}
	_, _ = m.db.Exec(`INSERT IGNORE INTO gm_categories (slug, nama, icon) VALUES (?, ?, '')`, slugify(nama), nama)
}

func (m *MySQLStore) CreateProduct(p Product) error {
	if p.CreatedAt.IsZero() {
		p.CreatedAt = time.Now()
	}
	m.ensureCategoryExists(p.Kategori)
	_, err := m.db.Exec(`
		INSERT INTO gm_products (id, legacy_id, slug, nama, kategori, harga, original_price, variants_json, berat_gram, stok, toko_nama, toko_kota, deskripsi, foto, fotos_json, aktif, created_at)
		VALUES (?, 0, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.Slug, p.Nama, p.Kategori, p.Harga, p.OriginalPrice, marshalJSON(p.Variants), p.BeratGram, p.Stok,
		p.TokoNama, p.TokoKota, p.Deskripsi, p.Foto, marshalProductPhotos(p.Fotos, p.Foto), boolToTiny(p.Aktif), p.CreatedAt)
	return err
}

func (m *MySQLStore) UpdateProduct(id string, fn func(*Product) error) (Product, bool, error) {
	existing, ok := m.GetProductByID(id)
	if !ok {
		return Product{}, false, nil
	}
	candidate := existing
	if err := fn(&candidate); err != nil {
		return Product{}, true, err
	}
	m.ensureCategoryExists(candidate.Kategori)
	_, err := m.db.Exec(`
		UPDATE gm_products
		SET nama=?, kategori=?, harga=?, original_price=?, variants_json=?, berat_gram=?, stok=?, toko_nama=?, toko_kota=?, deskripsi=?, foto=?, fotos_json=?, aktif=?
		WHERE id=?`,
		candidate.Nama, candidate.Kategori, candidate.Harga, candidate.OriginalPrice, marshalJSON(candidate.Variants), candidate.BeratGram, candidate.Stok,
		candidate.TokoNama, candidate.TokoKota, candidate.Deskripsi, candidate.Foto, marshalProductPhotos(candidate.Fotos, candidate.Foto), boolToTiny(candidate.Aktif), id)
	if err != nil {
		return Product{}, true, err
	}
	return candidate, true, nil
}

func (m *MySQLStore) DeleteProduct(id string) (Product, bool, error) {
	existing, ok := m.GetProductByID(id)
	if !ok {
		return Product{}, false, nil
	}
	_, err := m.db.Exec(`DELETE FROM gm_products WHERE id = ?`, id)
	if err != nil {
		return Product{}, true, err
	}
	return existing, true, nil
}

// =========================================================
// SETTINGS (MySQL)
// =========================================================

func (m *MySQLStore) GetSettings() Settings {
	var raw string
	err := m.db.QueryRow(`SELECT value_json FROM gm_settings WHERE setting_key = 'main' LIMIT 1`).Scan(&raw)
	if err != nil || strings.TrimSpace(raw) == "" {
		return defaultSeedData().Settings
	}
	var st Settings
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return defaultSeedData().Settings
	}
	return st
}

func (m *MySQLStore) GetPublicSettings() PublicSettings {
	st := m.GetSettings()
	couriers := []string{}
	for _, c := range strings.Split(st.RajaOngkir.ActiveCouriers, ":") {
		c = strings.TrimSpace(c)
		if c != "" {
			couriers = append(couriers, c)
		}
	}
	activeBanks := []ManualBank{}
	for _, b := range st.Manual.Banks {
		if b.Aktif {
			activeBanks = append(activeBanks, b)
		}
	}
	logoH := st.LogoHeight
	if logoH < 24 || logoH > 56 {
		logoH = 36
	}
	return PublicSettings{
		StoreName:            st.StoreName,
		StoreTagline:         st.StoreTagline,
		StoreLogo:            st.StoreLogo,
		HideStoreName:        st.HideStoreName,
		LogoHeight:           logoH,
		OriginLabel:          st.RajaOngkir.OriginLabel,
		RajaOngkirLive:       strings.TrimSpace(st.RajaOngkir.APIKey) != "",
		ActiveCouriers:       couriers,
		GoogleLoginEnabled:   st.GoogleOAuth.Enabled,
		GoogleClientID:       strings.TrimSpace(st.GoogleOAuth.ClientID),
		MidtransEnabled:      st.Midtrans.Enabled,
		MidtransClientKey:    st.Midtrans.ClientKey,
		MidtransIsProduction: st.Midtrans.IsProduction,
		XenditEnabled:        st.Xendit.Enabled,
		ManualEnabled:        st.Manual.Enabled,
		ManualInstructions:   st.Manual.Instructions,
		ManualBanks:          activeBanks,
	}
}

func (m *MySQLStore) UpdateSettings(st Settings) error {
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	_, err = m.db.Exec(`
		INSERT INTO gm_settings (setting_key, value_json, updated_at)
		VALUES ('main', ?, NOW())
		ON DUPLICATE KEY UPDATE value_json = VALUES(value_json), updated_at = NOW()`,
		string(raw))
	return err
}

// =========================================================
// ORDERS (MySQL)
// =========================================================

func scanOrderRow(row interface {
	Scan(dest ...any) error
}, originLabel string) (Order, error) {
	var o Order
	var itemsStr, buyerStr, shipStr, payStr, trackStr string
	var delivAt, compAt sql.NullTime
	err := row.Scan(
		&o.ID, &o.UserID, &o.Status,
		&itemsStr, &buyerStr, &shipStr, &payStr, &trackStr,
		&o.Subtotal, &o.ShippingFee, &o.UniqueCode, &o.GrandTotal,
		&o.VoucherCode, &o.ProductDiscount, &o.VoucherDiscount,
		&delivAt, &compAt, &o.CreatedAt, &o.UpdatedAt,
	)
	if err != nil {
		return Order{}, err
	}
	_ = json.Unmarshal([]byte(itemsStr), &o.Items)
	_ = json.Unmarshal([]byte(buyerStr), &o.Buyer)
	_ = json.Unmarshal([]byte(shipStr), &o.Shipping)
	_ = json.Unmarshal([]byte(payStr), &o.Payment)
	_ = json.Unmarshal([]byte(trackStr), &o.Tracking)
	if o.Items == nil {
		o.Items = []OrderItem{}
	}
	if delivAt.Valid {
		t := delivAt.Time
		o.DeliveredAt = &t
	}
	if compAt.Valid {
		t := compAt.Time
		o.CompletedAt = &t
	}
	return ensureOrderTracking(o, originLabel), nil
}

func (m *MySQLStore) insertOrderIfMissing(o Order) (bool, error) {
	itemsB, _ := json.Marshal(o.Items)
	buyerB, _ := json.Marshal(o.Buyer)
	shipB, _ := json.Marshal(o.Shipping)
	payB, _ := json.Marshal(o.Payment)
	trackB, _ := json.Marshal(o.Tracking)

	res, err := m.db.Exec(`
		INSERT IGNORE INTO gm_orders (
			id, user_id, buyer_email, status, items_json, buyer_json, shipping_json, payment_json, tracking_json,
			subtotal, shipping_fee, unique_code, grand_total, voucher_code, product_discount, voucher_discount, delivered_at, completed_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		o.ID, o.UserID, strings.ToLower(strings.TrimSpace(o.Buyer.Email)), o.Status,
		string(itemsB), string(buyerB), string(shipB), string(payB), string(trackB),
		o.Subtotal, o.ShippingFee, o.UniqueCode, o.GrandTotal,
		o.VoucherCode, o.ProductDiscount, o.VoucherDiscount,
		o.DeliveredAt, o.CompletedAt, o.CreatedAt, o.UpdatedAt)
	if err != nil {
		return false, err
	}
	aff, _ := res.RowsAffected()
	return aff > 0, nil
}

func (m *MySQLStore) CreateOrder(o Order) error {
	tx, err := m.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Lock voucher row and enforce quota again at order creation to prevent race conditions.
	if strings.TrimSpace(o.VoucherCode) != "" {
		v, err := scanVoucher(tx.QueryRow(`SELECT `+voucherColumns+` FROM gm_vouchers WHERE UPPER(code)=UPPER(?) FOR UPDATE`, o.VoucherCode))
		if err != nil {
			return fmt.Errorf("voucher tidak lagi tersedia")
		}
		now := time.Now()
		if !v.Active || (v.StartDate != nil && now.Before(*v.StartDate)) || (v.EndDate != nil && now.After(*v.EndDate)) {
			return fmt.Errorf("voucher tidak aktif atau sudah kedaluwarsa")
		}
		var totalUses, userUses int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM gm_voucher_redemptions WHERE UPPER(voucher_code)=UPPER(?)`, o.VoucherCode).Scan(&totalUses); err != nil {
			return err
		}
		if o.UserID != "" {
			if err := tx.QueryRow(`SELECT COUNT(*) FROM gm_voucher_redemptions WHERE UPPER(voucher_code)=UPPER(?) AND user_id=?`, o.VoucherCode, o.UserID).Scan(&userUses); err != nil {
				return err
			}
		} else {
			if err := tx.QueryRow(`SELECT COUNT(*) FROM gm_voucher_redemptions WHERE UPPER(voucher_code)=UPPER(?) AND LOWER(buyer_email)=LOWER(?)`, o.VoucherCode, o.Buyer.Email).Scan(&userUses); err != nil {
				return err
			}
		}
		if v.UsageLimit > 0 && totalUses >= v.UsageLimit {
			return fmt.Errorf("kuota voucher sudah habis")
		}
		if v.PerUserLimit > 0 && userUses >= v.PerUserLimit {
			return fmt.Errorf("batas pemakaian voucher per pengguna sudah tercapai")
		}
		eligible, discountedTotal := int64(0), o.Subtotal-o.ProductDiscount
		for _, item := range o.Items {
			if item.Discount == 0 {
				eligible += item.Subtotal
			}
		}
		if v.AllowStacking {
			eligible = discountedTotal
		}
		if eligible < v.MinPurchase || calculateVoucherDiscount(v, eligible) != o.VoucherDiscount {
			return fmt.Errorf("aturan voucher berubah; silakan hitung ulang keranjang")
		}
		if _, err := tx.Exec(`INSERT INTO gm_voucher_redemptions (voucher_code, order_id, user_id, buyer_email) VALUES (?, ?, ?, ?)`,
			strings.ToUpper(o.VoucherCode), o.ID, o.UserID, strings.ToLower(strings.TrimSpace(o.Buyer.Email))); err != nil {
			return err
		}
	}

	for _, item := range o.Items {
		res, err := tx.Exec(`UPDATE gm_products SET stok = GREATEST(0, stok - ?) WHERE id = ? AND stok >= ?`, item.Qty, item.ProductID, item.Qty)
		if err != nil {
			return err
		}
		affected, _ := res.RowsAffected()
		if affected == 0 {
			return fmt.Errorf("stok produk %s tidak mencukupi", item.Nama)
		}
	}

	itemsB, _ := json.Marshal(o.Items)
	buyerB, _ := json.Marshal(o.Buyer)
	shipB, _ := json.Marshal(o.Shipping)
	payB, _ := json.Marshal(o.Payment)
	trackB, _ := json.Marshal(o.Tracking)
	_, err = tx.Exec(`
		INSERT INTO gm_orders (
			id, user_id, buyer_email, status, items_json, buyer_json, shipping_json, payment_json, tracking_json,
			subtotal, shipping_fee, unique_code, grand_total, voucher_code, product_discount, voucher_discount,
			delivered_at, completed_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		o.ID, o.UserID, strings.ToLower(strings.TrimSpace(o.Buyer.Email)), o.Status,
		string(itemsB), string(buyerB), string(shipB), string(payB), string(trackB),
		o.Subtotal, o.ShippingFee, o.UniqueCode, o.GrandTotal,
		o.VoucherCode, o.ProductDiscount, o.VoucherDiscount,
		o.DeliveredAt, o.CompletedAt, o.CreatedAt, o.UpdatedAt)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (m *MySQLStore) ListOrders() []Order {
	origin := m.GetSettings().RajaOngkir.OriginLabel
	rows, err := m.db.Query(`
		SELECT id, user_id, status, items_json, buyer_json, shipping_json, payment_json, tracking_json,
		       subtotal, shipping_fee, unique_code, grand_total, voucher_code, product_discount, voucher_discount, delivered_at, completed_at, created_at, updated_at
		FROM gm_orders ORDER BY created_at DESC`)
	if err != nil {
		return []Order{}
	}
	defer rows.Close()

	out := make([]Order, 0)
	for rows.Next() {
		if o, err := scanOrderRow(rows, origin); err == nil {
			out = append(out, o)
		}
	}
	return out
}

func (m *MySQLStore) ListOrdersByUser(userID, email string) []Order {
	origin := m.GetSettings().RajaOngkir.OriginLabel
	email = strings.ToLower(strings.TrimSpace(email))
	rows, err := m.db.Query(`
		SELECT id, user_id, status, items_json, buyer_json, shipping_json, payment_json, tracking_json,
		       subtotal, shipping_fee, unique_code, grand_total, voucher_code, product_discount, voucher_discount, delivered_at, completed_at, created_at, updated_at
		FROM gm_orders
		WHERE (user_id <> '' AND user_id = ?) OR (buyer_email <> '' AND LOWER(buyer_email) = ?)
		ORDER BY created_at DESC`, userID, email)
	if err != nil {
		return []Order{}
	}
	defer rows.Close()

	out := make([]Order, 0)
	for rows.Next() {
		if o, err := scanOrderRow(rows, origin); err == nil {
			out = append(out, o)
		}
	}
	return out
}

func (m *MySQLStore) GetOrder(id string) (Order, bool) {
	origin := m.GetSettings().RajaOngkir.OriginLabel
	row := m.db.QueryRow(`
		SELECT id, user_id, status, items_json, buyer_json, shipping_json, payment_json, tracking_json,
		       subtotal, shipping_fee, unique_code, grand_total, voucher_code, product_discount, voucher_discount, delivered_at, completed_at, created_at, updated_at
		FROM gm_orders WHERE id = ? LIMIT 1`, id)
	o, err := scanOrderRow(row, origin)
	if err != nil {
		return Order{}, false
	}
	return o, true
}

func (m *MySQLStore) UpdateOrder(id string, fn func(*Order)) (Order, bool, error) {
	o, ok := m.GetOrder(id)
	if !ok {
		return Order{}, false, nil
	}
	fn(&o)
	o.UpdatedAt = time.Now()

	itemsB, _ := json.Marshal(o.Items)
	buyerB, _ := json.Marshal(o.Buyer)
	shipB, _ := json.Marshal(o.Shipping)
	payB, _ := json.Marshal(o.Payment)
	trackB, _ := json.Marshal(o.Tracking)

	_, err := m.db.Exec(`
		UPDATE gm_orders
		SET status=?, items_json=?, buyer_json=?, shipping_json=?, payment_json=?, tracking_json=?,
		    delivered_at=?, completed_at=?, updated_at=?
		WHERE id=?`,
		o.Status, string(itemsB), string(buyerB), string(shipB), string(payB), string(trackB),
		o.DeliveredAt, o.CompletedAt, o.UpdatedAt, id)
	if err != nil {
		return Order{}, true, err
	}
	return o, true, nil
}

// =========================================================
// VOUCHERS
// =========================================================

func scanVoucher(row interface{ Scan(...any) error }) (Voucher, error) {
	var v Voucher
	var startAt, endAt sql.NullTime
	var stacking, active int
	err := row.Scan(&v.ID, &v.Code, &v.Type, &v.Value, &v.MaxDiscount, &v.MinPurchase,
		&v.UsageLimit, &v.PerUserLimit, &startAt, &endAt, &stacking, &active, &v.CreatedAt)
	if err != nil {
		return Voucher{}, err
	}
	if startAt.Valid {
		t := startAt.Time
		v.StartDate = &t
	}
	if endAt.Valid {
		t := endAt.Time
		v.EndDate = &t
	}
	v.AllowStacking = stacking != 0
	v.Active = active != 0
	return v, nil
}

const voucherColumns = `id, code, type, value, max_discount, min_purchase, usage_limit, per_user_limit, start_date, end_date, allow_stacking, active, created_at`

func (m *MySQLStore) ListVouchers() []Voucher {
	rows, err := m.db.Query(`SELECT ` + voucherColumns + ` FROM gm_vouchers ORDER BY created_at DESC`)
	if err != nil {
		return []Voucher{}
	}
	defer rows.Close()
	out := []Voucher{}
	for rows.Next() {
		if v, err := scanVoucher(rows); err == nil {
			out = append(out, v)
		}
	}
	return out
}

func (m *MySQLStore) GetVoucherByCode(code string) (Voucher, bool) {
	v, err := scanVoucher(m.db.QueryRow(`SELECT `+voucherColumns+` FROM gm_vouchers WHERE UPPER(code)=UPPER(?) LIMIT 1`, strings.TrimSpace(code)))
	return v, err == nil
}

func (m *MySQLStore) SaveVoucher(v Voucher) error {
	_, err := m.db.Exec(`INSERT INTO gm_vouchers
		(id, code, type, value, max_discount, min_purchase, usage_limit, per_user_limit, start_date, end_date, allow_stacking, active, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE code=VALUES(code), type=VALUES(type), value=VALUES(value),
		max_discount=VALUES(max_discount), min_purchase=VALUES(min_purchase), usage_limit=VALUES(usage_limit),
		per_user_limit=VALUES(per_user_limit), start_date=VALUES(start_date), end_date=VALUES(end_date),
		allow_stacking=VALUES(allow_stacking), active=VALUES(active)`,
		v.ID, strings.ToUpper(strings.TrimSpace(v.Code)), v.Type, v.Value, v.MaxDiscount, v.MinPurchase,
		v.UsageLimit, v.PerUserLimit, v.StartDate, v.EndDate, boolToTiny(v.AllowStacking), boolToTiny(v.Active), v.CreatedAt)
	return err
}

// =========================================================
// SHIPPING REGIONS FROM blw_kec + blw_kab + blw_prov (6.994 Kecamatan!)
// =========================================================

func (m *MySQLStore) SearchRegions(query string) ([]DestinationResult, bool) {
	if !m.tableExists("blw_kec") || !m.tableExists("blw_kab") || !m.tableExists("blw_prov") {
		return nil, false
	}
	q := strings.TrimSpace(query)
	if len(q) < 2 {
		return []DestinationResult{}, true
	}
	like := "%" + strings.ToLower(q) + "%"
	rows, err := m.db.Query(`
		SELECT kec.rajaongkir, COALESCE(kec.nama,''), COALESCE(kab.tipe,''), COALESCE(kab.nama,''),
		       COALESCE(prov.nama,''), COALESCE(NULLIF(kec.kodepos, 0), kab.kodepos, 0)
		FROM blw_kec kec
		INNER JOIN blw_kab kab ON kab.id = kec.idkab
		INNER JOIN blw_prov prov ON prov.id = kab.idprov
		WHERE LOWER(kec.nama) LIKE ? OR LOWER(kab.nama) LIKE ? OR LOWER(prov.nama) LIKE ?
		ORDER BY (CASE WHEN LOWER(kec.nama) LIKE ? THEN 0 ELSE 1 END), kec.nama ASC
		LIMIT 20`, like, like, like, strings.ToLower(q)+"%")
	if err != nil {
		return nil, false
	}
	defer rows.Close()

	out := make([]DestinationResult, 0)
	for rows.Next() {
		var roID, zip int
		var kecName, kabTipe, kabName, provName string
		if rows.Scan(&roID, &kecName, &kabTipe, &kabName, &provName, &zip) == nil {
			fullKab := strings.TrimSpace(kabTipe + " " + kabName)
			zipStr := ""
			if zip > 0 {
				zipStr = strconv.Itoa(zip)
			}
			label := strings.ToUpper(fmt.Sprintf("%s, %s, %s", kecName, fullKab, provName))
			if zipStr != "" {
				label += ", " + zipStr
			}
			out = append(out, DestinationResult{
				ID:              strconv.Itoa(roID),
				Label:           label,
				SubdistrictName: kecName,
				DistrictName:    kecName,
				CityName:        fullKab,
				ProvinceName:    provName,
				ZipCode:         zipStr,
			})
		}
	}
	return out, true
}

// =========================================================
// SLIDERS (MySQL — Scheduled Promo Banners)
// =========================================================

func scanSliderRow(row interface {
	Scan(dest ...any) error
}) (Slider, error) {
	var sl Slider
	var showOv, aktifInt int
	var startAt, endAt sql.NullTime
	err := row.Scan(
		&sl.ID, &sl.Judul, &sl.Subjudul, &sl.Badge, &sl.Gambar, &sl.LinkURL,
		&sl.CTAText, &showOv, &sl.Urutan, &aktifInt,
		&startAt, &endAt, &sl.CreatedAt, &sl.UpdatedAt,
	)
	if err != nil {
		return Slider{}, err
	}
	sl.ShowOverlay = showOv != 0
	sl.Aktif = aktifInt != 0
	if startAt.Valid {
		t := startAt.Time
		sl.StartAt = &t
	}
	if endAt.Valid {
		t := endAt.Time
		sl.EndAt = &t
	}
	return sl, nil
}

func (m *MySQLStore) ListActiveSliders() []Slider {
	all := m.ListAllSliders()
	now := time.Now()
	out := make([]Slider, 0, len(all))
	for _, sl := range all {
		if sl.IsLiveAt(now) {
			out = append(out, sl)
		}
	}
	return out
}

func (m *MySQLStore) ListAllSliders() []Slider {
	rows, err := m.db.Query(`
		SELECT id, judul, subjudul, badge, gambar, link_url, cta_text, show_overlay, urutan, aktif,
		       start_at, end_at, created_at, updated_at
		FROM gm_sliders
		ORDER BY urutan ASC, created_at DESC`)
	if err != nil {
		return []Slider{}
	}
	defer rows.Close()

	out := make([]Slider, 0)
	for rows.Next() {
		if sl, err := scanSliderRow(rows); err == nil {
			out = append(out, sl)
		}
	}
	return out
}

func (m *MySQLStore) GetSliderByID(id string) (Slider, bool) {
	row := m.db.QueryRow(`
		SELECT id, judul, subjudul, badge, gambar, link_url, cta_text, show_overlay, urutan, aktif,
		       start_at, end_at, created_at, updated_at
		FROM gm_sliders WHERE id = ? LIMIT 1`, id)
	sl, err := scanSliderRow(row)
	if err != nil {
		return Slider{}, false
	}
	return sl, true
}

func (m *MySQLStore) CreateSlider(sl Slider) error {
	now := time.Now()
	if sl.CreatedAt.IsZero() {
		sl.CreatedAt = now
	}
	if sl.UpdatedAt.IsZero() {
		sl.UpdatedAt = now
	}
	_, err := m.db.Exec(`
		INSERT INTO gm_sliders (
			id, judul, subjudul, badge, gambar, link_url, cta_text, show_overlay, urutan, aktif,
			start_at, end_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sl.ID, sl.Judul, sl.Subjudul, sl.Badge, sl.Gambar, sl.LinkURL, sl.CTAText,
		boolToTiny(sl.ShowOverlay), sl.Urutan, boolToTiny(sl.Aktif),
		sl.StartAt, sl.EndAt, sl.CreatedAt, sl.UpdatedAt)
	return err
}

func (m *MySQLStore) UpdateSlider(id string, fn func(*Slider) error) (Slider, bool, error) {
	existing, ok := m.GetSliderByID(id)
	if !ok {
		return Slider{}, false, nil
	}
	candidate := existing
	if err := fn(&candidate); err != nil {
		return Slider{}, true, err
	}
	candidate.UpdatedAt = time.Now()
	_, err := m.db.Exec(`
		UPDATE gm_sliders
		SET judul=?, subjudul=?, badge=?, gambar=?, link_url=?, cta_text=?,
		    show_overlay=?, urutan=?, aktif=?, start_at=?, end_at=?, updated_at=?
		WHERE id=?`,
		candidate.Judul, candidate.Subjudul, candidate.Badge, candidate.Gambar,
		candidate.LinkURL, candidate.CTAText, boolToTiny(candidate.ShowOverlay),
		candidate.Urutan, boolToTiny(candidate.Aktif),
		candidate.StartAt, candidate.EndAt, candidate.UpdatedAt, id)
	if err != nil {
		return Slider{}, true, err
	}
	return candidate, true, nil
}

func (m *MySQLStore) DeleteSlider(id string) (Slider, bool, error) {
	existing, ok := m.GetSliderByID(id)
	if !ok {
		return Slider{}, false, nil
	}
	_, err := m.db.Exec(`DELETE FROM gm_sliders WHERE id = ?`, id)
	if err != nil {
		return Slider{}, true, err
	}
	return existing, true, nil
}

// =========================================================
// CAMPAIGNS (MySQL — Email Company + WhatsApp Gateway)
// =========================================================

func scanCampaignRow(row interface {
	Scan(dest ...any) error
}) (Campaign, error) {
	var c Campaign
	var logsStr string
	var lastSent sql.NullTime
	err := row.Scan(
		&c.ID, &c.Judul, &c.Pesan, &c.Channel, &c.Target, &c.CustomTargets,
		&c.Gambar, &c.LinkURL, &c.CTAText, &c.Status,
		&c.TotalTargets, &c.SentEmail, &c.FailedEmail, &c.SentWA, &c.FailedWA,
		&logsStr, &lastSent, &c.CreatedAt, &c.UpdatedAt,
	)
	if err != nil {
		return Campaign{}, err
	}
	if strings.TrimSpace(logsStr) != "" {
		_ = json.Unmarshal([]byte(logsStr), &c.Logs)
	}
	if c.Logs == nil {
		c.Logs = []CampaignLog{}
	}
	if lastSent.Valid {
		t := lastSent.Time
		c.LastSentAt = &t
	}
	return c, nil
}

func (m *MySQLStore) ListCampaigns() []Campaign {
	rows, err := m.db.Query(`
		SELECT id, judul, pesan, channel, target, custom_targets, gambar, link_url, cta_text, status,
		       total_targets, sent_email, failed_email, sent_wa, failed_wa,
		       logs_json, last_sent_at, created_at, updated_at
		FROM gm_campaigns
		ORDER BY created_at DESC`)
	if err != nil {
		return []Campaign{}
	}
	defer rows.Close()

	out := make([]Campaign, 0)
	for rows.Next() {
		if c, err := scanCampaignRow(rows); err == nil {
			out = append(out, c)
		}
	}
	return out
}

func (m *MySQLStore) GetCampaignByID(id string) (Campaign, bool) {
	row := m.db.QueryRow(`
		SELECT id, judul, pesan, channel, target, custom_targets, gambar, link_url, cta_text, status,
		       total_targets, sent_email, failed_email, sent_wa, failed_wa,
		       logs_json, last_sent_at, created_at, updated_at
		FROM gm_campaigns WHERE id = ? LIMIT 1`, id)
	c, err := scanCampaignRow(row)
	if err != nil {
		return Campaign{}, false
	}
	return c, true
}

func (m *MySQLStore) CreateCampaign(c Campaign) error {
	now := time.Now()
	if c.CreatedAt.IsZero() {
		c.CreatedAt = now
	}
	if c.UpdatedAt.IsZero() {
		c.UpdatedAt = now
	}
	if c.Logs == nil {
		c.Logs = []CampaignLog{}
	}
	logsB, _ := json.Marshal(c.Logs)
	_, err := m.db.Exec(`
		INSERT INTO gm_campaigns (
			id, judul, pesan, channel, target, custom_targets, gambar, link_url, cta_text, status,
			total_targets, sent_email, failed_email, sent_wa, failed_wa,
			logs_json, last_sent_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Judul, c.Pesan, c.Channel, c.Target, c.CustomTargets,
		c.Gambar, c.LinkURL, c.CTAText, c.Status,
		c.TotalTargets, c.SentEmail, c.FailedEmail, c.SentWA, c.FailedWA,
		string(logsB), c.LastSentAt, c.CreatedAt, c.UpdatedAt)
	return err
}

func (m *MySQLStore) UpdateCampaign(id string, fn func(*Campaign) error) (Campaign, bool, error) {
	existing, ok := m.GetCampaignByID(id)
	if !ok {
		return Campaign{}, false, nil
	}
	candidate := existing
	if err := fn(&candidate); err != nil {
		return Campaign{}, true, err
	}
	candidate.UpdatedAt = time.Now()
	if candidate.Logs == nil {
		candidate.Logs = []CampaignLog{}
	}
	logsB, _ := json.Marshal(candidate.Logs)
	_, err := m.db.Exec(`
		UPDATE gm_campaigns
		SET judul=?, pesan=?, channel=?, target=?, custom_targets=?, gambar=?, link_url=?, cta_text=?, status=?,
		    total_targets=?, sent_email=?, failed_email=?, sent_wa=?, failed_wa=?,
		    logs_json=?, last_sent_at=?, updated_at=?
		WHERE id=?`,
		candidate.Judul, candidate.Pesan, candidate.Channel, candidate.Target, candidate.CustomTargets,
		candidate.Gambar, candidate.LinkURL, candidate.CTAText, candidate.Status,
		candidate.TotalTargets, candidate.SentEmail, candidate.FailedEmail, candidate.SentWA, candidate.FailedWA,
		string(logsB), candidate.LastSentAt, candidate.UpdatedAt, id)
	if err != nil {
		return Campaign{}, true, err
	}
	return candidate, true, nil
}

func (m *MySQLStore) DeleteCampaign(id string) (Campaign, bool, error) {
	existing, ok := m.GetCampaignByID(id)
	if !ok {
		return Campaign{}, false, nil
	}
	_, err := m.db.Exec(`DELETE FROM gm_campaigns WHERE id = ?`, id)
	if err != nil {
		return Campaign{}, true, err
	}
	return existing, true, nil
}
