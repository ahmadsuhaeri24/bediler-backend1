package handler

type DataStore interface {
	DriverName() string
	DataDir() string
	DBStats() map[string]any
	SyncFromLegacyBLW(overwrite bool) (LegacyImportReport, error)

	// Users
	FindUserByEmail(email string) (User, bool)
	FindUserByID(id string) (User, bool)
	CreateUser(u User) error
	UpsertGoogleUser(email, nama, googleSub, avatar string) (User, error)
	UpdateUser(id string, fn func(*User) error) (User, error)
	ListUsers() []SafeUser

	// Categories & Products
	ListCategories() []Category
	ListProducts(q, kategori string) []Product
	ListAllProducts() []Product
	GetProductBySlug(slug string) (Product, bool)
	GetProductByID(id string) (Product, bool)
	CreateProduct(p Product) error
	UpdateProduct(id string, fn func(*Product) error) (Product, bool, error)
	DeleteProduct(id string) (Product, bool, error)

	// Settings
	GetSettings() Settings
	GetPublicSettings() PublicSettings
	UpdateSettings(st Settings) error

	// Promotions & vouchers
	ListVouchers() []Voucher
	GetVoucherByCode(code string) (Voucher, bool)
	SaveVoucher(v Voucher) error

	// Orders
	CreateOrder(o Order) error
	ListOrders() []Order
	ListOrdersByUser(userID, email string) []Order
	GetOrder(id string) (Order, bool)
	UpdateOrder(id string, fn func(*Order)) (Order, bool, error)

	// Sliders (Scheduled Promo Banners)
	ListActiveSliders() []Slider
	ListAllSliders() []Slider
	GetSliderByID(id string) (Slider, bool)
	CreateSlider(sl Slider) error
	UpdateSlider(id string, fn func(*Slider) error) (Slider, bool, error)
	DeleteSlider(id string) (Slider, bool, error)

	// Campaigns (Email Company SMTP + WhatsApp Gateway Broadcast)
	ListCampaigns() []Campaign
	GetCampaignByID(id string) (Campaign, bool)
	CreateCampaign(c Campaign) error
	UpdateCampaign(id string, fn func(*Campaign) error) (Campaign, bool, error)
	DeleteCampaign(id string) (Campaign, bool, error)

	// Shipping Regions (MySQL blw_kec/blw_kab/blw_prov)
	SearchRegions(query string) ([]DestinationResult, bool)
}
