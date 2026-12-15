package handler

import "time"

type User struct {
	ID           string    `json:"id"`
	Nama         string    `json:"nama"`
	Email        string    `json:"email"`
	NoHP         string    `json:"no_hp"`
	PasswordHash string    `json:"password_hash"`
	Role         string    `json:"role"`          // "user" atau "admin"
	AuthProvider string    `json:"auth_provider"` // "local" atau "google"
	GoogleSub    string    `json:"google_sub,omitempty"`
	Avatar       string    `json:"avatar,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

type SafeUser struct {
	ID           string    `json:"id"`
	Nama         string    `json:"nama"`
	Email        string    `json:"email"`
	NoHP         string    `json:"no_hp"`
	Role         string    `json:"role"`
	AuthProvider string    `json:"auth_provider"`
	Avatar       string    `json:"avatar"`
	HasPassword  bool      `json:"has_password"`
	CreatedAt    time.Time `json:"created_at"`
}

func (u User) Safe() SafeUser {
	return SafeUser{
		ID:           u.ID,
		Nama:         u.Nama,
		Email:        u.Email,
		NoHP:         u.NoHP,
		Role:         u.Role,
		AuthProvider: u.AuthProvider,
		Avatar:       u.Avatar,
		HasPassword:  u.PasswordHash != "",
		CreatedAt:    u.CreatedAt,
	}
}

type Product struct {
	ID            string           `json:"id"`
	Slug          string           `json:"slug"`
	Nama          string           `json:"nama"`
	Kategori      string           `json:"kategori"`
	Harga         int64            `json:"harga"`
	OriginalPrice int64            `json:"original_price,omitempty"`
	Variants      []ProductVariant `json:"variants,omitempty"`
	BeratGram     int              `json:"berat_gram"`
	Stok          int              `json:"stok"`
	TokoNama      string           `json:"toko_nama"`
	TokoKota      string           `json:"toko_kota"`
	Deskripsi     string           `json:"deskripsi"`
	Foto          string           `json:"foto"`
	Fotos         []string         `json:"fotos"`
	Aktif         bool             `json:"aktif"`
	CreatedAt     time.Time        `json:"created_at"`
}

type ProductVariant struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	SKU           string `json:"sku,omitempty"`
	Price         int64  `json:"price"`
	OriginalPrice int64  `json:"original_price,omitempty"`
	Stock         int    `json:"stock,omitempty"`
}

type Voucher struct {
	ID            string     `json:"id"`
	Code          string     `json:"code"`
	Type          string     `json:"type"` // PERCENTAGE or FIXED_AMOUNT
	Value         int64      `json:"value"`
	MaxDiscount   int64      `json:"max_discount"`
	MinPurchase   int64      `json:"min_purchase"`
	UsageLimit    int        `json:"usage_limit"`
	PerUserLimit  int        `json:"per_user_limit"`
	StartDate     *time.Time `json:"start_date,omitempty"`
	EndDate       *time.Time `json:"end_date,omitempty"`
	AllowStacking bool       `json:"allow_stacking"`
	Active        bool       `json:"active"`
	CreatedAt     time.Time  `json:"created_at"`
}

type ManualBank struct {
	ID       string `json:"id"`
	Bank     string `json:"bank"`
	NoRek    string `json:"no_rek"`
	AtasNama string `json:"atas_nama"`
	Aktif    bool   `json:"aktif"`
}

type GoogleOAuthConfig struct {
	Enabled  bool   `json:"enabled"`
	ClientID string `json:"client_id"`
}

type RajaOngkirConfig struct {
	APIKey         string `json:"api_key"`
	OriginID       string `json:"origin_id"`
	OriginLabel    string `json:"origin_label"`
	ActiveCouriers string `json:"active_couriers"`
}

type MidtransConfig struct {
	Enabled      bool   `json:"enabled"`
	IsProduction bool   `json:"is_production"`
	ServerKey    string `json:"server_key"`
	ClientKey    string `json:"client_key"`
}

type XenditConfig struct {
	Enabled       bool   `json:"enabled"`
	SecretKey     string `json:"secret_key"`
	CallbackToken string `json:"callback_token"`
}

type ManualPaymentConfig struct {
	Enabled      bool         `json:"enabled"`
	Instructions string       `json:"instructions"`
	Banks        []ManualBank `json:"banks"`
}

type SMTPConfig struct {
	Enabled   bool   `json:"enabled"`
	Host      string `json:"host"`
	Port      int    `json:"port"`
	Username  string `json:"username"`
	Password  string `json:"password"`
	FromName  string `json:"from_name"`
	FromEmail string `json:"from_email"`
	UseTLS    bool   `json:"use_tls"`
}

type WAGatewayConfig struct {
	Enabled      bool   `json:"enabled"`
	Provider     string `json:"provider"` // "fonnte", "wablas", "whacenter", "custom"
	APIURL       string `json:"api_url"`
	APIKey       string `json:"api_key"`
	DeviceID     string `json:"device_id"`
	SenderNumber string `json:"sender_number"`
}

type Settings struct {
	StoreName     string              `json:"store_name"`
	StoreTagline  string              `json:"store_tagline"`
	StoreLogo     string              `json:"store_logo"`
	FaviconURL    string              `json:"favicon_url"`
	HideStoreName bool                `json:"hide_store_name"`
	LogoHeight    int                 `json:"logo_height"`
	GoogleOAuth   GoogleOAuthConfig   `json:"google_oauth"`
	RajaOngkir    RajaOngkirConfig    `json:"rajaongkir"`
	Midtrans      MidtransConfig      `json:"midtrans"`
	Xendit        XenditConfig        `json:"xendit"`
	Manual        ManualPaymentConfig `json:"manual"`
	SMTP          SMTPConfig          `json:"smtp"`
	WAGateway     WAGatewayConfig     `json:"wa_gateway"`
}

type PublicSettings struct {
	StoreName            string       `json:"store_name"`
	StoreTagline         string       `json:"store_tagline"`
	StoreLogo            string       `json:"store_logo"`
	FaviconURL           string       `json:"favicon_url"`
	HideStoreName        bool         `json:"hide_store_name"`
	LogoHeight           int          `json:"logo_height"`
	OriginLabel          string       `json:"origin_label"`
	RajaOngkirLive       bool         `json:"rajaongkir_live"`
	ActiveCouriers       []string     `json:"active_couriers"`
	GoogleLoginEnabled   bool         `json:"google_login_enabled"`
	GoogleClientID       string       `json:"google_client_id"`
	MidtransEnabled      bool         `json:"midtrans_enabled"`
	MidtransClientKey    string       `json:"midtrans_client_key"`
	MidtransIsProduction bool         `json:"midtrans_is_production"`
	XenditEnabled        bool         `json:"xendit_enabled"`
	ManualEnabled        bool         `json:"manual_enabled"`
	ManualInstructions   string       `json:"manual_instructions"`
	ManualBanks          []ManualBank `json:"manual_banks"`
}

type OrderItem struct {
	ProductID     string `json:"product_id"`
	VariantID     string `json:"variant_id,omitempty"`
	Nama          string `json:"nama"`
	Harga         int64  `json:"harga"`
	OriginalPrice int64  `json:"original_price,omitempty"`
	Discount      int64  `json:"discount,omitempty"`
	BeratGram     int    `json:"berat_gram"`
	Qty           int    `json:"qty"`
	Subtotal      int64  `json:"subtotal"`
	Foto          string `json:"foto"`
}

type BuyerInfo struct {
	Nama             string `json:"nama"`
	Email            string `json:"email"`
	NoHP             string `json:"no_hp"`
	Alamat           string `json:"alamat"`
	DestinationID    string `json:"destination_id"`
	DestinationLabel string `json:"destination_label"`
	Catatan          string `json:"catatan"`
}

type ShippingInfo struct {
	CourierCode string `json:"courier_code"`
	CourierName string `json:"courier_name"`
	Service     string `json:"service"`
	Description string `json:"description"`
	ETD         string `json:"etd"`
	Cost        int64  `json:"cost"`
	WeightGram  int    `json:"weight_gram"`
	Resi        string `json:"resi"`
}

type ManualProof struct {
	BankAsal     string    `json:"bank_asal"`
	NamaPengirim string    `json:"nama_pengirim"`
	Nominal      int64     `json:"nominal"`
	Catatan      string    `json:"catatan"`
	BuktiURL     string    `json:"bukti_url"`
	SubmittedAt  time.Time `json:"submitted_at"`
}

type PaymentInfo struct {
	Method      string       `json:"method"`       // "midtrans", "xendit", "manual"
	Status      string       `json:"status"`       // "UNPAID", "WAITING_VERIFICATION", "PAID", "EXPIRED", "FAILED"
	GatewayMode string       `json:"gateway_mode"` // "live", "sandbox", "demo", "manual"
	PaymentURL  string       `json:"payment_url,omitempty"`
	SnapToken   string       `json:"snap_token,omitempty"`
	ExternalID  string       `json:"external_id,omitempty"`
	ManualBank  *ManualBank  `json:"manual_bank,omitempty"`
	ManualProof *ManualProof `json:"manual_proof,omitempty"`
	PaidAt      *time.Time   `json:"paid_at,omitempty"`
}

type TrackingEvent struct {
	Status      string    `json:"status"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Location    string    `json:"location,omitempty"`
	Actor       string    `json:"actor"` // "system", "admin", "customer", "courier"
	Timestamp   time.Time `json:"timestamp"`
}

