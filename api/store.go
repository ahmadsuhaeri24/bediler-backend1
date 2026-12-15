package handler

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type Store struct {
	mu       sync.RWMutex
	filePath string
	data     StoreData
}

func NewStore(filePath string) (*Store, error) {
	s := &Store{filePath: filePath}
	if err := os.MkdirAll(filepath.Dir(filePath), 0755); err != nil {
		return nil, err
	}
	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		s.data = defaultSeedData()
		if err := s.saveLocked(); err != nil {
			return nil, err
		}
		return s, nil
	}
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &s.data); err != nil {
		return nil, err
	}
	changed := false
	// Pastikan selalu ada minimal 1 akun admin jika file lama belum memiliki users
	if len(s.data.Users) == 0 {
		s.data.Users = defaultUsers()
		changed = true
	}
	if len(s.data.Sliders) == 0 {
		s.data.Sliders = defaultSliders()
		changed = true
	}
	if s.migrateDefaultProductPhotosLocked() {
		changed = true
	}
	if changed {
		_ = s.saveLocked()
	}
	return s, nil
}

func defaultUsers() []User {
	now := time.Now()
	adminEmail := envOr("ADMIN_EMAIL", "admin@gomarket.id")
	adminPass := envOr("ADMIN_PASSWORD", "admin123")
	return []User{
		{
			ID:           "usr-admin-1",
			Nama:         "Super Admin",
			Email:        strings.ToLower(adminEmail),
			NoHP:         "08110000001",
			PasswordHash: hashPassword(adminPass),
			Role:         "admin",
			AuthProvider: "local",
			CreatedAt:    now,
		},
		{
			ID:           "usr-demo-1",
			Nama:         "Budi Santoso",
			Email:        "budi@gmail.com",
			NoHP:         "081234567890",
			PasswordHash: hashPassword("user123"),
			Role:         "user",
			AuthProvider: "local",
			CreatedAt:    now,
		},
	}
}

