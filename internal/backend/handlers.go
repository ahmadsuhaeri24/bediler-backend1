package backend

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Server struct {
	store        DataStore
	jwtSecret    string
	frontendURL  string
	broker       *OrderBroker
	sliderBroker *SliderBroker
}

func (srv *Server) broadcastOrder(o Order) {
	if srv.broker != nil {
		srv.broker.Publish(o)
	}
}

func (srv *Server) broadcastSliders() {
	if srv.sliderBroker != nil {
		srv.sliderBroker.Publish(srv.store.ListActiveSliders())
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func (srv *Server) getClaims(r *http.Request) (*TokenClaims, error) {
	token := extractBearerToken(r)
	if token == "" {
		return nil, fmt.Errorf("token tidak ditemukan")
	}
	return parseToken(token, srv.jwtSecret)
}

func (srv *Server) requireUser(r *http.Request) (*User, bool) {
	claims, err := srv.getClaims(r)
	if err != nil || claims.Role != "user" {
		return nil, false
	}
	u, ok := srv.store.FindUserByID(claims.UserID)
	if !ok || u.Role != "user" {
		return nil, false
	}
	return &u, true
}

func (srv *Server) requireAdmin(r *http.Request) (*User, bool) {
	claims, err := srv.getClaims(r)
	if err != nil || claims.Role != "admin" {
		return nil, false
	}
	u, ok := srv.store.FindUserByID(claims.UserID)
	if !ok || u.Role != "admin" {
		return nil, false
	}
	return &u, true
}

func (srv *Server) issueToken(u User) (string, error) {
	return signToken(TokenClaims{
		UserID: u.ID,
		Email:  u.Email,
		Nama:   u.Nama,
		Role:   u.Role,
		Exp:    time.Now().Add(7 * 24 * time.Hour).Unix(),
	}, srv.jwtSecret)
}

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash {
			b.WriteRune('-')
			prevDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func randomInt(min, max int64) int64 {
	n, err := rand.Int(rand.Reader, big.NewInt(max-min+1))
	if err != nil {
		return min
	}
	return min + n.Int64()
}

// ==========================================
// AUTH USER BIASA (PEMBELI) — REGISTER, LOGIN, GMAIL/GOOGLE
// ==========================================

func (srv *Server) handleUserRegister(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Nama     string `json:"nama"`
		Email    string `json:"email"`
		NoHP     string `json:"no_hp"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "Data pendaftaran tidak valid")
		return
	}
	req.Nama = strings.TrimSpace(req.Nama)
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	req.NoHP = strings.TrimSpace(req.NoHP)

	if req.Nama == "" || req.Email == "" || !strings.Contains(req.Email, "@") {
		writeError(w, 400, "Nama lengkap dan email yang valid wajib diisi")
		return
	}
	if len(req.Password) < 6 {
		writeError(w, 400, "Password minimal 6 karakter")
		return
	}

	user := User{
		ID:           fmt.Sprintf("usr-%d", time.Now().UnixMilli()),
		Nama:         req.Nama,
		Email:        req.Email,
		NoHP:         req.NoHP,
		PasswordHash: hashPassword(req.Password),
		Role:         "user",
		AuthProvider: "local",
		CreatedAt:    time.Now(),
	}
	if err := srv.store.CreateUser(user); err != nil {
		writeError(w, 409, err.Error())
		return
	}
	token, err := srv.issueToken(user)
	if err != nil {
		writeError(w, 500, "Gagal membuat sesi login")
		return
	}
	writeJSON(w, 201, map[string]any{
		"token": token,
		"user":  user.Safe(),
	})
}

func (srv *Server) handleUserLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "Format login tidak valid")
		return
	}
	user, ok := srv.store.FindUserByEmail(req.Email)
	if !ok {
		writeError(w, 401, "Email atau password salah")
		return
	}
	// Pisahkan secara ketat: Admin tidak boleh login lewat form user biasa
	if user.Role == "admin" {
		writeError(w, 403, "Akun ini adalah akun Admin. Silakan masuk melalui Portal Login Admin (/admin/login).")
		return
	}
	if user.AuthProvider == "google" && user.PasswordHash == "" {
		writeError(w, 400, "Akun ini terdaftar menggunakan Gmail/Google. Silakan klik tombol Masuk dengan Google.")
		return
	}
	if !verifyPassword(req.Password, user.PasswordHash) {
		writeError(w, 401, "Email atau password salah")
		return
	}
	token, err := srv.issueToken(user)
	if err != nil {
		writeError(w, 500, "Gagal membuat sesi login")
		return
	}
	writeJSON(w, 200, map[string]any{
		"token": token,
		"user":  user.Safe(),
	})
}

// handleGoogleLogin mendukung Google Identity Services (ID Token live) + Mode Demo Gmail saat Client ID belum diisi
func (srv *Server) handleGoogleLogin(w http.ResponseWriter, r *http.Request) {
	cfg := srv.store.GetSettings().GoogleOAuth
	if !cfg.Enabled {
		writeError(w, 403, "Login dengan Google/Gmail sedang dinonaktifkan oleh admin")
		return
	}

	var req struct {
		Credential string `json:"credential"`
		DemoEmail  string `json:"demo_email"`
		DemoName   string `json:"demo_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "Payload Google Login tidak valid")
		return
	}

	var email, nama, sub, avatar string
	mode := "live"

	if strings.TrimSpace(req.Credential) != "" {
		info, err := verifyGoogleIDToken(req.Credential, cfg.ClientID)
		if err != nil {
			writeError(w, 401, "Verifikasi Google gagal: "+err.Error())
			return
		}
		email = info.Email
		nama = info.Name
		sub = info.Sub
		avatar = info.Picture
	} else if strings.TrimSpace(cfg.ClientID) == "" && strings.TrimSpace(req.DemoEmail) != "" {
		// Mode demo lokal ketika Google Client ID belum dipasang di Admin
		mode = "demo"
		email = strings.ToLower(strings.TrimSpace(req.DemoEmail))
		if !strings.HasSuffix(email, "@gmail.com") && !strings.Contains(email, "@") {
			writeError(w, 400, "Masukkan alamat Gmail yang valid (contoh: nama@gmail.com)")
			return
		}
		nama = strings.TrimSpace(req.DemoName)
		if nama == "" {
			nama = strings.Split(email, "@")[0]
		}
		sub = "demo-google-" + email
	} else {
		writeError(w, 400, "Token Google tidak ditemukan")
		return
	}

	user, err := srv.store.UpsertGoogleUser(email, nama, sub, avatar)
	if err != nil {
		writeError(w, 403, err.Error())
		return
	}

	token, err := srv.issueToken(user)
	if err != nil {
		writeError(w, 500, "Gagal membuat sesi login")
		return
	}
	writeJSON(w, 200, map[string]any{
		"mode":  mode,
		"token": token,
		"user":  user.Safe(),
	})
}

func (srv *Server) handleUserMe(w http.ResponseWriter, r *http.Request) {
	u, ok := srv.requireUser(r)
	if !ok {
		writeError(w, 401, "Belum login sebagai pembeli")
		return
	}
	writeJSON(w, 200, u.Safe())
}

func removeLocalAvatarFile(dataDir, avatarPath string) {
	if !strings.HasPrefix(avatarPath, "/uploads/avatars/") {
		return
	}
	base := filepath.Base(avatarPath)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return
	}
	_ = os.Remove(filepath.Join(dataDir, "uploads", "avatars", base))
}

func (srv *Server) handleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	u, ok := srv.requireUser(r)
	if !ok {
		writeError(w, 401, "Silakan login terlebih dahulu")
		return
	}
	var req struct {
		Nama         string `json:"nama"`
		Email        string `json:"email"`
		NoHP         string `json:"no_hp"`
		RemoveAvatar bool   `json:"remove_avatar"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "Data profil tidak valid")
		return
	}
	req.Nama = strings.TrimSpace(req.Nama)
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	req.NoHP = strings.TrimSpace(req.NoHP)

	if req.Nama == "" {
		writeError(w, 400, "Nama lengkap wajib diisi")
		return
	}
	if req.Email == "" || !strings.Contains(req.Email, "@") {
		writeError(w, 400, "Alamat email tidak valid")
		return
	}

	oldAvatar := u.Avatar
	updated, err := srv.store.UpdateUser(u.ID, func(user *User) error {
		user.Nama = req.Nama
		user.Email = req.Email
		user.NoHP = req.NoHP
		if req.RemoveAvatar {
			user.Avatar = ""
		}
		return nil
	})
	if err != nil {
		if strings.Contains(err.Error(), "email sudah digunakan") {
			writeError(w, 409, err.Error())
			return
		}
		writeError(w, 500, "Gagal menyimpan perubahan profil")
		return
	}
	if req.RemoveAvatar && oldAvatar != "" {
		removeLocalAvatarFile(srv.store.DataDir(), oldAvatar)
	}

	token, err := srv.issueToken(updated)
	if err != nil {
		writeError(w, 500, "Gagal memperbarui sesi login")
		return
	}
	writeJSON(w, 200, map[string]any{
		"token": token,
		"user":  updated.Safe(),
	})
}

func (srv *Server) handleUploadAvatar(w http.ResponseWriter, r *http.Request) {
	u, ok := srv.requireUser(r)
	if !ok {
		writeError(w, 401, "Silakan login terlebih dahulu")
		return
	}
	const maxAvatarSize = 2 << 20 // 2 MB
	r.Body = http.MaxBytesReader(w, r.Body, maxAvatarSize+(512<<10))
	if err := r.ParseMultipartForm(maxAvatarSize); err != nil {
		writeError(w, 400, "Ukuran foto maksimal 2 MB")
		return
	}
	file, header, err := r.FormFile("avatar")
	if err != nil {
		writeError(w, 400, "File foto profil tidak ditemukan")
		return
	}
	defer file.Close()

	if header.Size > maxAvatarSize {
		writeError(w, 400, "Ukuran foto maksimal 2 MB")
		return
	}

	data, err := io.ReadAll(io.LimitReader(file, maxAvatarSize+1))
	if err != nil {
		writeError(w, 400, "Gagal membaca file foto")
		return
	}
	if len(data) == 0 {
		writeError(w, 400, "File foto tidak boleh kosong")
		return
	}
	if len(data) > maxAvatarSize {
		writeError(w, 400, "Ukuran foto maksimal 2 MB")
		return
	}

	contentType := http.DetectContentType(data)
	var ext string
	switch contentType {
	case "image/jpeg":
		ext = ".jpg"
	case "image/png":
		ext = ".png"
	default:
		writeError(w, 400, "Format foto harus JPG atau PNG")
		return
	}

	avatarDir := filepath.Join(srv.store.DataDir(), "uploads", "avatars")
	if err := os.MkdirAll(avatarDir, 0755); err != nil {
		writeError(w, 500, "Gagal menyiapkan folder penyimpanan foto")
		return
	}

	filename := fmt.Sprintf("%s-%d%s", slugify(u.ID), time.Now().UnixMilli(), ext)
	destPath := filepath.Join(avatarDir, filename)
	if err := os.WriteFile(destPath, data, 0644); err != nil {
		writeError(w, 500, "Gagal menyimpan file foto")
		return
	}

	oldAvatar := u.Avatar
	publicPath := "/uploads/avatars/" + filename
	updated, err := srv.store.UpdateUser(u.ID, func(user *User) error {
		user.Avatar = publicPath
		return nil
	})
	if err != nil {
		_ = os.Remove(destPath)
		writeError(w, 500, "Gagal memperbarui foto profil")
		return
	}
	if oldAvatar != "" && oldAvatar != publicPath {
		removeLocalAvatarFile(srv.store.DataDir(), oldAvatar)
	}

	writeJSON(w, 200, map[string]any{
		"avatar": publicPath,
		"user":   updated.Safe(),
	})
}

func (srv *Server) handleDeleteAvatar(w http.ResponseWriter, r *http.Request) {
	u, ok := srv.requireUser(r)
	if !ok {
		writeError(w, 401, "Silakan login terlebih dahulu")
		return
	}
	oldAvatar := u.Avatar
	updated, err := srv.store.UpdateUser(u.ID, func(user *User) error {
		user.Avatar = ""
		return nil
	})
	if err != nil {
		writeError(w, 500, "Gagal menghapus foto profil")
		return
	}
	removeLocalAvatarFile(srv.store.DataDir(), oldAvatar)
	writeJSON(w, 200, map[string]any{
		"user": updated.Safe(),
	})
}

func (srv *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	u, ok := srv.requireUser(r)
	if !ok {
		writeError(w, 401, "Silakan login terlebih dahulu")
		return
	}
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "Format permintaan ubah kata sandi tidak valid")
		return
	}
	if len(req.NewPassword) < 6 {
		writeError(w, 400, "Kata sandi baru minimal 6 karakter")
		return
	}
	if u.PasswordHash != "" && !verifyPassword(req.CurrentPassword, u.PasswordHash) {
		writeError(w, 400, "Kata sandi lama tidak sesuai")
		return
	}
	updated, err := srv.store.UpdateUser(u.ID, func(user *User) error {
		user.PasswordHash = hashPassword(req.NewPassword)
		return nil
	})
	if err != nil {
		writeError(w, 500, "Gagal memperbarui kata sandi")
		return
	}
	writeJSON(w, 200, map[string]any{
		"message": "Kata sandi berhasil diperbarui",
		"user":    updated.Safe(),
	})
}

func (srv *Server) handleMyOrders(w http.ResponseWriter, r *http.Request) {
	u, ok := srv.requireUser(r)
	if !ok {
		writeError(w, 401, "Silakan login terlebih dahulu")
		return
	}
	writeJSON(w, 200, srv.store.ListOrdersByUser(u.ID, u.Email))
}

// ==========================================
// AUTH ADMIN TERPISAH
// ==========================================

func (srv *Server) handleAdminLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "Format login admin tidak valid")
		return
	}
	user, ok := srv.store.FindUserByEmail(req.Email)
	if !ok || user.Role != "admin" {
		writeError(w, 401, "Kredensial admin tidak valid atau bukan akun Admin")
		return
	}
	if !verifyPassword(req.Password, user.PasswordHash) {
		writeError(w, 401, "Email atau password admin salah")
		return
	}
	token, err := srv.issueToken(user)
	if err != nil {
		writeError(w, 500, "Gagal membuat sesi admin")
		return
	}
	writeJSON(w, 200, map[string]any{
		"token": token,
		"admin": user.Safe(),
	})
}

func (srv *Server) handleAdminMe(w http.ResponseWriter, r *http.Request) {
	u, ok := srv.requireAdmin(r)
	if !ok {
		writeError(w, 401, "Sesi admin tidak valid")
		return
	}
	writeJSON(w, 200, u.Safe())
}

// ==========================================
// PUBLIC & STOREFRONT
// ==========================================

func (srv *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{
		"status":    "ok",
		"version":   "9.0.0",
		"db_driver": srv.store.DriverName(),
		"time":      time.Now().Format(time.RFC3339),
	})
}

func (srv *Server) handleListCategories(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, srv.store.ListCategories())
}

func (srv *Server) handleAdminDatabaseStatus(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	writeJSON(w, 200, srv.store.DBStats())
}

func (srv *Server) handleAdminSyncLegacyBLW(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	var req struct {
		Overwrite bool `json:"overwrite"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	report, err := srv.store.SyncFromLegacyBLW(req.Overwrite)
	if err != nil {
		writeError(w, 500, "Gagal sinkronisasi data legacy: "+err.Error())
		return
	}
	writeJSON(w, 200, report)
}

func (srv *Server) handlePublicSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, srv.store.GetPublicSettings())
}