type Order struct {
	ID              string          `json:"id"`
	UserID          string          `json:"user_id,omitempty"`
	Status          string          `json:"status"`
	Items           []OrderItem     `json:"items"`
	Buyer           BuyerInfo       `json:"buyer"`
	Shipping        ShippingInfo    `json:"shipping"`
	Payment         PaymentInfo     `json:"payment"`
	Tracking        []TrackingEvent `json:"tracking,omitempty"`
	Subtotal        int64           `json:"subtotal"`
	ShippingFee     int64           `json:"shipping_fee"`
	UniqueCode      int64           `json:"unique_code"`
	GrandTotal      int64           `json:"grand_total"`
	ProductDiscount int64           `json:"product_discount,omitempty"`
	VoucherCode     string          `json:"voucher_code,omitempty"`
	VoucherDiscount int64           `json:"voucher_discount,omitempty"`
	DeliveredAt     *time.Time      `json:"delivered_at,omitempty"`
	CompletedAt     *time.Time      `json:"completed_at,omitempty"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
}

type Slider struct {
	ID          string     `json:"id"`
	Judul       string     `json:"judul"`
	Subjudul    string     `json:"subjudul"`
	Badge       string     `json:"badge"`
	Gambar      string     `json:"gambar"`
	LinkURL     string     `json:"link_url"`
	CTAText     string     `json:"cta_text"`
	ShowOverlay bool       `json:"show_overlay"`
	Urutan      int        `json:"urutan"`
	Aktif       bool       `json:"aktif"`
	StartAt     *time.Time `json:"start_at,omitempty"`
	EndAt       *time.Time `json:"end_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

func (s Slider) IsLiveAt(now time.Time) bool {
	if !s.Aktif {
		return false
	}
	if s.StartAt != nil && now.Before(*s.StartAt) {
		return false
	}
	if s.EndAt != nil && now.After(*s.EndAt) {
		return false
	}
	return true
}

type CampaignLog struct {
	Recipient string    `json:"recipient"`
	Name      string    `json:"name,omitempty"`
	Channel   string    `json:"channel"` // "email" atau "whatsapp"
	Status    string    `json:"status"`  // "SENT" atau "FAILED"
	Error     string    `json:"error,omitempty"`
	SentAt    time.Time `json:"sent_at"`
}

type Campaign struct {
	ID            string        `json:"id"`
	Judul         string        `json:"judul"`
	Pesan         string        `json:"pesan"`
	Channel       string        `json:"channel"`        // "email", "whatsapp", "both"
	Target        string        `json:"target"`         // "all", "buyers", "non_buyers", "custom"
	CustomTargets string        `json:"custom_targets"` // email / no WA manual dipisah koma atau baris baru
	Gambar        string        `json:"gambar"`
	LinkURL       string        `json:"link_url"`
	CTAText       string        `json:"cta_text"`
	Status        string        `json:"status"` // "DRAFT", "SENT", "PARTIAL", "FAILED"
	TotalTargets  int           `json:"total_targets"`
	SentEmail     int           `json:"sent_email"`
	FailedEmail   int           `json:"failed_email"`
	SentWA        int           `json:"sent_wa"`
	FailedWA      int           `json:"failed_wa"`
	Logs          []CampaignLog `json:"logs,omitempty"`
	LastSentAt    *time.Time    `json:"last_sent_at,omitempty"`
	CreatedAt     time.Time     `json:"created_at"`
	UpdatedAt     time.Time     `json:"updated_at"`
}

type StoreData struct {
	Users     []User     `json:"users"`
	Products  []Product  `json:"products"`
	Orders    []Order    `json:"orders"`
	Sliders   []Slider   `json:"sliders"`
	Campaigns []Campaign `json:"campaigns"`
	Vouchers  []Voucher  `json:"vouchers,omitempty"`
	Settings  Settings   `json:"settings"`
}

type Category struct {
	ID       int    `json:"id"`
	LegacyID int    `json:"legacy_id,omitempty"`
	Slug     string `json:"slug"`
	Nama     string `json:"nama"`
	Icon     string `json:"icon,omitempty"`
	Count    int    `json:"count"`
}

type LegacyImportReport struct {
	LegacyDetected     bool   `json:"legacy_detected"`
	CategoriesImported int    `json:"categories_imported"`
	ProductsImported   int    `json:"products_imported"`
	UsersImported      int    `json:"users_imported"`
	OrdersImported     int    `json:"orders_imported"`
	BanksImported      int    `json:"banks_imported"`
	SettingsImported   bool   `json:"settings_imported"`
	Message            string `json:"message"`
}