func defaultSeedData() StoreData {
	now := time.Now()
	return StoreData{
		Users: defaultUsers(),
		Settings: Settings{
			StoreName:    "GoMarket",
			StoreTagline: "Marketplace Indonesia Cepat & Praktis",
			LogoHeight:   36,
			GoogleOAuth: GoogleOAuthConfig{
				Enabled:  true,
				ClientID: os.Getenv("GOOGLE_CLIENT_ID"),
			},
			RajaOngkir: RajaOngkirConfig{
				APIKey:         os.Getenv("RAJAONGKIR_API_KEY"),
				OriginID:       "17485",
				OriginLabel:    "Kemayoran, Jakarta Pusat, DKI Jakarta",
				ActiveCouriers: "jne:jnt:sicepat:pos:anteraja",
			},
			Midtrans: MidtransConfig{
				Enabled:      true,
				IsProduction: false,
				ServerKey:    os.Getenv("MIDTRANS_SERVER_KEY"),
				ClientKey:    os.Getenv("MIDTRANS_CLIENT_KEY"),
			},
			Xendit: XenditConfig{
				Enabled:       true,
				SecretKey:     os.Getenv("XENDIT_SECRET_KEY"),
				CallbackToken: os.Getenv("XENDIT_CALLBACK_TOKEN"),
			},
			Manual: ManualPaymentConfig{
				Enabled:      true,
				Instructions: "Transfer sesuai total tagihan (termasuk 3 digit kode unik) ke salah satu rekening di bawah, lalu kirim konfirmasi pembayaran pada halaman pesanan agar admin dapat segera memverifikasi.",
				Banks: []ManualBank{
					{ID: "bank-bca", Bank: "BCA", NoRek: "1234567890", AtasNama: "PT GoMarket Nusantara", Aktif: true},
					{ID: "bank-mandiri", Bank: "Bank Mandiri", NoRek: "1300098765432", AtasNama: "PT GoMarket Nusantara", Aktif: true},
					{ID: "bank-bri", Bank: "BRI", NoRek: "001201004567890", AtasNama: "PT GoMarket Nusantara", Aktif: true},
				},
			},
		},
		Products: []Product{
			{
				ID:        "prod-1",
				Slug:      "tas-ransel-outdoor-45l-waterproof",
				Nama:      "Tas Ransel Tactical Outdoor 45L Waterproof",
				Kategori:  "Outdoor",
				Harga:     385000,
				BeratGram: 1200,
				Stok:      25,
				TokoNama:  "Gear Nusantara Official",
				TokoKota:  "Jakarta Pusat",
				Deskripsi: "Tas ransel outdoor kapasitas 45 liter berbahan Cordura 1000D tahan air dan goresan. Dilengkapi kompartemen laptop 15 inci, sistem MOLLE, dan bantalan punggung ergonomis.",
				Foto:      "/images/products/tas-ransel-tactical-45l.svg",
				Aktif:     true,
				CreatedAt: now,
			},
			{
				ID:        "prod-2",
				Slug:      "jaket-windbreaker-adventure-green",
				Nama:      "Jaket Windbreaker Adventure Military Olive",
				Kategori:  "Apparel",
				Harga:     295000,
				BeratGram: 650,
				Stok:      40,
				TokoNama:  "Gear Nusantara Official",
				TokoKota:  "Jakarta Pusat",
				Deskripsi: "Jaket tahan angin dan gerimis ringan dengan lapisan dalam breathable mesh. Nyaman digunakan untuk berkendara, touring, maupun aktivitas harian.",
				Foto:      "/images/products/jaket-windbreaker-olive.svg",
				Aktif:     true,
				CreatedAt: now,
			},
			{
				ID:        "prod-3",
				Slug:      "headlamp-led-rechargeable-2000-lumens",
				Nama:      "Headlamp LED Rechargeable 2000 Lumens",
				Kategori:  "Peralatan",
				Harga:     165000,
				BeratGram: 350,
				Stok:      60,
				TokoNama:  "Cahaya Outdoor Store",
				TokoKota:  "Jakarta Pusat",
				Deskripsi: "Senter kepala aluminium alloy dengan 4 mode pencahayaan, zoom fokus presisi, baterai lithium isi ulang USB-C, dan sertifikasi tahan percikan IPX5.",
				Foto:      "/images/products/headlamp-led-2000lm.svg",
				Aktif:     true,
				CreatedAt: now,
			},
			{
				ID:        "prod-4",
				Slug:      "tumbler-vacuum-stainless-1000ml",
				Nama:      "Tumbler Vacuum Stainless 1000ml Matte Black",
				Kategori:  "Outdoor",
				Harga:     149000,
				BeratGram: 500,
				Stok:      50,
				TokoNama:  "Cahaya Outdoor Store",
				TokoKota:  "Jakarta Pusat",
				Deskripsi: "Tumbler dinding ganda stainless steel 304 yang menjaga suhu dingin hingga 24 jam dan panas hingga 12 jam. Tutup anti bocor dengan pegangan kokoh.",
				Foto:      "/images/products/tumbler-stainless-1000ml.svg",
				Aktif:     true,
				CreatedAt: now,
			},
			{
				ID:        "prod-5",
				Slug:      "jam-tangan-sport-chronograph-5atm",
				Nama:      "Jam Tangan Sport Chronograph 5ATM",
				Kategori:  "Aksesoris",
				Harga:     450000,
				BeratGram: 250,
				Stok:      18,
				TokoNama:  "Arloji Nusantara",
				TokoKota:  "Jakarta Pusat",
				Deskripsi: "Jam tangan sport dengan strap silikon premium, kaca mineral anti gores, fitur stopwatch presisi, luminous hands, dan tahan air 50 meter.",
				Foto:      "/images/products/jam-chronograph-5atm.svg",
				Aktif:     true,
				CreatedAt: now,
			},
			{
				ID:        "prod-6",
				Slug:      "sepatu-trekking-high-cut-anti-slip",
				Nama:      "Sepatu Trekking High-Cut Anti Slip",
				Kategori:  "Apparel",
				Harga:     575000,
				BeratGram: 1400,
				Stok:      15,
				TokoNama:  "Arloji Nusantara",
				TokoKota:  "Jakarta Pusat",
				Deskripsi: "Sepatu lapangan dengan outsole karet grip tinggi untuk medan basah dan berbatu, pelindung ujung jari, serta insole empuk untuk perjalanan jauh.",
				Foto:      "/images/products/sepatu-trekking-highcut.svg",
				Aktif:     true,
				CreatedAt: now,
			},
		},
		Orders:    []Order{},
		Sliders:   defaultSliders(),
		Campaigns: []Campaign{},
	}
}