func (srv *Server) handleListProducts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	kat := r.URL.Query().Get("kategori")
	writeJSON(w, 200, srv.store.ListProducts(q, kat))
}

func (srv *Server) handleDetailProduct(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	p, ok := srv.store.GetProductBySlug(slug)
	if !ok {
		writeError(w, 404, "Produk tidak ditemukan")
		return
	}
	writeJSON(w, 200, p)
}

// ==========================================
// RAJAONGKIR V2 (KOMERCE)
// ==========================================

func (srv *Server) handleSearchDestinations(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("search")
	cfg := srv.store.GetSettings().RajaOngkir

	// Jika API Key RajaOngkir V2 diisi, coba Live API dulu; jika gagal atau kosong, gunakan database 6.994 kecamatan MySQL (blw_kec)
	if strings.TrimSpace(cfg.APIKey) != "" {
		list, mode, err := searchRajaOngkirDestinations(cfg, q)
		if err == nil && len(list) > 0 {
			writeJSON(w, 200, map[string]any{"mode": mode, "data": list})
			return
		}
	}
	if regions, ok := srv.store.SearchRegions(q); ok {
		writeJSON(w, 200, map[string]any{"mode": "mysql-blw", "data": regions})
		return
	}
	list, mode, err := searchRajaOngkirDestinations(cfg, q)
	if err != nil {
		writeError(w, 502, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{
		"mode": mode,
		"data": list,
	})
}

func (srv *Server) handleCalculateShipping(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DestinationID string `json:"destination_id"`
		WeightGram    int    `json:"weight_gram"`
		Courier       string `json:"courier"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "Payload tidak valid")
		return
	}
	if strings.TrimSpace(req.DestinationID) == "" {
		writeError(w, 400, "Tujuan pengiriman wajib dipilih")
		return
	}
	cfg := srv.store.GetSettings().RajaOngkir
	rates, mode, err := calculateRajaOngkirCost(cfg, req.DestinationID, req.WeightGram, req.Courier)
	if err != nil && strings.TrimSpace(cfg.APIKey) != "" {
		// Fallback otomatis ke kalkulasi lokal jika API key RajaOngkir V1 lama tidak kompatibel dengan endpoint V2
		fallbackCfg := cfg
		fallbackCfg.APIKey = ""
		rates, mode, err = calculateRajaOngkirCost(fallbackCfg, req.DestinationID, req.WeightGram, req.Courier)
	}
	if err != nil {
		writeError(w, 502, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{
		"mode": mode,
		"data": rates,
	})
}

// ==========================================
// CHECKOUT & ORDERS
// ==========================================

func (srv *Server) handleCheckout(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Items []struct {
			ProductID string `json:"product_id"`
			VariantID string `json:"variant_id"`
			Qty       int    `json:"qty"`
		} `json:"items"`
		VoucherCode   string       `json:"voucher_code"`
		Buyer         BuyerInfo    `json:"buyer"`
		Shipping      ShippingInfo `json:"shipping"`
		PaymentMethod string       `json:"payment_method"`
		ManualBankID  string       `json:"manual_bank_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "Format checkout tidak valid")
		return
	}
	if len(req.Items) == 0 {
		writeError(w, 400, "Keranjang masih kosong")
		return
	}
	if strings.TrimSpace(req.Buyer.Nama) == "" || strings.TrimSpace(req.Buyer.NoHP) == "" || strings.TrimSpace(req.Buyer.Alamat) == "" {
		writeError(w, 400, "Nama, No. HP/WhatsApp, dan Alamat lengkap wajib diisi")
		return
	}
	if req.Shipping.CourierCode == "" || req.Shipping.Service == "" || req.Buyer.DestinationID == "" {
		writeError(w, 400, "Pilih tujuan dan layanan pengiriman terlebih dahulu")
		return
	}

	var loggedUserID string
	if u, ok := srv.requireUser(r); ok {
		loggedUserID = u.ID
	}

	settings := srv.store.GetSettings()
	method := strings.ToLower(strings.TrimSpace(req.PaymentMethod))
	var chosenBank *ManualBank

	switch method {
	case "midtrans":
		if !settings.Midtrans.Enabled {
			writeError(w, 400, "Pembayaran Midtrans sedang dinonaktifkan oleh admin")
			return
		}
	case "xendit":
		if !settings.Xendit.Enabled {
			writeError(w, 400, "Pembayaran Xendit sedang dinonaktifkan oleh admin")
			return
		}
	case "manual":
		if !settings.Manual.Enabled {
			writeError(w, 400, "Pembayaran transfer manual sedang dinonaktifkan oleh admin")
			return
		}
		for _, b := range settings.Manual.Banks {
			if b.Aktif && (b.ID == req.ManualBankID || req.ManualBankID == "") {
				bc := b
				chosenBank = &bc
				break
			}
		}
		if chosenBank == nil {
			writeError(w, 400, "Rekening bank tujuan manual tidak ditemukan")
			return
		}
	default:
		writeError(w, 400, "Metode pembayaran tidak dikenali")
		return
	}

	calcReq := CartCalculationRequest{
		VoucherCode: req.VoucherCode,
		BuyerEmail:  req.Buyer.Email,
		Shipping: struct {
			DestinationID string `json:"destination_id"`
			CourierCode   string `json:"courier_code"`
			Service       string `json:"service"`
		}{DestinationID: req.Buyer.DestinationID, CourierCode: req.Shipping.CourierCode, Service: req.Shipping.Service},
	}
	for _, item := range req.Items {
		calcReq.Items = append(calcReq.Items, CartInputItem{ProductID: item.ProductID, VariantID: item.VariantID, Qty: item.Qty})
	}
	pricing, err := srv.calculateCart(calcReq, loggedUserID, req.Buyer.Email)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if !pricing.ShippingVerified {
		writeError(w, 400, "Ongkir belum dapat diverifikasi. Pilih ulang layanan pengiriman.")
		return
	}
	orderItems := pricing.Items
	subtotal := pricing.Subtotal
	productDiscount := pricing.ProductDiscount
	voucherDiscount := pricing.VoucherDiscount
	req.Shipping.Cost = pricing.ShippingFee
	req.Shipping.WeightGram = pricing.ShippingWeight

	var uniqueCode int64
	if method == "manual" {
		uniqueCode = randomInt(101, 899)
	}

	orderID := fmt.Sprintf("INV-%s-%04d", time.Now().Format("20060102"), randomInt(1000, 9999))
	now := time.Now()

	order := Order{
		ID:              orderID,
		UserID:          loggedUserID,
		Status:          "PENDING_PAYMENT",
		Items:           orderItems,
		Buyer:           req.Buyer,
		Shipping:        req.Shipping,
		Subtotal:        subtotal,
		ShippingFee:     req.Shipping.Cost,
		UniqueCode:      uniqueCode,
		ProductDiscount: productDiscount,
		VoucherCode:     pricing.VoucherCode,
		VoucherDiscount: voucherDiscount,
		GrandTotal:      subtotal - productDiscount - voucherDiscount + req.Shipping.Cost + uniqueCode,
		CreatedAt:       now,
		UpdatedAt:       now,
	}

	switch method {
	case "midtrans":
		payInfo, err := createMidtransTransaction(settings.Midtrans, order)
		if err != nil {
			writeError(w, 502, "Gagal membuat transaksi Midtrans: "+err.Error())
			return
		}
		order.Payment = payInfo
	case "xendit":
		payInfo, err := createXenditInvoice(settings.Xendit, order, srv.frontendURL)
		if err != nil {
			writeError(w, 502, "Gagal membuat invoice Xendit: "+err.Error())
			return
		}
		order.Payment = payInfo
	case "manual":
		order.Payment = PaymentInfo{
			Method:      "manual",
			Status:      "UNPAID",
			GatewayMode: "manual",
			ManualBank:  chosenBank,
		}
	}

	appendTrackingEvent(&order, "PENDING_PAYMENT", "", "", "", "system", settings.RajaOngkir.OriginLabel)

	if err := srv.store.CreateOrder(order); err != nil {
		writeError(w, 500, "Gagal menyimpan pesanan")
		return
	}
	srv.broadcastOrder(order)

	writeJSON(w, 201, order)
}

