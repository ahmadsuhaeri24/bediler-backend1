package handler

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// OrderBroker menyiarkan update pesanan secara real-time (SSE) ke klien yang terhubung.
type OrderBroker struct {
	mu      sync.RWMutex
	clients map[chan Order]struct{}
}

func NewOrderBroker() *OrderBroker {
	return &OrderBroker{
		clients: make(map[chan Order]struct{}),
	}
}

func (b *OrderBroker) Subscribe() (chan Order, func()) {
	ch := make(chan Order, 24)
	b.mu.Lock()
	b.clients[ch] = struct{}{}
	b.mu.Unlock()

	unsub := func() {
		b.mu.Lock()
		if _, ok := b.clients[ch]; ok {
			delete(b.clients, ch)
			close(ch)
		}
		b.mu.Unlock()
	}
	return ch, unsub
}

func (b *OrderBroker) Publish(o Order) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for ch := range b.clients {
		select {
		case ch <- o:
		default:
			// Lewati jika buffer klien penuh agar tidak memblokir server
		}
	}
}

func trackingDefaults(status string, o Order, originLabel string) (string, string, string) {
	origin := strings.TrimSpace(originLabel)
	if origin == "" {
		origin = "Gudang GoMarket"
	}
	dest := strings.TrimSpace(o.Buyer.DestinationLabel)
	if dest == "" {
		dest = "Alamat Tujuan"
	}
	courier := strings.TrimSpace(strings.TrimSpace(o.Shipping.CourierName) + " " + strings.TrimSpace(o.Shipping.Service))
	if courier == "" {
		courier = "Kurir"
	}

	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "PENDING_PAYMENT":
		return "Pesanan Dibuat",
			fmt.Sprintf("Pesanan %s berhasil dibuat. Menunggu pembayaran melalui %s.", o.ID, strings.ToUpper(o.Payment.Method)),
			""
	case "WAITING_VERIFICATION":
		return "Menunggu Verifikasi Pembayaran",
			"Konfirmasi transfer telah diterima dan sedang dicek oleh admin.",
			""
	case "PAID":
		return "Belum Di-packing",
			"Pembayaran telah lunas. Pesanan masuk antrean gudang dan menunggu proses packing.",
			origin
	case "PROCESSING":
		return "Sedang Disiapkan / Packing",
			"Tim gudang sedang menyiapkan, mengecek kelengkapan, dan mengemas pesanan Anda.",
			origin
	case "SHIPPED":
		desc := fmt.Sprintf("Paket telah diserahkan ke kurir %s dan sedang dalam pengiriman.", courier)
		if strings.TrimSpace(o.Shipping.Resi) != "" {
			desc = fmt.Sprintf("Paket telah diserahkan ke kurir %s dengan nomor resi %s.", courier, strings.TrimSpace(o.Shipping.Resi))
		}
		return "Paket Dalam Pengiriman", desc, origin
	case "DELIVERED":
		return "Terkirim ke Tujuan",
			fmt.Sprintf("Paket telah tiba di alamat tujuan (%s). Silakan periksa barang dan klik Pesanan Diterima.", dest),
			dest
	case "COMPLETED":
		return "Pesanan Diterima Customer",
			"Customer telah mengonfirmasi paket diterima dengan baik. Transaksi selesai.",
			dest
	case "CANCELLED":
		return "Pesanan Dibatalkan",
			"Pesanan telah dibatalkan.",
			""
	default:
		return "Status Pesanan Diperbarui",
			fmt.Sprintf("Status pesanan berubah menjadi %s.", status),
			""
	}
}

func appendTrackingEvent(o *Order, status, title, desc, location, actor string, originLabel string) {
	defTitle, defDesc, defLoc := trackingDefaults(status, *o, originLabel)
	if strings.TrimSpace(title) == "" {
		title = defTitle
	}
	if strings.TrimSpace(desc) == "" {
		desc = defDesc
	}
	if strings.TrimSpace(location) == "" {
		location = defLoc
	}
	if strings.TrimSpace(actor) == "" {
		actor = "system"
	}
	o.Tracking = append(o.Tracking, TrackingEvent{
		Status:      status,
		Title:       title,
		Description: desc,
		Location:    location,
		Actor:       actor,
		Timestamp:   time.Now(),
	})
}