func defaultSliders() []Slider {
	now := time.Now()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	end1 := time.Date(now.Year()+1, 12, 31, 23, 59, 59, 0, time.Local)
	end2 := time.Date(now.Year()+1, 12, 31, 23, 59, 59, 0, time.Local)
	return []Slider{
		{
			ID:          "sld-default-1",
			Judul:       "Koleksi Teleskop & Aksesoris Tactical Terbaru",
			Subjudul:    "Kualitas presisi untuk hobi menembak dan petualangan outdoor. Pengiriman cepat ke seluruh kecamatan Indonesia.",
			Badge:       "PROMO SPESIAL",
			Gambar:      "/images/sliders/banner-tactical-olive.svg",
			LinkURL:     "/#katalog",
			CTAText:     "Belanja Sekarang",
			ShowOverlay: true,
			Urutan:      1,
			Aktif:       true,
			StartAt:     &start,
			EndAt:       &end1,
			CreatedAt:   now,
			UpdatedAt:   now,
		},
		{
			ID:          "sld-default-2",
			Judul:       "Sparepart Lengkap & Pengiriman Real-Time",
			Subjudul:    "Tersedia ratusan sparepart, per misumi, mounting, dan perlengkapan lapangan siap kirim dari Jakarta Pusat.",
			Badge:       "STOK LENGKAP",
			Gambar:      "/images/sliders/banner-charcoal-gold.svg",
			LinkURL:     "/#katalog",
			CTAText:     "Lihat Katalog",
			ShowOverlay: true,
			Urutan:      2,
			Aktif:       true,
			StartAt:     &start,
			EndAt:       &end2,
			CreatedAt:   now,
			UpdatedAt:   now,
		},
	}
}

func (s *Store) saveLocked() error {
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.filePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, s.filePath)
}

// ===== USERS =====

func (s *Store) FindUserByEmail(email string) (User, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	email = strings.ToLower(strings.TrimSpace(email))
	for _, u := range s.data.Users {
		if strings.ToLower(u.Email) == email {
			return u, true
		}
	}
	return User{}, false
}

func (s *Store) FindUserByID(id string) (User, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, u := range s.data.Users {
		if u.ID == id {
			return u, true
		}
	}
	return User{}, false
}

func (s *Store) CreateUser(u User) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	email := strings.ToLower(strings.TrimSpace(u.Email))
	for _, existing := range s.data.Users {
		if strings.ToLower(existing.Email) == email {
			return fmt.Errorf("email sudah terdaftar")
		}
	}
	u.Email = email
	s.data.Users = append([]User{u}, s.data.Users...)
	return s.saveLocked()
}