func (srv *Server) handleGetOrder(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	order, ok := srv.store.GetOrder(id)
	if !ok {
		writeError(w, 404, "Pesanan tidak ditemukan")
		return
	}
	writeJSON(w, 200, order)
}

func (srv *Server) handleSubmitManualProof(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		BankAsal     string `json:"bank_asal"`
		NamaPengirim string `json:"nama_pengirim"`
		Nominal      int64  `json:"nominal"`
		Catatan      string `json:"catatan"`
		BuktiURL     string `json:"bukti_url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "Data konfirmasi tidak valid")
		return
	}
	if strings.TrimSpace(req.NamaPengirim) == "" || strings.TrimSpace(req.BankAsal) == "" {
		writeError(w, 400, "Bank asal dan nama pengirim wajib diisi")
		return
	}

	origin := srv.store.GetSettings().RajaOngkir.OriginLabel
	updated, ok, err := srv.store.UpdateOrder(id, func(o *Order) {
		o.Status = "WAITING_VERIFICATION"
		o.Payment.Status = "WAITING_VERIFICATION"
		o.Payment.ManualProof = &ManualProof{
			BankAsal:     req.BankAsal,
			NamaPengirim: req.NamaPengirim,
			Nominal:      req.Nominal,
			Catatan:      req.Catatan,
			BuktiURL:     req.BuktiURL,
			SubmittedAt:  time.Now(),
		}
		appendTrackingEvent(
			o,
			"WAITING_VERIFICATION",
			"Bukti Transfer Dikirim",
			fmt.Sprintf("Konfirmasi transfer dari %s (%s) sedang menunggu verifikasi admin.", req.NamaPengirim, req.BankAsal),
			"",
			"customer",
			origin,
		)
	})
	if !ok {
		writeError(w, 404, "Pesanan tidak ditemukan")
		return
	}
	if err != nil {
		writeError(w, 500, "Gagal menyimpan konfirmasi transfer")
		return
	}
	srv.broadcastOrder(updated)
	writeJSON(w, 200, updated)
}

func (srv *Server) handleConfirmReceived(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ord, ok := srv.store.GetOrder(id)
	if !ok {
		writeError(w, 404, "Pesanan tidak ditemukan")
		return
	}

	// Validasi kepemilikan pesanan bila pesanan terhubung ke akun user
	if ord.UserID != "" {
		claims, err := srv.getClaims(r)
		if err != nil {
			writeError(w, 401, "Silakan login untuk mengonfirmasi penerimaan pesanan")
			return
		}
		isOwner := claims.UserID == ord.UserID || strings.EqualFold(claims.Email, ord.Buyer.Email)
		if !isOwner && claims.Role != "admin" {
			writeError(w, 403, "Anda tidak memiliki akses untuk pesanan ini")
			return
		}
	}

	if ord.Status == "COMPLETED" {
		writeJSON(w, 200, ord)
		return
	}
	if ord.Status != "SHIPPED" && ord.Status != "DELIVERED" {
		writeError(w, 400, "Pesanan hanya bisa dikonfirmasi diterima setelah paket dikirim atau tiba di tujuan")
		return
	}

	var req struct {
		Catatan string `json:"catatan"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	now := time.Now()
	origin := srv.store.GetSettings().RajaOngkir.OriginLabel
	updated, _, err := srv.store.UpdateOrder(id, func(o *Order) {
		o.Status = "COMPLETED"
		if o.Payment.Status != "PAID" {
			o.Payment.Status = "PAID"
			if o.Payment.PaidAt == nil {
				o.Payment.PaidAt = &now
			}
		}
		if o.DeliveredAt == nil {
			o.DeliveredAt = &now
		}
		o.CompletedAt = &now
		desc := strings.TrimSpace(req.Catatan)
		appendTrackingEvent(o, "COMPLETED", "Pesanan Diterima Customer", desc, o.Buyer.DestinationLabel, "customer", origin)
	})
	if err != nil {
		writeError(w, 500, "Gagal mengonfirmasi penerimaan pesanan")
		return
	}
	srv.broadcastOrder(updated)
	writeJSON(w, 200, updated)
}

func (srv *Server) getClaimsFromQueryOrHeader(r *http.Request) (*TokenClaims, error) {
	token := extractBearerToken(r)
	if token == "" {
		token = strings.TrimSpace(r.URL.Query().Get("token"))
	}
	if token == "" {
		return nil, fmt.Errorf("token tidak ditemukan")
	}
	return parseToken(token, srv.jwtSecret)
}

func (srv *Server) streamOrdersSSE(w http.ResponseWriter, r *http.Request, match func(Order) bool) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, 500, "Streaming tidak didukung server")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch, unsub := srv.broker.Subscribe()
	defer unsub()

	_, _ = fmt.Fprintf(w, "event: connected\ndata: {\"status\":\"live\"}\n\n")
	flusher.Flush()

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, _ = fmt.Fprintf(w, ": ping\n\n")
			flusher.Flush()
		case ord, open := <-ch:
			if !open {
				return
			}
			if match != nil && !match(ord) {
				continue
			}
			raw, err := json.Marshal(ord)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "event: order_updated\ndata: %s\n\n", raw)
			flusher.Flush()
		}
	}
}

func (srv *Server) handleMyOrdersStream(w http.ResponseWriter, r *http.Request) {
	claims, err := srv.getClaimsFromQueryOrHeader(r)
	if err != nil || claims.Role != "user" {
		writeError(w, 401, "Sesi pembeli tidak valid")
		return
	}
	u, ok := srv.store.FindUserByID(claims.UserID)
	if !ok || u.Role != "user" {
		writeError(w, 401, "Akun pembeli tidak ditemukan")
		return
	}
	userEmail := strings.ToLower(strings.TrimSpace(u.Email))
	srv.streamOrdersSSE(w, r, func(o Order) bool {
		return o.UserID == u.ID || strings.ToLower(strings.TrimSpace(o.Buyer.Email)) == userEmail
	})
}

func (srv *Server) handleOrderDetailStream(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := srv.store.GetOrder(id); !ok {
		writeError(w, 404, "Pesanan tidak ditemukan")
		return
	}
	srv.streamOrdersSSE(w, r, func(o Order) bool {
		return o.ID == id
	})
}

func (srv *Server) handleAdminOrdersStream(w http.ResponseWriter, r *http.Request) {
	claims, err := srv.getClaimsFromQueryOrHeader(r)
	if err != nil || claims.Role != "admin" {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	u, ok := srv.store.FindUserByID(claims.UserID)
	if !ok || u.Role != "admin" {
		writeError(w, 401, "Akun admin tidak ditemukan")
		return
	}
	srv.streamOrdersSSE(w, r, nil)
}

func (srv *Server) handleSimulatePayment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ord, ok := srv.store.GetOrder(id)
	if !ok {
		writeError(w, 404, "Pesanan tidak ditemukan")
		return
	}
	if ord.Payment.GatewayMode != "demo" {
		writeError(w, 403, "Simulasi hanya tersedia untuk mode demo")
		return
	}
	now := time.Now()
	origin := srv.store.GetSettings().RajaOngkir.OriginLabel
	updated, _, err := srv.store.UpdateOrder(id, func(o *Order) {
		o.Status = "PAID"
		o.Payment.Status = "PAID"
		o.Payment.PaidAt = &now
		appendTrackingEvent(o, "PAID", "", "", "", "system", origin)
	})
	if err != nil {
		writeError(w, 500, "Gagal memperbarui status pembayaran")
		return
	}
	srv.broadcastOrder(updated)
	writeJSON(w, 200, updated)
}

// ==========================================
// WEBHOOKS
// ==========================================

