package handler

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var (
	initOnce   sync.Once
	appHandler http.Handler
	initErr    error
)

func jsonError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "message": message})
}

func imageStorageReady() bool {
	// Belum ada adapter object-storage di source ini. Jangan pernah menyimpan upload ke /tmp.
	return false
}

func requireImageStorage(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !imageStorageReady() {
			jsonError(w, http.StatusServiceUnavailable, "Penyimpanan gambar belum dikonfigurasi. Upload gambar dinonaktifkan sementara; data toko tetap aman.")
			return
		}
		next(w, r)
	}
}

func buildApp() (http.Handler, error) {
	jwtSecret := strings.TrimSpace(os.Getenv("JWT_SECRET"))
	if jwtSecret == "" || jwtSecret == "bediler-indonesia-rahasia-sesi-lokal-2026-aman" {
		return nil, os.ErrInvalid
	}
	frontendURL := strings.TrimSpace(os.Getenv("FRONTEND_URL"))
	if frontendURL == "" {
		frontendURL = "https://demo.bedilerindonesia.com"
	}

	dbDriver := strings.ToLower(envOr("DB_DRIVER", "mysql"))
	var store DataStore
	var err error
	dataDir := envOr("DATA_DIR", filepath.Join(os.TempDir(), "bediler"))
	if dbDriver == "mysql" {
		dbHost := strings.TrimSpace(os.Getenv("DB_HOST"))
		dbPort := envOr("DB_PORT", "3306")
		dbUser := strings.TrimSpace(os.Getenv("DB_USER"))
		dbPass := os.Getenv("DB_PASS")
		dbName := strings.TrimSpace(os.Getenv("DB_NAME"))
		if dbHost == "" || dbUser == "" || dbName == "" {
			return nil, os.ErrInvalid
		}
		log.Printf("[Bediler] Menghubungkan ke MySQL %s:%s database=%s", dbHost, dbPort, dbName)
		legacyImgBase := envOr("LEGACY_IMAGE_BASE_URL", "https://bedilerindonesia.com/cdn/uploads")
		store, err = NewMySQLStore(dbHost, dbPort, dbUser, dbPass, dbName, dataDir, legacyImgBase)
		if err != nil {
			return nil, err
		}
	} else {
		return nil, os.ErrInvalid // Vercel production requires persistent MySQL; JSON storage is not supported.
	}

	srv := &Server{store: store, jwtSecret: jwtSecret, frontendURL: frontendURL, broker: NewOrderBroker(), sliderBroker: NewSliderBroker()}
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", srv.handleHealth)
	mux.HandleFunc("GET /api/settings/public", srv.handlePublicSettings)
	mux.HandleFunc("GET /api/categories", srv.handleListCategories)
	mux.HandleFunc("GET /api/products", srv.handleListProducts)
	mux.HandleFunc("GET /api/products/{slug}", srv.handleDetailProduct)
	mux.HandleFunc("GET /api/sliders", srv.handleListActiveSliders)
	mux.HandleFunc("GET /api/sliders/stream", srv.handleSlidersStream)
	mux.HandleFunc("POST /api/auth/register", srv.handleUserRegister)
	mux.HandleFunc("POST /api/auth/login", srv.handleUserLogin)
	mux.HandleFunc("POST /api/auth/google", srv.handleGoogleLogin)
	mux.HandleFunc("GET /api/auth/me", srv.handleUserMe)
	mux.HandleFunc("PUT /api/auth/profile", srv.handleUpdateProfile)
	mux.HandleFunc("POST /api/auth/profile", srv.handleUpdateProfile)
	mux.HandleFunc("POST /api/auth/profile/avatar", requireImageStorage(srv.handleUploadAvatar))
	mux.HandleFunc("DELETE /api/auth/profile/avatar", srv.handleDeleteAvatar)
	mux.HandleFunc("PUT /api/auth/password", srv.handleChangePassword)
	mux.HandleFunc("GET /api/my-orders", srv.handleMyOrders)
	mux.HandleFunc("GET /api/my-orders/stream", srv.handleMyOrdersStream)

	mux.HandleFunc("POST /api/admin/login", srv.handleAdminLogin)
	mux.HandleFunc("GET /api/admin/me", srv.handleAdminMe)
	mux.HandleFunc("GET /api/shipping/destinations", srv.handleSearchDestinations)
	mux.HandleFunc("POST /api/shipping/cost", srv.handleCalculateShipping)
	mux.HandleFunc("POST /api/cart/calculate", srv.handleCalculateCart)
	mux.HandleFunc("POST /api/checkout", srv.handleCheckout)
	mux.HandleFunc("GET /api/orders/{id}", srv.handleGetOrder)
	mux.HandleFunc("GET /api/orders/{id}/stream", srv.handleOrderDetailStream)
	mux.HandleFunc("POST /api/orders/{id}/manual-proof", srv.handleSubmitManualProof)
	mux.HandleFunc("POST /api/orders/{id}/simulate-paid", srv.handleSimulatePayment)
	mux.HandleFunc("POST /api/orders/{id}/confirm-received", srv.handleConfirmReceived)
	mux.HandleFunc("POST /api/webhooks/midtrans", srv.handleMidtransWebhook)
	mux.HandleFunc("POST /api/webhooks/xendit", srv.handleXenditWebhook)
	mux.HandleFunc("GET /api/admin/database/status", srv.handleAdminDatabaseStatus)
	mux.HandleFunc("POST /api/admin/database/sync-legacy", srv.handleAdminSyncLegacyBLW)
	mux.HandleFunc("GET /api/admin/settings", srv.handleAdminGetSettings)
	mux.HandleFunc("PUT /api/admin/settings", srv.handleAdminUpdateSettings)
	mux.HandleFunc("POST /api/admin/settings/logo", requireImageStorage(srv.handleAdminUploadLogo))
	mux.HandleFunc("POST /api/admin/settings/favicon", requireImageStorage(srv.handleAdminUploadFavicon))
	mux.HandleFunc("DELETE /api/admin/settings/logo", srv.handleAdminDeleteLogo)
	mux.HandleFunc("GET /api/admin/orders", srv.handleAdminListOrders)
	mux.HandleFunc("GET /api/admin/orders/stream", srv.handleAdminOrdersStream)
	mux.HandleFunc("PATCH /api/admin/orders/{id}", srv.handleAdminUpdateOrder)
	mux.HandleFunc("GET /api/admin/users", srv.handleAdminListUsers)
	mux.HandleFunc("GET /api/admin/products", srv.handleAdminListProducts)
	mux.HandleFunc("GET /api/admin/vouchers", srv.handleAdminListVouchers)
	mux.HandleFunc("POST /api/admin/vouchers", srv.handleAdminSaveVoucher)
	mux.HandleFunc("POST /api/admin/products", srv.handleAdminCreateProduct)
	mux.HandleFunc("PUT /api/admin/products/{id}", srv.handleAdminUpdateProduct)
	mux.HandleFunc("PATCH /api/admin/products/{id}", srv.handleAdminUpdateProduct)
	mux.HandleFunc("DELETE /api/admin/products/{id}", srv.handleAdminDeleteProduct)
	mux.HandleFunc("POST /api/admin/products/upload", requireImageStorage(srv.handleAdminUploadProductImage))
	mux.HandleFunc("GET /api/admin/sliders", srv.handleAdminListSliders)
	mux.HandleFunc("POST /api/admin/sliders", srv.handleAdminCreateSlider)
	mux.HandleFunc("PUT /api/admin/sliders/{id}", srv.handleAdminUpdateSlider)
	mux.HandleFunc("PATCH /api/admin/sliders/{id}", srv.handleAdminUpdateSlider)
	mux.HandleFunc("DELETE /api/admin/sliders/{id}", srv.handleAdminDeleteSlider)
	mux.HandleFunc("POST /api/admin/sliders/upload", requireImageStorage(srv.handleAdminUploadSliderImage))
	mux.HandleFunc("GET /api/admin/campaigns", srv.handleAdminListCampaigns)
	mux.HandleFunc("GET /api/admin/campaigns/audience", srv.handleAdminCampaignAudience)
	mux.HandleFunc("POST /api/admin/campaigns", srv.handleAdminCreateCampaign)
	mux.HandleFunc("PUT /api/admin/campaigns/{id}", srv.handleAdminUpdateCampaign)
	mux.HandleFunc("PATCH /api/admin/campaigns/{id}", srv.handleAdminUpdateCampaign)
	mux.HandleFunc("DELETE /api/admin/campaigns/{id}", srv.handleAdminDeleteCampaign)
	mux.HandleFunc("POST /api/admin/campaigns/{id}/send", srv.handleAdminSendCampaign)
	mux.HandleFunc("POST /api/admin/campaigns/test", srv.handleAdminTestCampaign)
	mux.HandleFunc("POST /api/admin/campaigns/upload", requireImageStorage(srv.handleAdminUploadCampaignImage))

	return withCORS(mux, frontendURL), nil
}

func withCORS(next http.Handler, frontendURL string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := strings.TrimRight(strings.TrimSpace(r.Header.Get("Origin")), "/")
		allowed := strings.TrimRight(frontendURL, "/")
		if origin == allowed || origin == "http://localhost:3000" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Handler is the Vercel Go Functions entry point.
func serve(w http.ResponseWriter, r *http.Request) {
	initOnce.Do(func() { appHandler, initErr = buildApp() })
	if initErr != nil {
		log.Printf("[Bediler] Inisialisasi backend gagal: %v", initErr)
		jsonError(w, http.StatusServiceUnavailable, "Backend belum siap. Periksa konfigurasi environment dan koneksi database.")
		return
	}
	appHandler.ServeHTTP(w, r)
}