func (s *Store) UpsertGoogleUser(email, nama, googleSub, avatar string) (User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	email = strings.ToLower(strings.TrimSpace(email))
	for i := range s.data.Users {
		if strings.ToLower(s.data.Users[i].Email) == email {
			if s.data.Users[i].Role == "admin" {
				return User{}, fmt.Errorf("akun ini adalah akun Admin, silakan masuk melalui Portal Admin")
			}
			if s.data.Users[i].GoogleSub == "" && googleSub != "" {
				s.data.Users[i].GoogleSub = googleSub
			}
			if avatar != "" && s.data.Users[i].Avatar == "" {
				s.data.Users[i].Avatar = avatar
			}
			_ = s.saveLocked()
			return s.data.Users[i], nil
		}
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
	s.data.Users = append([]User{newUser}, s.data.Users...)
	if err := s.saveLocked(); err != nil {
		return User{}, err
	}
	return newUser, nil
}

func (s *Store) DataDir() string {
	return filepath.Dir(s.filePath)
}

func (s *Store) UpdateUser(id string, fn func(*User) error) (User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i := range s.data.Users {
		if s.data.Users[i].ID == id {
			idx = i
			break
		}
	}
	if idx == -1 {
		return User{}, fmt.Errorf("pengguna tidak ditemukan")
	}
	candidate := s.data.Users[idx]
	if err := fn(&candidate); err != nil {
		return User{}, err
	}
	candidate.Email = strings.ToLower(strings.TrimSpace(candidate.Email))
	for i, existing := range s.data.Users {
		if i != idx && strings.ToLower(existing.Email) == candidate.Email {
			return User{}, fmt.Errorf("email sudah digunakan akun lain")
		}
	}
	s.data.Users[idx] = candidate
	if err := s.saveLocked(); err != nil {
		return User{}, err
	}
	return candidate, nil
}

func (s *Store) ListUsers() []SafeUser {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]SafeUser, 0, len(s.data.Users))
	for _, u := range s.data.Users {
		out = append(out, u.Safe())
	}
	return out
}

// ===== PRODUCTS =====

func (s *Store) ListProducts(q, kategori string) []Product {
	s.mu.RLock()
	defer s.mu.RUnlock()
	q = strings.ToLower(strings.TrimSpace(q))
	kategori = strings.ToLower(strings.TrimSpace(kategori))
	out := make([]Product, 0)
	for _, p := range s.data.Products {
		if !p.Aktif {
			continue
		}
		if kategori != "" && kategori != "semua" && strings.ToLower(p.Kategori) != kategori {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(p.Nama), q) && !strings.Contains(strings.ToLower(p.Deskripsi), q) && !strings.Contains(strings.ToLower(p.TokoNama), q) {
			continue
		}
		out = append(out, p)
	}
	return out
}

func (s *Store) GetProductBySlug(slug string) (Product, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.data.Products {
		if p.Slug == slug || p.ID == slug {
			return p, true
		}
	}
	return Product{}, false
}

func (s *Store) GetProductByID(id string) (Product, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.data.Products {
		if p.ID == id {
			return p, true
		}
	}
	return Product{}, false
}

// migrateDefaultProductPhotosLocked mengganti URL seed Unsplash lama yang tidak sesuai barang
// ke gambar lokal studio yang akurat, tanpa mengubah foto custom hasil upload/edit admin.
func (s *Store) migrateDefaultProductPhotosLocked() bool {
	legacyMap := map[string]string{
		"https://images.unsplash.com/photo-1553062407-98eeb64c6a62?auto=format&fit=crop&w=800&q=80":    "/images/products/tas-ransel-tactical-45l.svg",
		"https://images.unsplash.com/photo-1591047139829-d91aecb6caea?auto=format&fit=crop&w=800&q=80": "/images/products/jaket-windbreaker-olive.svg",
		"https://images.unsplash.com/photo-1504280390367-361c6d9f38f4?auto=format&fit=crop&w=800&q=80": "/images/products/headlamp-led-2000lm.svg",
		"https://images.unsplash.com/photo-1602143407151-7111542de6e8?auto=format&fit=crop&w=800&q=80": "/images/products/tumbler-stainless-1000ml.svg",
		"https://images.unsplash.com/photo-1523275335684-37898b6baf30?auto=format&fit=crop&w=800&q=80": "/images/products/jam-chronograph-5atm.svg",
		"https://images.unsplash.com/photo-1542291026-7eec264c27ff?auto=format&fit=crop&w=800&q=80":    "/images/products/sepatu-trekking-highcut.svg",
	}
	changed := false
	for i := range s.data.Products {
		if replacement, ok := legacyMap[strings.TrimSpace(s.data.Products[i].Foto)]; ok {
			s.data.Products[i].Foto = replacement
			changed = true
		}
	}
	return changed
}