func (srv *Server) handleMidtransWebhook(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		OrderID           string `json:"order_id"`
		StatusCode        string `json:"status_code"`
		GrossAmount       string `json:"gross_amount"`
		SignatureKey      string `json:"signature_key"`
		TransactionStatus string `json:"transaction_status"`
		FraudStatus       string `json:"fraud_status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, 400, "Invalid webhook payload")
		return
	}
	cfg := srv.store.GetSettings().Midtrans
	if !verifyMidtransSignature(payload.OrderID, payload.StatusCode, payload.GrossAmount, cfg.ServerKey, payload.SignatureKey) {
		writeError(w, 403, "Invalid Midtrans signature")
		return
	}
	origin := srv.store.GetSettings().RajaOngkir.OriginLabel
	updated, ok, _ := srv.store.UpdateOrder(payload.OrderID, func(o *Order) {
		now := time.Now()
		prev := o.Status
		switch payload.TransactionStatus {
		case "settlement", "capture":
			if payload.FraudStatus == "" || payload.FraudStatus == "accept" {
				o.Status = "PAID"
				o.Payment.Status = "PAID"
				o.Payment.PaidAt = &now
				if prev != "PAID" {
					appendTrackingEvent(o, "PAID", "", "", "", "system", origin)
				}
			}
		case "expire":
			o.Status = "CANCELLED"
			o.Payment.Status = "EXPIRED"
			if prev != "CANCELLED" {
				appendTrackingEvent(o, "CANCELLED", "Pembayaran Kedaluwarsa", "Batas waktu pembayaran Midtrans telah berakhir.", "", "system", origin)
			}
		case "cancel", "deny":
			o.Status = "CANCELLED"
			o.Payment.Status = "FAILED"
			if prev != "CANCELLED" {
				appendTrackingEvent(o, "CANCELLED", "Pembayaran Dibatalkan", "Transaksi Midtrans dibatalkan atau ditolak.", "", "system", origin)
			}
		}
	})
	if !ok {
		writeError(w, 404, "Order not found")
		return
	}
	srv.broadcastOrder(updated)
	writeJSON(w, 200, map[string]string{"status": "ok"})
}

func (srv *Server) handleXenditWebhook(w http.ResponseWriter, r *http.Request) {
	cfg := srv.store.GetSettings().Xendit
	if strings.TrimSpace(cfg.CallbackToken) != "" {
		if r.Header.Get("x-callback-token") != cfg.CallbackToken {
			writeError(w, 403, "Invalid Xendit callback token")
			return
		}
	}
	var payload struct {
		ExternalID string `json:"external_id"`
		Status     string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, 400, "Invalid Xendit payload")
		return
	}
	origin := srv.store.GetSettings().RajaOngkir.OriginLabel
	updated, ok, _ := srv.store.UpdateOrder(payload.ExternalID, func(o *Order) {
		now := time.Now()
		prev := o.Status
		switch strings.ToUpper(payload.Status) {
		case "PAID", "SETTLED":
			o.Status = "PAID"
			o.Payment.Status = "PAID"
			o.Payment.PaidAt = &now
			if prev != "PAID" {
				appendTrackingEvent(o, "PAID", "", "", "", "system", origin)
			}
		case "EXPIRED":
			o.Status = "CANCELLED"
			o.Payment.Status = "EXPIRED"
			if prev != "CANCELLED" {
				appendTrackingEvent(o, "CANCELLED", "Pembayaran Kedaluwarsa", "Batas waktu pembayaran Xendit telah berakhir.", "", "system", origin)
			}
		}
	})
	if !ok {
		writeError(w, 404, "Order not found")
		return
	}
	srv.broadcastOrder(updated)
	writeJSON(w, 200, map[string]string{"status": "ok"})
}

func (srv *Server) handleAdminListVouchers(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, http.StatusUnauthorized, "Akses khusus Admin")
		return
	}
	writeJSON(w, http.StatusOK, srv.store.ListVouchers())
}

func (srv *Server) handleAdminSaveVoucher(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, http.StatusUnauthorized, "Akses khusus Admin")
		return
	}
	var v Voucher
	if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
		writeError(w, http.StatusBadRequest, "Data voucher tidak valid")
		return
	}
	v.Code = strings.ToUpper(strings.TrimSpace(v.Code))
	v.Type = strings.ToUpper(strings.TrimSpace(v.Type))
	if v.Code == "" {
		writeError(w, http.StatusBadRequest, "Kode voucher wajib diisi")
		return
	}
	if v.Type != "PERCENTAGE" && v.Type != "FIXED_AMOUNT" {
		writeError(w, http.StatusBadRequest, "Tipe voucher harus PERCENTAGE atau FIXED_AMOUNT")
		return
	}
	if v.Value <= 0 || (v.Type == "PERCENTAGE" && v.Value > 100) {
		writeError(w, http.StatusBadRequest, "Nilai diskon voucher tidak valid")
		return
	}
	if v.MaxDiscount < 0 || v.MinPurchase < 0 || v.UsageLimit < 0 || v.PerUserLimit < 0 {
		writeError(w, http.StatusBadRequest, "Batas voucher tidak boleh negatif")
		return
	}
	if v.ID == "" {
		v.ID = fmt.Sprintf("vch-%d", time.Now().UnixNano())
	}
	if v.CreatedAt.IsZero() {
		v.CreatedAt = time.Now()
	}
	if err := srv.store.SaveVoucher(v); err != nil {
		writeError(w, http.StatusInternalServerError, "Gagal menyimpan voucher: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// ==========================================
// ADMIN PROTECTED ENDPOINTS
// ==========================================

func (srv *Server) handleAdminGetSettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	writeJSON(w, 200, srv.store.GetSettings())
}

func removeLocalBrandFile(dataDir, logoPath string) {
	if !strings.HasPrefix(logoPath, "/uploads/brand/") {
		return
	}
	base := filepath.Base(logoPath)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return
	}
	_ = os.Remove(filepath.Join(dataDir, "uploads", "brand", base))
}

func (srv *Server) handleAdminUpdateSettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	var st Settings
	if err := json.NewDecoder(r.Body).Decode(&st); err != nil {
		writeError(w, 400, "Format pengaturan tidak valid")
		return
	}
	oldSettings := srv.store.GetSettings()
	st.StoreName = strings.TrimSpace(st.StoreName)
	if st.StoreName == "" {
		st.StoreName = "GoMarket"
	}
	st.StoreTagline = strings.TrimSpace(st.StoreTagline)
	st.StoreLogo = strings.TrimSpace(st.StoreLogo)
	st.FaviconURL = strings.TrimSpace(st.FaviconURL)
	if st.LogoHeight < 24 || st.LogoHeight > 56 {
		st.LogoHeight = 36
	}
	if err := srv.store.UpdateSettings(st); err != nil {
		writeError(w, 500, "Gagal menyimpan pengaturan")
		return
	}
	if oldSettings.StoreLogo != "" && oldSettings.StoreLogo != st.StoreLogo {
		removeLocalBrandFile(srv.store.DataDir(), oldSettings.StoreLogo)
	}
	writeJSON(w, 200, st)
}

func (srv *Server) handleAdminUploadLogo(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	const maxLogoSize = 3 << 20 // 3 MB
	r.Body = http.MaxBytesReader(w, r.Body, maxLogoSize+(512<<10))
	if err := r.ParseMultipartForm(maxLogoSize); err != nil {
		writeError(w, 400, "Ukuran logo maksimal 3 MB")
		return
	}
	file, header, err := r.FormFile("logo")
	if err != nil {
		writeError(w, 400, "File logo tidak ditemukan")
		return
	}
	defer file.Close()

	if header.Size > maxLogoSize {
		writeError(w, 400, "Ukuran logo maksimal 3 MB")
		return
	}

	data, err := io.ReadAll(io.LimitReader(file, maxLogoSize+1))
	if err != nil {
		writeError(w, 400, "Gagal membaca file logo")
		return
	}
	if len(data) == 0 {
		writeError(w, 400, "File logo kosong")
		return
	}
	if len(data) > maxLogoSize {
		writeError(w, 400, "Ukuran logo maksimal 3 MB")
		return
	}

	contentType := http.DetectContentType(data)
	origExt := strings.ToLower(filepath.Ext(header.Filename))
	var ext string
	switch contentType {
	case "image/png":
		ext = ".png"
	case "image/jpeg":
		ext = ".jpg"
	case "image/webp":
		ext = ".webp"
	default:
		if len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
			ext = ".webp"
		} else if origExt == ".svg" || strings.Contains(strings.ToLower(string(data[:minInt(len(data), 512)])), "<svg") {
			ext = ".svg"
		} else {
			writeError(w, 400, "Format logo harus PNG, JPG, WebP, atau SVG")
			return
		}
	}

	brandDir := filepath.Join(srv.store.DataDir(), "uploads", "brand")
	if err := os.MkdirAll(brandDir, 0755); err != nil {
		writeError(w, 500, "Gagal menyiapkan folder penyimpanan logo")
		return
	}

	filename := fmt.Sprintf("logo-%d%s", time.Now().UnixMilli(), ext)
	destPath := filepath.Join(brandDir, filename)
	if err := os.WriteFile(destPath, data, 0644); err != nil {
		writeError(w, 500, "Gagal menyimpan file logo")
		return
	}

	st := srv.store.GetSettings()
	oldLogo := st.StoreLogo
	publicPath := "/uploads/brand/" + filename
	st.StoreLogo = publicPath
	if st.LogoHeight < 24 || st.LogoHeight > 56 {
		st.LogoHeight = 36
	}
	if err := srv.store.UpdateSettings(st); err != nil {
		_ = os.Remove(destPath)
		writeError(w, 500, "Gagal memperbarui pengaturan logo")
		return
	}
	if oldLogo != "" && oldLogo != publicPath {
		removeLocalBrandFile(srv.store.DataDir(), oldLogo)
	}
	writeJSON(w, 200, map[string]any{
		"logo":     publicPath,
		"settings": st,
	})
}

func (srv *Server) handleAdminUploadFavicon(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	const maxIconSize = 3 << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxIconSize+(512<<10))
	if err := r.ParseMultipartForm(maxIconSize); err != nil {
		writeError(w, 400, "Ukuran icon maksimal 3 MB")
		return
	}
	file, header, err := r.FormFile("favicon")
	if err != nil {
		writeError(w, 400, "File icon tidak ditemukan")
		return
	}
	defer file.Close()
	if header.Size > maxIconSize {
		writeError(w, 400, "Ukuran icon maksimal 3 MB")
		return
	}
	data, err := io.ReadAll(io.LimitReader(file, maxIconSize+1))
	if err != nil || len(data) == 0 || len(data) > maxIconSize {
		writeError(w, 400, "File icon kosong atau terlalu besar")
		return
	}

	contentType := http.DetectContentType(data)
	origExt := strings.ToLower(filepath.Ext(header.Filename))
	ext := ""
	switch {
	case contentType == "image/png":
		ext = ".png"
	case contentType == "image/jpeg":
		ext = ".jpg"
	case contentType == "image/webp" || (len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP"):
		ext = ".webp"
	case origExt == ".svg" || strings.Contains(strings.ToLower(string(data[:minInt(len(data), 512)])), "<svg"):
		ext = ".svg"
	case origExt == ".ico" || (len(data) >= 4 && data[0] == 0 && data[1] == 0 && data[2] == 1 && data[3] == 0):
		ext = ".ico"
	default:
		writeError(w, 400, "Format icon harus PNG, JPG, WebP, SVG, atau ICO")
		return
	}

	brandDir := filepath.Join(srv.store.DataDir(), "uploads", "brand")
	if err := os.MkdirAll(brandDir, 0755); err != nil {
		writeError(w, 500, "Gagal menyiapkan folder penyimpanan icon")
		return
	}
	filename := fmt.Sprintf("favicon-%d%s", time.Now().UnixMilli(), ext)
	destPath := filepath.Join(brandDir, filename)
	if err := os.WriteFile(destPath, data, 0644); err != nil {
		writeError(w, 500, "Gagal menyimpan icon")
		return
	}

	st := srv.store.GetSettings()
	oldIcon := st.FaviconURL
	publicPath := "/uploads/brand/" + filename
	st.FaviconURL = publicPath
	if err := srv.store.UpdateSettings(st); err != nil {
		_ = os.Remove(destPath)
		writeError(w, 500, "Gagal memperbarui pengaturan icon")
		return
	}
	if oldIcon != "" && oldIcon != publicPath {
		removeLocalBrandFile(srv.store.DataDir(), oldIcon)
	}
	writeJSON(w, 200, map[string]any{"favicon": publicPath, "settings": st})
}

func (srv *Server) handleAdminDeleteLogo(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	st := srv.store.GetSettings()
	oldLogo := st.StoreLogo
	st.StoreLogo = ""
	st.HideStoreName = false
	if err := srv.store.UpdateSettings(st); err != nil {
		writeError(w, 500, "Gagal menghapus logo")
		return
	}
	removeLocalBrandFile(srv.store.DataDir(), oldLogo)
	writeJSON(w, 200, map[string]any{
		"settings": st,
	})
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func (srv *Server) handleAdminListOrders(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	writeJSON(w, 200, srv.store.ListOrders())
}

func (srv *Server) handleAdminListUsers(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	writeJSON(w, 200, srv.store.ListUsers())
}

func (srv *Server) handleAdminUpdateOrder(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	id := r.PathValue("id")
	var req struct {
		Status        string `json:"status"`
		PaymentStatus string `json:"payment_status"`
		Resi          string `json:"resi"`
		Note          string `json:"note"`
		Location      string `json:"location"`
		TrackingTitle string `json:"tracking_title"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "Payload tidak valid")
		return
	}
	req.Status = strings.ToUpper(strings.TrimSpace(req.Status))
	req.PaymentStatus = strings.ToUpper(strings.TrimSpace(req.PaymentStatus))
	req.Resi = strings.TrimSpace(req.Resi)
	req.Note = strings.TrimSpace(req.Note)
	req.Location = strings.TrimSpace(req.Location)
	req.TrackingTitle = strings.TrimSpace(req.TrackingTitle)

	origin := srv.store.GetSettings().RajaOngkir.OriginLabel
	updated, ok, err := srv.store.UpdateOrder(id, func(o *Order) {
		now := time.Now()
		prevStatus := o.Status
		prevResi := o.Shipping.Resi

		if req.Resi != "" {
			o.Shipping.Resi = req.Resi
		}
		if req.Status != "" {
			o.Status = req.Status
		}
		if req.PaymentStatus != "" {
			o.Payment.Status = req.PaymentStatus
			if req.PaymentStatus == "PAID" && o.Payment.PaidAt == nil {
				o.Payment.PaidAt = &now
			}
		}
		// Otomatis tandai pembayaran PAID jika admin memajukan status ke tahap packing/kirim/selesai
		switch o.Status {
		case "PAID", "PROCESSING", "SHIPPED", "DELIVERED", "COMPLETED":
			if o.Payment.Status != "PAID" {
				o.Payment.Status = "PAID"
			}
			if o.Payment.PaidAt == nil {
				o.Payment.PaidAt = &now
			}
		}
		if o.Status == "DELIVERED" && o.DeliveredAt == nil {
			o.DeliveredAt = &now
		}
		if o.Status == "COMPLETED" {
			if o.DeliveredAt == nil {
				o.DeliveredAt = &now
			}
			if o.CompletedAt == nil {
				o.CompletedAt = &now
			}
		}

		statusChanged := req.Status != "" && req.Status != prevStatus
		resiChanged := req.Resi != "" && req.Resi != prevResi
		hasCustomNote := req.Note != "" || req.Location != "" || req.TrackingTitle != ""

		if statusChanged || hasCustomNote || resiChanged {
			title := req.TrackingTitle
			desc := req.Note
			actor := "admin"
			if o.Status == "DELIVERED" {
				actor = "courier"
			}
			if !statusChanged && resiChanged && title == "" {
				title = "Nomor Resi Diperbarui"
				if desc == "" {
					desc = fmt.Sprintf("Nomor resi pengiriman diperbarui menjadi %s.", o.Shipping.Resi)
				}
			} else if !statusChanged && hasCustomNote && title == "" {
				title = "Update Pengiriman"
			}
			appendTrackingEvent(o, o.Status, title, desc, req.Location, actor, origin)
		}
	})
	if !ok {
		writeError(w, 404, "Pesanan tidak ditemukan")
		return
	}
	if err != nil {
		writeError(w, 500, "Gagal memperbarui pesanan")
		return
	}
	srv.broadcastOrder(updated)
	writeJSON(w, 200, updated)
}