// ensureOrderTracking mengisi riwayat tracking dasar bagi pesanan lama yang belum memiliki field tracking.
func ensureOrderTracking(o Order, originLabel string) Order {
	if len(o.Tracking) > 0 {
		out := o
		out.Tracking = make([]TrackingEvent, len(o.Tracking))
		copy(out.Tracking, o.Tracking)
		return out
	}

	created := o.CreatedAt
	if created.IsZero() {
		created = time.Now()
	}
	updated := o.UpdatedAt
	if updated.IsZero() {
		updated = created
	}

	events := []TrackingEvent{}
	add := func(st string, ts time.Time, actor string) {
		title, desc, loc := trackingDefaults(st, o, originLabel)
		events = append(events, TrackingEvent{
			Status:      st,
			Title:       title,
			Description: desc,
			Location:    loc,
			Actor:       actor,
			Timestamp:   ts,
		})
	}

	add("PENDING_PAYMENT", created, "system")

	paidTime := created
	if o.Payment.PaidAt != nil && !o.Payment.PaidAt.IsZero() {
		paidTime = *o.Payment.PaidAt
	} else if updated.After(created) {
		paidTime = updated
	}

	switch o.Status {
	case "PENDING_PAYMENT":
		// sudah ditambahkan
	case "WAITING_VERIFICATION":
		ts := updated
		if o.Payment.ManualProof != nil && !o.Payment.ManualProof.SubmittedAt.IsZero() {
			ts = o.Payment.ManualProof.SubmittedAt
		}
		add("WAITING_VERIFICATION", ts, "customer")
	case "PAID":
		add("PAID", paidTime, "system")
	case "PROCESSING":
		add("PAID", paidTime, "system")
		add("PROCESSING", updated, "admin")
	case "SHIPPED":
		add("PAID", paidTime, "system")
		add("PROCESSING", paidTime, "admin")
		add("SHIPPED", updated, "admin")
	case "DELIVERED":
		add("PAID", paidTime, "system")
		add("PROCESSING", paidTime, "admin")
		add("SHIPPED", paidTime, "admin")
		ts := updated
		if o.DeliveredAt != nil && !o.DeliveredAt.IsZero() {
			ts = *o.DeliveredAt
		}
		add("DELIVERED", ts, "courier")
	case "COMPLETED":
		add("PAID", paidTime, "system")
		add("PROCESSING", paidTime, "admin")
		add("SHIPPED", paidTime, "admin")
		ts := updated
		if o.CompletedAt != nil && !o.CompletedAt.IsZero() {
			ts = *o.CompletedAt
		}
		add("COMPLETED", ts, "customer")
	case "CANCELLED":
		add("CANCELLED", updated, "system")
	}

	o.Tracking = events
	return o
}

// SliderBroker menyiarkan daftar slider aktif secara real-time (SSE) ke frontend.
type SliderBroker struct {
	mu      sync.RWMutex
	clients map[chan []Slider]struct{}
}

func NewSliderBroker() *SliderBroker {
	return &SliderBroker{
		clients: make(map[chan []Slider]struct{}),
	}
}

func (b *SliderBroker) Subscribe() (chan []Slider, func()) {
	ch := make(chan []Slider, 16)
	b.mu.Lock()
	b.clients[ch] = struct{}{}
	b.mu.Unlock()

	unsub := func() {
		b.mu.Lock()
		if _, ok := b.clients[ch]; ok {
			delete(b.clients, ch)
			close(ch)
		}
		b.mu.Unlock()
	}
	return ch, unsub
}

func (b *SliderBroker) Publish(list []Slider) {
	snapshot := make([]Slider, len(list))
	copy(snapshot, list)
	b.mu.RLock()
	defer b.mu.RUnlock()
	for ch := range b.clients {
		select {
		case ch <- snapshot:
		default:
		}
	}
}