func (s *Store) ListAllProducts() []Product {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Product, len(s.data.Products))
	copy(out, s.data.Products)
	return out
}

func (s *Store) CreateProduct(p Product) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Products = append([]Product{p}, s.data.Products...)
	return s.saveLocked()
}

func (s *Store) UpdateProduct(id string, fn func(*Product) error) (Product, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Products {
		if s.data.Products[i].ID == id {
			candidate := s.data.Products[i]
			if err := fn(&candidate); err != nil {
				return Product{}, true, err
			}
			s.data.Products[i] = candidate
			if err := s.saveLocked(); err != nil {
				return Product{}, true, err
			}
			return candidate, true, nil
		}
	}
	return Product{}, false, nil
}

func (s *Store) DeleteProduct(id string) (Product, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var deleted Product
	found := false
	filtered := make([]Product, 0, len(s.data.Products))
	for _, p := range s.data.Products {
		if p.ID == id {
			deleted = p
			found = true
			continue
		}
		filtered = append(filtered, p)
	}
	if !found {
		return Product{}, false, nil
	}
	s.data.Products = filtered
	if err := s.saveLocked(); err != nil {
		return Product{}, true, err
	}
	return deleted, true, nil
}

// ===== SETTINGS =====

func (s *Store) GetSettings() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.data.Settings
}

func (s *Store) GetPublicSettings() PublicSettings {
	st := s.GetSettings()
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
		FaviconURL:           st.FaviconURL,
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

func (s *Store) UpdateSettings(st Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Settings = st
	return s.saveLocked()
}

// ===== ORDERS =====

func (s *Store) CreateOrder(o Order) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(o.VoucherCode) != "" {
		var voucher *Voucher
		for i := range s.data.Vouchers {
			if strings.EqualFold(s.data.Vouchers[i].Code, o.VoucherCode) {
				voucher = &s.data.Vouchers[i]
				break
			}
		}
		if voucher == nil || !voucher.Active {
			return fmt.Errorf("voucher tidak lagi tersedia")
		}
		now := time.Now()
		if (voucher.StartDate != nil && now.Before(*voucher.StartDate)) || (voucher.EndDate != nil && now.After(*voucher.EndDate)) {
			return fmt.Errorf("voucher tidak aktif atau sudah kedaluwarsa")
		}
		totalUses, userUses := 0, 0
		for _, old := range s.data.Orders {
			if !strings.EqualFold(old.VoucherCode, o.VoucherCode) || old.Status == "CANCELLED" {
				continue
			}
			totalUses++
			if (o.UserID != "" && old.UserID == o.UserID) || (o.UserID == "" && strings.EqualFold(old.Buyer.Email, o.Buyer.Email)) {
				userUses++
			}
		}
		if voucher.UsageLimit > 0 && totalUses >= voucher.UsageLimit {
			return fmt.Errorf("kuota voucher sudah habis")
		}
		if voucher.PerUserLimit > 0 && userUses >= voucher.PerUserLimit {
			return fmt.Errorf("batas pemakaian voucher per pengguna sudah tercapai")
		}
		eligible, discountedTotal := int64(0), o.Subtotal-o.ProductDiscount
		for _, item := range o.Items {
			if item.Discount == 0 {
				eligible += item.Subtotal
			}
		}
		if voucher.AllowStacking {
			eligible = discountedTotal
		}
		if eligible < voucher.MinPurchase || calculateVoucherDiscount(*voucher, eligible) != o.VoucherDiscount {
			return fmt.Errorf("aturan voucher berubah; silakan hitung ulang keranjang")
		}
	}
	for _, item := range o.Items {
		for i := range s.data.Products {
			if s.data.Products[i].ID == item.ProductID {
				if s.data.Products[i].Stok >= item.Qty {
					s.data.Products[i].Stok -= item.Qty
				}
			}
		}
	}
	s.data.Orders = append([]Order{o}, s.data.Orders...)
	return s.saveLocked()
}