func removeLocalProductFile(dataDir, photoPath string) {
	if !strings.HasPrefix(photoPath, "/uploads/products/") {
		return
	}
	base := filepath.Base(photoPath)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return
	}
	_ = os.Remove(filepath.Join(dataDir, "uploads", "products", base))
}

func defaultProductPhoto(nama, kategori string) string {
	low := strings.ToLower(strings.TrimSpace(nama))
	switch {
	case strings.Contains(low, "tas") || strings.Contains(low, "ransel") || strings.Contains(low, "backpack"):
		return "/images/products/tas-ransel-tactical-45l.svg"
	case strings.Contains(low, "jaket") || strings.Contains(low, "jacket") || strings.Contains(low, "windbreaker"):
		return "/images/products/jaket-windbreaker-olive.svg"
	case strings.Contains(low, "headlamp") || strings.Contains(low, "senter") || strings.Contains(low, "lampu"):
		return "/images/products/headlamp-led-2000lm.svg"
	case strings.Contains(low, "tumbler") || strings.Contains(low, "botol") || strings.Contains(low, "thermos"):
		return "/images/products/tumbler-stainless-1000ml.svg"
	case strings.Contains(low, "jam") || strings.Contains(low, "watch") || strings.Contains(low, "arloji"):
		return "/images/products/jam-chronograph-5atm.svg"
	case strings.Contains(low, "sepatu") || strings.Contains(low, "boot") || strings.Contains(low, "trekking"):
		return "/images/products/sepatu-trekking-highcut.svg"
	}
	switch strings.ToLower(strings.TrimSpace(kategori)) {
	case "outdoor":
		return "/images/products/tas-ransel-tactical-45l.svg"
	case "apparel":
		return "/images/products/jaket-windbreaker-olive.svg"
	case "peralatan":
		return "/images/products/headlamp-led-2000lm.svg"
	case "aksesoris":
		return "/images/products/jam-chronograph-5atm.svg"
	default:
		return "/images/products/default-product.svg"
	}
}

func (srv *Server) handleAdminListProducts(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	writeJSON(w, 200, srv.store.ListAllProducts())
}

func (srv *Server) handleAdminCreateProduct(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	var req struct {
		Nama          string           `json:"nama"`
		Kategori      string           `json:"kategori"`
		Harga         int64            `json:"harga"`
		OriginalPrice int64            `json:"original_price"`
		Variants      []ProductVariant `json:"variants"`
		BeratGram     int              `json:"berat_gram"`
		Stok          int              `json:"stok"`
		TokoNama      string           `json:"toko_nama"`
		TokoKota      string           `json:"toko_kota"`
		Deskripsi     string           `json:"deskripsi"`
		Foto          string           `json:"foto"`
		Fotos         []string         `json:"fotos"`
		Aktif         *bool            `json:"aktif"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "Format produk tidak valid")
		return
	}
	req.Nama = strings.TrimSpace(req.Nama)
	req.Kategori = strings.TrimSpace(req.Kategori)
	req.TokoNama = strings.TrimSpace(req.TokoNama)
	req.TokoKota = strings.TrimSpace(req.TokoKota)
	req.Deskripsi = strings.TrimSpace(req.Deskripsi)
	req.Foto = strings.TrimSpace(req.Foto)

	if req.Nama == "" || req.Harga <= 0 {
		writeError(w, 400, "Nama dan harga produk wajib diisi dengan benar")
		return
	}
	if req.Kategori == "" {
		req.Kategori = "Outdoor"
	}
	if req.OriginalPrice < 0 || (req.OriginalPrice > 0 && req.OriginalPrice < req.Harga) {
		writeError(w, 400, "Harga normal harus 0 atau lebih besar/sama dengan harga jual")
		return
	}
	for _, variant := range req.Variants {
		if strings.TrimSpace(variant.ID) == "" || variant.Price <= 0 || (variant.OriginalPrice > 0 && variant.OriginalPrice < variant.Price) {
			writeError(w, 400, "Data varian atau harga varian tidak valid")
			return
		}
	}
	if req.BeratGram <= 0 {
		req.BeratGram = 500
	}
	if req.Stok < 0 {
		req.Stok = 0
	}
	if req.TokoNama == "" {
		req.TokoNama = srv.store.GetSettings().StoreName
	}
	if req.TokoKota == "" {
		req.TokoKota = "Jakarta Pusat"
	}
	if req.Foto == "" {
		req.Foto = defaultProductPhoto(req.Nama, req.Kategori)
	}
	aktif := true
	if req.Aktif != nil {
		aktif = *req.Aktif
	}

	p := Product{
		ID:            fmt.Sprintf("prod-%d", time.Now().UnixMilli()),
		Slug:          slugify(req.Nama) + fmt.Sprintf("-%d", randomInt(10, 99)),
		Nama:          req.Nama,
		Kategori:      req.Kategori,
		Harga:         req.Harga,
		OriginalPrice: req.OriginalPrice,
		Variants:      req.Variants,
		BeratGram:     req.BeratGram,
		Stok:          req.Stok,
		TokoNama:      req.TokoNama,
		TokoKota:      req.TokoKota,
		Deskripsi:     req.Deskripsi,
		Foto:          req.Foto,
		Fotos:         req.Fotos,
		Aktif:         aktif,
		CreatedAt:     time.Now(),
	}

	if err := srv.store.CreateProduct(p); err != nil {
		writeError(w, 500, "Gagal menyimpan produk")
		return
	}
	writeJSON(w, 201, p)
}

func (srv *Server) handleAdminUpdateProduct(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	id := r.PathValue("id")
	var req struct {
		Nama          *string           `json:"nama"`
		Kategori      *string           `json:"kategori"`
		Harga         *int64            `json:"harga"`
		OriginalPrice *int64            `json:"original_price"`
		Variants      *[]ProductVariant `json:"variants"`
		BeratGram     *int              `json:"berat_gram"`
		Stok          *int              `json:"stok"`
		TokoNama      *string           `json:"toko_nama"`
		TokoKota      *string           `json:"toko_kota"`
		Deskripsi     *string           `json:"deskripsi"`
		Foto          *string           `json:"foto"`
		Fotos         *[]string         `json:"fotos"`
		Aktif         *bool             `json:"aktif"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "Format pembaruan produk tidak valid")
		return
	}

	var oldPhoto string
	var newPhoto string
	updated, ok, err := srv.store.UpdateProduct(id, func(p *Product) error {
		oldPhoto = p.Foto
		if req.Nama != nil {
			nama := strings.TrimSpace(*req.Nama)
			if nama == "" {
				return fmt.Errorf("nama produk wajib diisi")
			}
			p.Nama = nama
		}
		if req.Kategori != nil {
			kat := strings.TrimSpace(*req.Kategori)
			if kat != "" {
				p.Kategori = kat
			}
		}
		if req.Harga != nil {
			if *req.Harga <= 0 {
				return fmt.Errorf("harga produk harus lebih dari 0")
			}
			p.Harga = *req.Harga
		}
		if req.OriginalPrice != nil {
			if *req.OriginalPrice < 0 || (*req.OriginalPrice > 0 && *req.OriginalPrice < p.Harga) {
				return fmt.Errorf("harga normal harus 0 atau lebih besar/sama dengan harga jual")
			}
			p.OriginalPrice = *req.OriginalPrice
		}
		if req.Variants != nil {
			for _, variant := range *req.Variants {
				if strings.TrimSpace(variant.ID) == "" || variant.Price <= 0 || (variant.OriginalPrice > 0 && variant.OriginalPrice < variant.Price) {
					return fmt.Errorf("data varian atau harga varian tidak valid")
				}
			}
			p.Variants = *req.Variants
		}
		if req.BeratGram != nil {
			if *req.BeratGram <= 0 {
				return fmt.Errorf("berat produk harus lebih dari 0 gram")
			}
			p.BeratGram = *req.BeratGram
		}
		if req.Stok != nil {
			if *req.Stok < 0 {
				return fmt.Errorf("stok tidak boleh negatif")
			}
			p.Stok = *req.Stok
		}
		if req.TokoNama != nil {
			toko := strings.TrimSpace(*req.TokoNama)
			if toko != "" {
				p.TokoNama = toko
			}
		}
		if req.TokoKota != nil {
			kota := strings.TrimSpace(*req.TokoKota)
			if kota != "" {
				p.TokoKota = kota
			}
		}
		if req.Deskripsi != nil {
			p.Deskripsi = strings.TrimSpace(*req.Deskripsi)
		}
		if req.Foto != nil {
			f := strings.TrimSpace(*req.Foto)
			if f == "" {
				f = defaultProductPhoto(p.Nama, p.Kategori)
			}
			p.Foto = f
		}
		if req.Aktif != nil {
			p.Aktif = *req.Aktif
		}
		if req.Fotos != nil {
			p.Fotos = *req.Fotos
		}
		newPhoto = p.Foto
		return nil
	})
	if !ok {
		writeError(w, 404, "Produk tidak ditemukan")
		return
	}
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if oldPhoto != "" && oldPhoto != newPhoto {
		removeLocalProductFile(srv.store.DataDir(), oldPhoto)
	}
	writeJSON(w, 200, updated)
}

