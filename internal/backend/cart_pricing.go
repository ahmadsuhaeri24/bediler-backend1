package backend

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
)

type CartInputItem struct {
	ProductID string `json:"product_id"`
	VariantID string `json:"variant_id,omitempty"`
	Qty       int    `json:"qty"`
}

type CartCalculationRequest struct {
	Items       []CartInputItem `json:"items"`
	VoucherCode string          `json:"voucher_code,omitempty"`
	BuyerEmail  string          `json:"buyer_email,omitempty"`
	Shipping    struct {
		DestinationID string `json:"destination_id"`
		CourierCode   string `json:"courier_code"`
		Service       string `json:"service"`
	} `json:"shipping"`
}

type CartCalculation struct {
	Items            []OrderItem `json:"items"`
	Subtotal         int64       `json:"subtotal"`
	ProductDiscount  int64       `json:"product_discount"`
	DiscountedTotal  int64       `json:"discounted_subtotal"`
	VoucherCode      string      `json:"voucher_code,omitempty"`
	VoucherDiscount  int64       `json:"voucher_discount"`
	ShippingFee      int64       `json:"shipping_fee"`
	ShippingWeight   int         `json:"shipping_weight_gram"`
	GrandTotal       int64       `json:"grand_total"`
	DiscountPercent  int         `json:"discount_percent,omitempty"`
	VoucherMessage   string      `json:"voucher_message,omitempty"`
	ShippingVerified bool        `json:"shipping_verified"`
}

func calculateVoucherDiscount(v Voucher, eligibleSubtotal int64) int64 {
	if eligibleSubtotal <= 0 {
		return 0
	}
	var discount int64
	switch strings.ToUpper(strings.TrimSpace(v.Type)) {
	case "PERCENTAGE":
		discount = int64(math.Floor(float64(eligibleSubtotal) * float64(v.Value) / 100))
		if v.MaxDiscount > 0 && discount > v.MaxDiscount {
			discount = v.MaxDiscount
		}
	case "FIXED_AMOUNT":
		discount = v.Value
	default:
		return 0
	}
	if discount > eligibleSubtotal {
		discount = eligibleSubtotal
	}
	if discount < 0 {
		return 0
	}
	return discount
}