func (s *Store) ListOrders() []Order {
	s.mu.RLock()
	defer s.mu.RUnlock()
	origin := s.data.Settings.RajaOngkir.OriginLabel
	out := make([]Order, len(s.data.Orders))
	for i, o := range s.data.Orders {
		out[i] = ensureOrderTracking(o, origin)
	}
	return out
}

func (s *Store) ListOrdersByUser(userID, email string) []Order {
	s.mu.RLock()
	defer s.mu.RUnlock()
	origin := s.data.Settings.RajaOngkir.OriginLabel
	email = strings.ToLower(strings.TrimSpace(email))
	out := make([]Order, 0)
	for _, o := range s.data.Orders {
		if (userID != "" && o.UserID == userID) || (email != "" && strings.ToLower(o.Buyer.Email) == email) {
			out = append(out, ensureOrderTracking(o, origin))
		}
	}
	return out
}

func (s *Store) GetOrder(id string) (Order, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	origin := s.data.Settings.RajaOngkir.OriginLabel
	for _, o := range s.data.Orders {
		if o.ID == id {
			return ensureOrderTracking(o, origin), true
		}
	}
	return Order{}, false
}

func (s *Store) UpdateOrder(id string, fn func(*Order)) (Order, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	origin := s.data.Settings.RajaOngkir.OriginLabel
	for i := range s.data.Orders {
		if s.data.Orders[i].ID == id {
			if len(s.data.Orders[i].Tracking) == 0 {
				s.data.Orders[i] = ensureOrderTracking(s.data.Orders[i], origin)
			}
			fn(&s.data.Orders[i])
			s.data.Orders[i].UpdatedAt = time.Now()
			err := s.saveLocked()
			return ensureOrderTracking(s.data.Orders[i], origin), true, err
		}
	}
	return Order{}, false, nil
}

func (s *Store) ListVouchers() []Voucher {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Voucher, len(s.data.Vouchers))
	copy(out, s.data.Vouchers)
	return out
}

func (s *Store) GetVoucherByCode(code string) (Voucher, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	code = strings.ToUpper(strings.TrimSpace(code))
	for _, v := range s.data.Vouchers {
		if strings.EqualFold(v.Code, code) {
			return v, true
		}
	}
	return Voucher{}, false
}

func (s *Store) SaveVoucher(v Voucher) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Vouchers {
		if s.data.Vouchers[i].ID == v.ID || strings.EqualFold(s.data.Vouchers[i].Code, v.Code) {
			s.data.Vouchers[i] = v
			return s.saveLocked()
		}
	}
	s.data.Vouchers = append(s.data.Vouchers, v)
	return s.saveLocked()
}

func (s *Store) DriverName() string {
	return "json"
}

func (s *Store) DBStats() map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return map[string]any{
		"driver":          "json",
		"file":            s.filePath,
		"connected":       true,
		"products_count":  len(s.data.Products),
		"users_count":     len(s.data.Users),
		"orders_count":    len(s.data.Orders),
		"legacy_detected": false,
	}
}

func (s *Store) SyncFromLegacyBLW(overwrite bool) (LegacyImportReport, error) {
	return LegacyImportReport{
		LegacyDetected: false,
		Message:        "Sinkronisasi tabel blw_* hanya tersedia saat DB_DRIVER=mysql.",
	}, nil
}

func (s *Store) ListCategories() []Category {
	s.mu.RLock()
	defer s.mu.RUnlock()
	counts := map[string]int{}
	order := []string{}
	for _, p := range s.data.Products {
		if !p.Aktif {
			continue
		}
		k := strings.TrimSpace(p.Kategori)
		if k == "" {
			k = "Lainnya"
		}
		if _, ok := counts[k]; !ok {
			order = append(order, k)
		}
		counts[k]++
	}
	out := make([]Category, 0, len(order))
	for i, name := range order {
		out = append(out, Category{
			ID:    i + 1,
			Slug:  slugify(name),
			Nama:  name,
			Count: counts[name],
		})
	}
	return out
}