func (srv *Server) handleAdminUploadProductImage(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	const maxProductImgSize = 5 << 20 // 5 MB
	r.Body = http.MaxBytesReader(w, r.Body, maxProductImgSize+(512<<10))
	if err := r.ParseMultipartForm(maxProductImgSize); err != nil {
		writeError(w, 400, "Ukuran foto produk maksimal 5 MB")
		return
	}
	file, header, err := r.FormFile("image")
	if err != nil {
		writeError(w, 400, "File gambar produk tidak ditemukan")
		return
	}
	defer file.Close()

	if header.Size > maxProductImgSize {
		writeError(w, 400, "Ukuran foto produk maksimal 5 MB")
		return
	}

	data, err := io.ReadAll(io.LimitReader(file, maxProductImgSize+1))
	if err != nil {
		writeError(w, 400, "Gagal membaca file gambar")
		return
	}
	if len(data) == 0 {
		writeError(w, 400, "File gambar kosong")
		return
	}
	if len(data) > maxProductImgSize {
		writeError(w, 400, "Ukuran foto produk maksimal 5 MB")
		return
	}

	contentType := http.DetectContentType(data)
	var ext string
	switch contentType {
	case "image/jpeg":
		ext = ".jpg"
	case "image/png":
		ext = ".png"
	case "image/webp":
		ext = ".webp"
	default:
		if len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
			ext = ".webp"
		} else {
			writeError(w, 400, "Format foto produk harus JPG, PNG, atau WebP")
			return
		}
	}

	prodDir := filepath.Join(srv.store.DataDir(), "uploads", "products")
	if err := os.MkdirAll(prodDir, 0755); err != nil {
		writeError(w, 500, "Gagal menyiapkan folder penyimpanan foto produk")
		return
	}

	filename := fmt.Sprintf("prod-%d-%d%s", time.Now().UnixMilli(), randomInt(100, 999), ext)
	destPath := filepath.Join(prodDir, filename)
	if err := os.WriteFile(destPath, data, 0644); err != nil {
		writeError(w, 500, "Gagal menyimpan file foto produk")
		return
	}

	publicPath := "/uploads/products/" + filename
	writeJSON(w, 200, map[string]any{
		"url": publicPath,
	})
}

func (srv *Server) handleAdminDeleteProduct(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	id := r.PathValue("id")
	deleted, ok, err := srv.store.DeleteProduct(id)
	if !ok {
		writeError(w, 404, "Produk tidak ditemukan")
		return
	}
	if err != nil {
		writeError(w, 500, "Gagal menghapus produk")
		return
	}
	removeLocalProductFile(srv.store.DataDir(), deleted.Foto)
	writeJSON(w, 200, map[string]string{"deleted": id})
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// ==========================================
// SCHEDULED PROMO SLIDERS (PUBLIC + SSE + ADMIN CRUD)
// ==========================================

func removeLocalSliderFile(dataDir, imgPath string) {
	if !strings.HasPrefix(imgPath, "/uploads/sliders/") {
		return
	}
	base := filepath.Base(imgPath)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return
	}
	_ = os.Remove(filepath.Join(dataDir, "uploads", "sliders", base))
}

func parseSliderTime(raw string, endOfDay bool) (*time.Time, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, nil
	}
	// Format tanggal saja: YYYY-MM-DD -> 00:00:00 (mulai) atau 23:59:59 (berakhir) waktu lokal
	if len(s) == 10 {
		if d, err := time.ParseInLocation("2006-01-02", s, time.Local); err == nil {
			if endOfDay {
				d = time.Date(d.Year(), d.Month(), d.Day(), 23, 59, 59, 0, time.Local)
			}
			return &d, nil
		}
	}
	// Format RFC3339 (ISO dari JS)
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		lt := t.In(time.Local)
		return &lt, nil
	}
	// Format datetime-local HTML atau MySQL
	layouts := []string{
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			if endOfDay && (layout == "2006-01-02T15:04" || layout == "2006-01-02 15:04") {
				t = t.Add(59 * time.Second)
			}
			return &t, nil
		}
	}
	return nil, fmt.Errorf("format tanggal tidak valid: %s (gunakan YYYY-MM-DD)", raw)
}

func (srv *Server) handleListActiveSliders(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, srv.store.ListActiveSliders())
}

func (srv *Server) handleSlidersStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, 500, "Streaming tidak didukung server")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch, unsub := srv.sliderBroker.Subscribe()
	defer unsub()

	_, _ = fmt.Fprintf(w, "event: connected\ndata: {\"status\":\"live\"}\n\n")
	flusher.Flush()

	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, _ = fmt.Fprintf(w, ": ping\n\n")
			flusher.Flush()
		case list, open := <-ch:
			if !open {
				return
			}
			raw, err := json.Marshal(list)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "event: sliders_updated\ndata: %s\n\n", raw)
			flusher.Flush()
		}
	}
}

func (srv *Server) handleAdminListSliders(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	writeJSON(w, 200, srv.store.ListAllSliders())
}