func (srv *Server) calculateCart(req CartCalculationRequest, userID, email string) (CartCalculation, error) {
	out := CartCalculation{Items: []OrderItem{}}
	if len(req.Items) == 0 {
		return out, fmt.Errorf("Keranjang masih kosong")
	}
	now := time.Now()
	var eligibleVoucherSubtotal int64
	for _, item := range req.Items {
		if item.Qty < 1 || item.Qty > 999 {
			return out, fmt.Errorf("Jumlah produk tidak valid")
		}
		prod, ok := srv.store.GetProductByID(item.ProductID)
		if !ok || !prod.Aktif {
			return out, fmt.Errorf("Produk tidak ditemukan atau tidak aktif: %s", item.ProductID)
		}
		if prod.Stok < item.Qty {
			return out, fmt.Errorf("Stok %s tersisa %d", prod.Nama, prod.Stok)
		}

		price := prod.Harga
		original := prod.OriginalPrice
		variantID := ""
		if item.VariantID != "" {
			found := false
			for _, variant := range prod.Variants {
				if variant.ID == item.VariantID {
					found = true
					variantID = variant.ID
					price = variant.Price
					original = variant.OriginalPrice
					if variant.Stock > 0 && variant.Stock < item.Qty {
						return out, fmt.Errorf("Stok varian %s tersisa %d", variant.Name, variant.Stock)
					}
					break
				}
			}
			if !found {
				return out, fmt.Errorf("Varian produk %s tidak ditemukan", prod.Nama)
			}
		}
		if price < 0 {
			return out, fmt.Errorf("Harga produk tidak valid")
		}
		if original <= 0 {
			original = price
		}
		if original < price {
			return out, fmt.Errorf("Harga normal produk %s tidak boleh lebih rendah dari harga jual", prod.Nama)
		}
		lineRegular := original * int64(item.Qty)
		linePrice := price * int64(item.Qty)
		lineDiscount := lineRegular - linePrice
		out.Subtotal += lineRegular
		out.ProductDiscount += lineDiscount
		out.ShippingWeight += prod.BeratGram * item.Qty
		out.Items = append(out.Items, OrderItem{
			ProductID: prod.ID, VariantID: variantID, Nama: prod.Nama,
			Harga: price, OriginalPrice: original, Discount: lineDiscount,
			BeratGram: prod.BeratGram, Qty: item.Qty, Subtotal: linePrice, Foto: prod.Foto,
		})
		if lineDiscount == 0 {
			eligibleVoucherSubtotal += linePrice
		}
	}
	out.DiscountedTotal = out.Subtotal - out.ProductDiscount

	code := strings.ToUpper(strings.TrimSpace(req.VoucherCode))
	if code != "" {
		v, ok := srv.store.GetVoucherByCode(code)
		if !ok || !v.Active {
			return out, fmt.Errorf("Kode voucher tidak ditemukan atau tidak aktif")
		}
		if strings.ToUpper(v.Type) != "PERCENTAGE" && strings.ToUpper(v.Type) != "FIXED_AMOUNT" {
			return out, fmt.Errorf("Tipe voucher tidak valid")
		}
		if v.Value <= 0 || (strings.EqualFold(v.Type, "PERCENTAGE") && v.Value > 100) {
			return out, fmt.Errorf("Nilai voucher tidak valid")
		}
		if v.StartDate != nil && now.Before(*v.StartDate) {
			return out, fmt.Errorf("Voucher belum mulai berlaku")
		}
		if v.EndDate != nil && now.After(*v.EndDate) {
			return out, fmt.Errorf("Voucher sudah kedaluwarsa")
		}
		if out.DiscountedTotal < v.MinPurchase {
			return out, fmt.Errorf("Minimum belanja untuk voucher ini %d", v.MinPurchase)
		}

		orders := srv.store.ListOrders()
		totalUses, userUses := 0, 0
		normalizedEmail := strings.ToLower(strings.TrimSpace(email))
		for _, order := range orders {
			if !strings.EqualFold(order.VoucherCode, code) || order.Status == "CANCELLED" {
				continue
			}
			totalUses++
			sameUser := userID != "" && order.UserID == userID
			if !sameUser && normalizedEmail != "" {
				sameUser = strings.EqualFold(strings.TrimSpace(order.Buyer.Email), normalizedEmail)
			}
			if sameUser {
				userUses++
			}
		}
		if v.UsageLimit > 0 && totalUses >= v.UsageLimit {
			return out, fmt.Errorf("Kuota voucher sudah habis")
		}
		if v.PerUserLimit > 0 && userUses >= v.PerUserLimit {
			return out, fmt.Errorf("Batas penggunaan voucher untuk akun ini sudah tercapai")
		}

		eligible := out.DiscountedTotal
		if !v.AllowStacking {
			eligible = eligibleVoucherSubtotal
		}
		if eligible < v.MinPurchase {
			return out, fmt.Errorf("Voucher tidak dapat digabung dengan produk yang sedang diskon; minimum belanja produk yang memenuhi syarat tidak tercapai")
		}
		out.VoucherDiscount = calculateVoucherDiscount(v, eligible)
		if out.VoucherDiscount <= 0 {
			return out, fmt.Errorf("Voucher tidak dapat digunakan untuk item di keranjang ini")
		}
		out.VoucherCode = code
		out.VoucherMessage = "Voucher berhasil diterapkan"
	}
	out.GrandTotal = out.DiscountedTotal - out.VoucherDiscount
	if out.Subtotal > 0 && out.ProductDiscount+out.VoucherDiscount > 0 {
		out.DiscountPercent = int(math.Round(float64(out.ProductDiscount+out.VoucherDiscount) / float64(out.Subtotal) * 100))
	}

	// Ongkir dihitung ulang oleh backend. Harga yang dikirim browser tidak pernah digunakan.
	if strings.TrimSpace(req.Shipping.DestinationID) != "" && strings.TrimSpace(req.Shipping.CourierCode) != "" && strings.TrimSpace(req.Shipping.Service) != "" {
		cfg := srv.store.GetSettings().RajaOngkir
		rates, _, err := calculateRajaOngkirCost(cfg, req.Shipping.DestinationID, out.ShippingWeight, req.Shipping.CourierCode)
		if err != nil && strings.TrimSpace(cfg.APIKey) != "" {
			fallback := cfg
			fallback.APIKey = ""
			rates, _, err = calculateRajaOngkirCost(fallback, req.Shipping.DestinationID, out.ShippingWeight, req.Shipping.CourierCode)
		}
		if err != nil {
			return out, fmt.Errorf("Gagal memverifikasi ongkir: %w", err)
		}
		found := false
		for _, rate := range rates {
			if strings.EqualFold(rate.Code, req.Shipping.CourierCode) && strings.EqualFold(rate.Service, req.Shipping.Service) {
				out.ShippingFee = rate.Cost
				out.GrandTotal += rate.Cost
				out.ShippingVerified = true
				found = true
				break
			}
		}
		if !found {
			return out, fmt.Errorf("Layanan kurir yang dipilih tidak ditemukan untuk tujuan ini")
		}
	}
	return out, nil
}

func (srv *Server) handleCalculateCart(w http.ResponseWriter, r *http.Request) {
	var req CartCalculationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Payload kalkulasi keranjang tidak valid")
		return
	}
	var userID, email string
	if user, ok := srv.requireUser(r); ok {
		userID, email = user.ID, user.Email
	} else {
		email = req.BuyerEmail
	}
	result, err := srv.calculateCart(req, userID, email)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}