func (s *Store) SearchRegions(query string) ([]DestinationResult, bool) {
	return nil, false
}

// ===== SLIDERS (JSON) =====

func sortSliders(list []Slider) {
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Urutan != list[j].Urutan {
			return list[i].Urutan < list[j].Urutan
		}
		return list[i].CreatedAt.After(list[j].CreatedAt)
	})
}

func (s *Store) ListActiveSliders() []Slider {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := time.Now()
	out := make([]Slider, 0)
	for _, sl := range s.data.Sliders {
		if sl.IsLiveAt(now) {
			out = append(out, sl)
		}
	}
	sortSliders(out)
	return out
}

func (s *Store) ListAllSliders() []Slider {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Slider, len(s.data.Sliders))
	copy(out, s.data.Sliders)
	sortSliders(out)
	return out
}

func (s *Store) GetSliderByID(id string) (Slider, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, sl := range s.data.Sliders {
		if sl.ID == id {
			return sl, true
		}
	}
	return Slider{}, false
}

func (s *Store) CreateSlider(sl Slider) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Sliders = append([]Slider{sl}, s.data.Sliders...)
	return s.saveLocked()
}

func (s *Store) UpdateSlider(id string, fn func(*Slider) error) (Slider, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Sliders {
		if s.data.Sliders[i].ID == id {
			candidate := s.data.Sliders[i]
			if err := fn(&candidate); err != nil {
				return Slider{}, true, err
			}
			candidate.UpdatedAt = time.Now()
			s.data.Sliders[i] = candidate
			if err := s.saveLocked(); err != nil {
				return Slider{}, true, err
			}
			return candidate, true, nil
		}
	}
	return Slider{}, false, nil
}

func (s *Store) DeleteSlider(id string) (Slider, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var deleted Slider
	found := false
	filtered := make([]Slider, 0, len(s.data.Sliders))
	for _, sl := range s.data.Sliders {
		if sl.ID == id {
			deleted = sl
			found = true
			continue
		}
		filtered = append(filtered, sl)
	}
	if !found {
		return Slider{}, false, nil
	}
	s.data.Sliders = filtered
	if err := s.saveLocked(); err != nil {
		return Slider{}, true, err
	}
	return deleted, true, nil
}

// ===== CAMPAIGNS (JSON) =====

func (s *Store) ListCampaigns() []Campaign {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Campaign, len(s.data.Campaigns))
	copy(out, s.data.Campaigns)
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out
}

func (s *Store) GetCampaignByID(id string) (Campaign, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range s.data.Campaigns {
		if c.ID == id {
			return c, true
		}
	}
	return Campaign{}, false
}

func (s *Store) CreateCampaign(c Campaign) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Campaigns = append([]Campaign{c}, s.data.Campaigns...)
	return s.saveLocked()
}

func (s *Store) UpdateCampaign(id string, fn func(*Campaign) error) (Campaign, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Campaigns {
		if s.data.Campaigns[i].ID == id {
			candidate := s.data.Campaigns[i]
			if err := fn(&candidate); err != nil {
				return Campaign{}, true, err
			}
			candidate.UpdatedAt = time.Now()
			s.data.Campaigns[i] = candidate
			if err := s.saveLocked(); err != nil {
				return Campaign{}, true, err
			}
			return candidate, true, nil
		}
	}
	return Campaign{}, false, nil
}

func (s *Store) DeleteCampaign(id string) (Campaign, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var deleted Campaign
	found := false
	filtered := make([]Campaign, 0, len(s.data.Campaigns))
	for _, c := range s.data.Campaigns {
		if c.ID == id {
			deleted = c
			found = true
			continue
		}
		filtered = append(filtered, c)
	}
	if !found {
		return Campaign{}, false, nil
	}
	s.data.Campaigns = filtered
	if err := s.saveLocked(); err != nil {
		return Campaign{}, true, err
	}
	return deleted, true, nil
}