func (srv *Server) handleAdminCreateSlider(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	var req struct {
		Judul       string `json:"judul"`
		Subjudul    string `json:"subjudul"`
		Badge       string `json:"badge"`
		Gambar      string `json:"gambar"`
		LinkURL     string `json:"link_url"`
		CTAText     string `json:"cta_text"`
		ShowOverlay *bool  `json:"show_overlay"`
		Urutan      int    `json:"urutan"`
		Aktif       *bool  `json:"aktif"`
		StartAt     string `json:"start_at"`
		EndAt       string `json:"end_at"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "Format data slider tidak valid")
		return
	}

	req.Judul = strings.TrimSpace(req.Judul)
	req.Subjudul = strings.TrimSpace(req.Subjudul)
	req.Badge = strings.TrimSpace(req.Badge)
	req.Gambar = strings.TrimSpace(req.Gambar)
	req.LinkURL = strings.TrimSpace(req.LinkURL)
	req.CTAText = strings.TrimSpace(req.CTAText)

	if req.Gambar == "" {
		req.Gambar = "/images/sliders/banner-tactical-olive.svg"
	}
	showOverlay := true
	if req.ShowOverlay != nil {
		showOverlay = *req.ShowOverlay
	}
	if showOverlay && req.Judul == "" {
		writeError(w, 400, "Judul slider wajib diisi (atau matikan Tampilkan Teks Overlay untuk banner gambar saja)")
		return
	}

	startAt, err := parseSliderTime(req.StartAt, false)
	if err != nil {
		writeError(w, 400, "Tanggal mulai tidak valid: "+err.Error())
		return
	}
	endAt, err := parseSliderTime(req.EndAt, true)
	if err != nil {
		writeError(w, 400, "Tanggal berakhir tidak valid: "+err.Error())
		return
	}
	if startAt != nil && endAt != nil && endAt.Before(*startAt) {
		writeError(w, 400, "Tanggal berakhir tidak boleh lebih awal dari tanggal mulai")
		return
	}

	aktif := true
	if req.Aktif != nil {
		aktif = *req.Aktif
	}
	urutan := req.Urutan
	if urutan <= 0 {
		urutan = len(srv.store.ListAllSliders()) + 1
	}

	now := time.Now()
	sl := Slider{
		ID:          fmt.Sprintf("sld-%d", now.UnixMilli()),
		Judul:       req.Judul,
		Subjudul:    req.Subjudul,
		Badge:       req.Badge,
		Gambar:      req.Gambar,
		LinkURL:     req.LinkURL,
		CTAText:     req.CTAText,
		ShowOverlay: showOverlay,
		Urutan:      urutan,
		Aktif:       aktif,
		StartAt:     startAt,
		EndAt:       endAt,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	if err := srv.store.CreateSlider(sl); err != nil {
		writeError(w, 500, "Gagal menyimpan slider")
		return
	}
	srv.broadcastSliders()
	writeJSON(w, 201, sl)
}

func (srv *Server) handleAdminUpdateSlider(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	id := r.PathValue("id")
	var req struct {
		Judul       *string `json:"judul"`
		Subjudul    *string `json:"subjudul"`
		Badge       *string `json:"badge"`
		Gambar      *string `json:"gambar"`
		LinkURL     *string `json:"link_url"`
		CTAText     *string `json:"cta_text"`
		ShowOverlay *bool   `json:"show_overlay"`
		Urutan      *int    `json:"urutan"`
		Aktif       *bool   `json:"aktif"`
		StartAt     *string `json:"start_at"`
		EndAt       *string `json:"end_at"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "Format pembaruan slider tidak valid")
		return
	}

	var oldImg, newImg string
	updated, ok, err := srv.store.UpdateSlider(id, func(sl *Slider) error {
		oldImg = sl.Gambar
		if req.Judul != nil {
			sl.Judul = strings.TrimSpace(*req.Judul)
		}
		if req.Subjudul != nil {
			sl.Subjudul = strings.TrimSpace(*req.Subjudul)
		}
		if req.Badge != nil {
			sl.Badge = strings.TrimSpace(*req.Badge)
		}
		if req.Gambar != nil {
			g := strings.TrimSpace(*req.Gambar)
			if g == "" {
				g = "/images/sliders/banner-tactical-olive.svg"
			}
			sl.Gambar = g
		}
		if req.LinkURL != nil {
			sl.LinkURL = strings.TrimSpace(*req.LinkURL)
		}
		if req.CTAText != nil {
			sl.CTAText = strings.TrimSpace(*req.CTAText)
		}
		if req.ShowOverlay != nil {
			sl.ShowOverlay = *req.ShowOverlay
		}
		if req.Urutan != nil && *req.Urutan > 0 {
			sl.Urutan = *req.Urutan
		}
		if req.Aktif != nil {
			sl.Aktif = *req.Aktif
		}
		if req.StartAt != nil {
			t, err := parseSliderTime(*req.StartAt, false)
			if err != nil {
				return fmt.Errorf("tanggal mulai tidak valid: %v", err)
			}
			sl.StartAt = t
		}
		if req.EndAt != nil {
			t, err := parseSliderTime(*req.EndAt, true)
			if err != nil {
				return fmt.Errorf("tanggal berakhir tidak valid: %v", err)
			}
			sl.EndAt = t
		}
		if sl.StartAt != nil && sl.EndAt != nil && sl.EndAt.Before(*sl.StartAt) {
			return fmt.Errorf("tanggal berakhir tidak boleh lebih awal dari tanggal mulai")
		}
		newImg = sl.Gambar
		return nil
	})
	if !ok {
		writeError(w, 404, "Slider tidak ditemukan")
		return
	}
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if oldImg != "" && oldImg != newImg {
		removeLocalSliderFile(srv.store.DataDir(), oldImg)
	}
	srv.broadcastSliders()
	writeJSON(w, 200, updated)
}

func (srv *Server) handleAdminDeleteSlider(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	id := r.PathValue("id")
	deleted, ok, err := srv.store.DeleteSlider(id)
	if !ok {
		writeError(w, 404, "Slider tidak ditemukan")
		return
	}
	if err != nil {
		writeError(w, 500, "Gagal menghapus slider")
		return
	}
	removeLocalSliderFile(srv.store.DataDir(), deleted.Gambar)
	srv.broadcastSliders()
	writeJSON(w, 200, map[string]string{"deleted": id})
}

func (srv *Server) handleAdminUploadSliderImage(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	const maxSliderImgSize = 5 << 20 // 5 MB
	r.Body = http.MaxBytesReader(w, r.Body, maxSliderImgSize+(512<<10))
	if err := r.ParseMultipartForm(maxSliderImgSize); err != nil {
		writeError(w, 400, "Ukuran gambar slider maksimal 5 MB")
		return
	}
	file, header, err := r.FormFile("image")
	if err != nil {
		writeError(w, 400, "File gambar slider tidak ditemukan")
		return
	}
	defer file.Close()

	if header.Size > maxSliderImgSize {
		writeError(w, 400, "Ukuran gambar slider maksimal 5 MB")
		return
	}

	data, err := io.ReadAll(io.LimitReader(file, maxSliderImgSize+1))
	if err != nil {
		writeError(w, 400, "Gagal membaca file gambar")
		return
	}
	if len(data) == 0 {
		writeError(w, 400, "File gambar kosong")
		return
	}
	if len(data) > maxSliderImgSize {
		writeError(w, 400, "Ukuran gambar slider maksimal 5 MB")
		return
	}

	contentType := http.DetectContentType(data)
	origExt := strings.ToLower(filepath.Ext(header.Filename))
	var ext string
	switch contentType {
	case "image/jpeg":
		ext = ".jpg"
	case "image/png":
		ext = ".png"
	case "image/webp":
		ext = ".webp"
	default:
		if len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
			ext = ".webp"
		} else if origExt == ".svg" || strings.Contains(strings.ToLower(string(data[:minInt(len(data), 512)])), "<svg") {
			ext = ".svg"
		} else {
			writeError(w, 400, "Format gambar slider harus JPG, PNG, WebP, atau SVG")
			return
		}
	}

	sliderDir := filepath.Join(srv.store.DataDir(), "uploads", "sliders")
	if err := os.MkdirAll(sliderDir, 0755); err != nil {
		writeError(w, 500, "Gagal menyiapkan folder penyimpanan gambar slider")
		return
	}

	filename := fmt.Sprintf("slider-%d-%d%s", time.Now().UnixMilli(), randomInt(100, 999), ext)
	destPath := filepath.Join(sliderDir, filename)
	if err := os.WriteFile(destPath, data, 0644); err != nil {
		writeError(w, 500, "Gagal menyimpan file gambar slider")
		return
	}

	publicPath := "/uploads/sliders/" + filename
	writeJSON(w, 200, map[string]any{
		"url": publicPath,
	})
}

// ==========================================
// CAMPAIGN & BROADCAST (EMAIL COMPANY SMTP + WHATSAPP GATEWAY)
// ==========================================

func removeLocalCampaignFile(dataDir, imgPath string) {
	if !strings.HasPrefix(imgPath, "/uploads/campaigns/") {
		return
	}
	base := filepath.Base(imgPath)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return
	}
	_ = os.Remove(filepath.Join(dataDir, "uploads", "campaigns", base))
}

func (srv *Server) handleAdminListCampaigns(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	writeJSON(w, 200, srv.store.ListCampaigns())
}

func (srv *Server) handleAdminCampaignAudience(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	target := strings.TrimSpace(r.URL.Query().Get("target"))
	if target == "" {
		target = "all"
	}
	custom := r.URL.Query().Get("custom")
	list := srv.resolveCampaignAudience(target, custom)
	emailCnt := 0
	waCnt := 0
	for _, rec := range list {
		if rec.Email != "" {
			emailCnt++
		}
		if rec.Phone != "" {
			waCnt++
		}
	}
	sample := list
	if len(sample) > 10 {
		sample = sample[:10]
	}
	writeJSON(w, 200, map[string]any{
		"target":         target,
		"total_contacts": len(list),
		"email_count":    emailCnt,
		"wa_count":       waCnt,
		"sample":         sample,
	})
}

func (srv *Server) handleAdminCreateCampaign(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	var req struct {
		Judul         string `json:"judul"`
		Pesan         string `json:"pesan"`
		Channel       string `json:"channel"`
		Target        string `json:"target"`
		CustomTargets string `json:"custom_targets"`
		Gambar        string `json:"gambar"`
		LinkURL       string `json:"link_url"`
		CTAText       string `json:"cta_text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "Format data campaign tidak valid")
		return
	}
	req.Judul = strings.TrimSpace(req.Judul)
	req.Pesan = strings.TrimSpace(req.Pesan)
	req.Channel = strings.ToLower(strings.TrimSpace(req.Channel))
	req.Target = strings.ToLower(strings.TrimSpace(req.Target))

	if req.Judul == "" || req.Pesan == "" {
		writeError(w, 400, "Judul campaign dan isi pesan wajib diisi")
		return
	}
	if req.Channel != "email" && req.Channel != "whatsapp" && req.Channel != "both" {
		req.Channel = "both"
	}
	if req.Target != "all" && req.Target != "buyers" && req.Target != "non_buyers" && req.Target != "custom" {
		req.Target = "all"
	}

	now := time.Now()
	c := Campaign{
		ID:            fmt.Sprintf("cmp-%d", now.UnixMilli()),
		Judul:         req.Judul,
		Pesan:         req.Pesan,
		Channel:       req.Channel,
		Target:        req.Target,
		CustomTargets: strings.TrimSpace(req.CustomTargets),
		Gambar:        strings.TrimSpace(req.Gambar),
		LinkURL:       strings.TrimSpace(req.LinkURL),
		CTAText:       strings.TrimSpace(req.CTAText),
		Status:        "DRAFT",
		Logs:          []CampaignLog{},
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := srv.store.CreateCampaign(c); err != nil {
		writeError(w, 500, "Gagal menyimpan campaign")
		return
	}
	writeJSON(w, 201, c)
}

func (srv *Server) handleAdminUpdateCampaign(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	id := r.PathValue("id")
	var req struct {
		Judul         *string `json:"judul"`
		Pesan         *string `json:"pesan"`
		Channel       *string `json:"channel"`
		Target        *string `json:"target"`
		CustomTargets *string `json:"custom_targets"`
		Gambar        *string `json:"gambar"`
		LinkURL       *string `json:"link_url"`
		CTAText       *string `json:"cta_text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "Format pembaruan campaign tidak valid")
		return
	}

	var oldImg, newImg string
	updated, ok, err := srv.store.UpdateCampaign(id, func(c *Campaign) error {
		oldImg = c.Gambar
		if req.Judul != nil {
			j := strings.TrimSpace(*req.Judul)
			if j == "" {
				return fmt.Errorf("judul campaign wajib diisi")
			}
			c.Judul = j
		}
		if req.Pesan != nil {
			p := strings.TrimSpace(*req.Pesan)
			if p == "" {
				return fmt.Errorf("isi pesan wajib diisi")
			}
			c.Pesan = p
		}
		if req.Channel != nil {
			ch := strings.ToLower(strings.TrimSpace(*req.Channel))
			if ch == "email" || ch == "whatsapp" || ch == "both" {
				c.Channel = ch
			}
		}
		if req.Target != nil {
			tg := strings.ToLower(strings.TrimSpace(*req.Target))
			if tg == "all" || tg == "buyers" || tg == "non_buyers" || tg == "custom" {
				c.Target = tg
			}
		}
		if req.CustomTargets != nil {
			c.CustomTargets = strings.TrimSpace(*req.CustomTargets)
		}
		if req.Gambar != nil {
			c.Gambar = strings.TrimSpace(*req.Gambar)
		}
		if req.LinkURL != nil {
			c.LinkURL = strings.TrimSpace(*req.LinkURL)
		}
		if req.CTAText != nil {
			c.CTAText = strings.TrimSpace(*req.CTAText)
		}
		newImg = c.Gambar
		return nil
	})
	if !ok {
		writeError(w, 404, "Campaign tidak ditemukan")
		return
	}
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if oldImg != "" && oldImg != newImg {
		removeLocalCampaignFile(srv.store.DataDir(), oldImg)
	}
	writeJSON(w, 200, updated)
}

func (srv *Server) handleAdminDeleteCampaign(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	id := r.PathValue("id")
	deleted, ok, err := srv.store.DeleteCampaign(id)
	if !ok {
		writeError(w, 404, "Campaign tidak ditemukan")
		return
	}
	if err != nil {
		writeError(w, 500, "Gagal menghapus campaign")
		return
	}
	removeLocalCampaignFile(srv.store.DataDir(), deleted.Gambar)
	writeJSON(w, 200, map[string]string{"deleted": id})
}

func (srv *Server) handleAdminSendCampaign(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	id := r.PathValue("id")
	camp, ok := srv.store.GetCampaignByID(id)
	if !ok {
		writeError(w, 404, "Campaign tidak ditemukan")
		return
	}

	st := srv.store.GetSettings()
	wantEmail := camp.Channel == "email" || camp.Channel == "both"
	wantWA := camp.Channel == "whatsapp" || camp.Channel == "both"

	if wantEmail && (!st.SMTP.Enabled || strings.TrimSpace(st.SMTP.Host) == "") {
		if camp.Channel == "email" {
			writeError(w, 400, "Email Company (SMTP) belum aktif atau Host SMTP belum diisi. Atur di menu Integrasi & Bayar -> Email Company (SMTP).")
			return
		}
	}
	if wantWA && (!st.WAGateway.Enabled || (strings.TrimSpace(st.WAGateway.APIKey) == "" && strings.TrimSpace(st.WAGateway.DeviceID) == "")) {
		if camp.Channel == "whatsapp" {
			writeError(w, 400, "WhatsApp Gateway belum aktif atau API Key belum diisi. Atur di menu Integrasi & Bayar -> WhatsApp Gateway.")
			return
		}
	}
	if camp.Channel == "both" && !st.SMTP.Enabled && !st.WAGateway.Enabled {
		writeError(w, 400, "Aktifkan minimal salah satu channel (Email Company SMTP atau WhatsApp Gateway) di menu Integrasi & Bayar.")
		return
	}

	recipients := srv.resolveCampaignAudience(camp.Target, camp.CustomTargets)
	if len(recipients) == 0 {
		writeError(w, 400, "Tidak ada penerima yang cocok dengan target campaign ini")
		return
	}

	imgPublic := resolvePublicAssetURL(camp.Gambar, srv.frontendURL)
	linkPublic := resolvePublicAssetURL(camp.LinkURL, srv.frontendURL)

	logs := make([]CampaignLog, 0, len(recipients))
	sentEmail, failEmail, sentWA, failWA := 0, 0, 0, 0

	for _, rec := range recipients {
		personalizedMsg := renderCampaignText(camp.Pesan, rec.Name, st.StoreName)
		personalizedSubj := renderCampaignText(camp.Judul, rec.Name, st.StoreName)

		if wantEmail && rec.Email != "" {
			if !st.SMTP.Enabled || strings.TrimSpace(st.SMTP.Host) == "" {
				failEmail++
				logs = append(logs, CampaignLog{
					Recipient: rec.Email,
					Name:      rec.Name,
					Channel:   "email",
					Status:    "FAILED",
					Error:     "SMTP Email Company belum diaktifkan",
					SentAt:    time.Now(),
				})
			} else {
				htmlBody := buildCampaignEmailHTML(st.StoreName, personalizedSubj, personalizedMsg, imgPublic, camp.CTAText, linkPublic)
				if err := sendCompanySMTP(st.SMTP, rec.Email, personalizedSubj, htmlBody); err != nil {
					failEmail++
					logs = append(logs, CampaignLog{
						Recipient: rec.Email,
						Name:      rec.Name,
						Channel:   "email",
						Status:    "FAILED",
						Error:     err.Error(),
						SentAt:    time.Now(),
					})
				} else {
					sentEmail++
					logs = append(logs, CampaignLog{
						Recipient: rec.Email,
						Name:      rec.Name,
						Channel:   "email",
						Status:    "SENT",
						SentAt:    time.Now(),
					})
				}
			}
		}

		if wantWA && rec.Phone != "" {
			if !st.WAGateway.Enabled {
				failWA++
				logs = append(logs, CampaignLog{
					Recipient: rec.Phone,
					Name:      rec.Name,
					Channel:   "whatsapp",
					Status:    "FAILED",
					Error:     "WhatsApp Gateway belum diaktifkan",
					SentAt:    time.Now(),
				})
			} else {
				waText := fmt.Sprintf("*%s*\n\n%s", personalizedSubj, personalizedMsg)
				if linkPublic != "" {
					waText += "\n\n" + linkPublic
				}
				if err := sendWhatsAppGateway(st.WAGateway, rec.Phone, waText, imgPublic); err != nil {
					failWA++
					logs = append(logs, CampaignLog{
						Recipient: rec.Phone,
						Name:      rec.Name,
						Channel:   "whatsapp",
						Status:    "FAILED",
						Error:     err.Error(),
						SentAt:    time.Now(),
					})
				} else {
					sentWA++
					logs = append(logs, CampaignLog{
						Recipient: rec.Phone,
						Name:      rec.Name,
						Channel:   "whatsapp",
						Status:    "SENT",
						SentAt:    time.Now(),
					})
				}
			}
		}
	}

	totalSent := sentEmail + sentWA
	totalFail := failEmail + failWA
	finalStatus := "SENT"
	if totalSent == 0 && totalFail > 0 {
		finalStatus = "FAILED"
	} else if totalSent > 0 && totalFail > 0 {
		finalStatus = "PARTIAL"
	}

	now := time.Now()
	updated, _, err := srv.store.UpdateCampaign(id, func(c *Campaign) error {
		c.Status = finalStatus
		c.TotalTargets = len(recipients)
		c.SentEmail = sentEmail
		c.FailedEmail = failEmail
		c.SentWA = sentWA
		c.FailedWA = failWA
		c.Logs = logs
		c.LastSentAt = &now
		return nil
	})
	if err != nil {
		writeError(w, 500, "Campaign terkirim namun gagal menyimpan log: "+err.Error())
		return
	}
	writeJSON(w, 200, updated)
}

func (srv *Server) handleAdminTestCampaign(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	var req struct {
		Channel   string `json:"channel"` // "email" atau "whatsapp"
		Recipient string `json:"recipient"`
		Judul     string `json:"judul"`
		Pesan     string `json:"pesan"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "Format uji kirim tidak valid")
		return
	}
	st := srv.store.GetSettings()
	ch := strings.ToLower(strings.TrimSpace(req.Channel))
	subj := strings.TrimSpace(req.Judul)
	if subj == "" {
		subj = "Tes Koneksi Campaign " + st.StoreName
	}
	body := strings.TrimSpace(req.Pesan)
	if body == "" {
		body = fmt.Sprintf("Halo {nama}, ini adalah pesan uji coba koneksi dari %s. Konfigurasi Anda sudah terhubung dengan baik!", st.StoreName)
	}
	body = renderCampaignText(body, "Admin", st.StoreName)

	switch ch {
	case "email":
		htmlBody := buildCampaignEmailHTML(st.StoreName, subj, body, "", "Buka Toko", srv.frontendURL)
		if err := sendCompanySMTP(st.SMTP, req.Recipient, subj, htmlBody); err != nil {
			writeError(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, map[string]string{
			"message": "Email tes berhasil dikirim ke " + strings.TrimSpace(req.Recipient),
		})
	case "whatsapp":
		waText := fmt.Sprintf("*%s*\n\n%s", subj, body)
		if err := sendWhatsAppGateway(st.WAGateway, req.Recipient, waText, ""); err != nil {
			writeError(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, map[string]string{
			"message": "Pesan WhatsApp tes berhasil dikirim ke " + normalizeIndonesianPhone(req.Recipient),
		})
	default:
		writeError(w, 400, "Channel tes harus 'email' atau 'whatsapp'")
	}
}

func (srv *Server) handleAdminUploadCampaignImage(w http.ResponseWriter, r *http.Request) {
	if _, ok := srv.requireAdmin(r); !ok {
		writeError(w, 401, "Akses khusus Admin")
		return
	}
	const maxSize = 5 << 20 // 5 MB
	r.Body = http.MaxBytesReader(w, r.Body, maxSize+(512<<10))
	if err := r.ParseMultipartForm(maxSize); err != nil {
		writeError(w, 400, "Ukuran gambar campaign maksimal 5 MB")
		return
	}
	file, header, err := r.FormFile("image")
	if err != nil {
		writeError(w, 400, "File gambar tidak ditemukan")
		return
	}
	defer file.Close()

	if header.Size > maxSize {
		writeError(w, 400, "Ukuran gambar campaign maksimal 5 MB")
		return
	}
	data, err := io.ReadAll(io.LimitReader(file, maxSize+1))
	if err != nil || len(data) == 0 || len(data) > maxSize {
		writeError(w, 400, "File gambar tidak valid atau melebihi 5 MB")
		return
	}
	ct := http.DetectContentType(data)
	var ext string
	switch ct {
	case "image/jpeg":
		ext = ".jpg"
	case "image/png":
		ext = ".png"
	case "image/webp":
		ext = ".webp"
	default:
		if len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
			ext = ".webp"
		} else {
			writeError(w, 400, "Format gambar campaign harus JPG, PNG, atau WebP")
			return
		}
	}

	campDir := filepath.Join(srv.store.DataDir(), "uploads", "campaigns")
	if err := os.MkdirAll(campDir, 0755); err != nil {
		writeError(w, 500, "Gagal menyiapkan folder penyimpanan")
		return
	}
	filename := fmt.Sprintf("camp-%d-%d%s", time.Now().UnixMilli(), randomInt(100, 999), ext)
	destPath := filepath.Join(campDir, filename)
	if err := os.WriteFile(destPath, data, 0644); err != nil {
		writeError(w, 500, "Gagal menyimpan gambar")
		return
	}
	writeJSON(w, 200, map[string]any{
		"url": "/uploads/campaigns/" + filename,
	})
}
