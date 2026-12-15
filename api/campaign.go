package handler

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"strings"
	"time"
)

type CampaignRecipient struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Phone string `json:"phone"`
}

// normalizeIndonesianPhone mengubah format nomor HP lokal (0812-xxx / +62 812) menjadi 62812xxx
func normalizeIndonesianPhone(raw string) string {
	var digits strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	s := digits.String()
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "0") {
		s = "62" + s[1:]
	} else if strings.HasPrefix(s, "8") {
		s = "62" + s
	}
	if len(s) < 9 {
		return ""
	}
	return s
}

func renderCampaignText(template, nama, storeName string) string {
	if strings.TrimSpace(nama) == "" {
		nama = "Pelanggan"
	}
	if strings.TrimSpace(storeName) == "" {
		storeName = "Toko Kami"
	}
	out := strings.ReplaceAll(template, "{nama}", nama)
	out = strings.ReplaceAll(out, "{NAMA}", nama)
	out = strings.ReplaceAll(out, "{toko}", storeName)
	out = strings.ReplaceAll(out, "{TOKO}", storeName)
	return out
}

func resolvePublicAssetURL(raw, frontendURL string) string {
	u := strings.TrimSpace(raw)
	if u == "" {
		return ""
	}
	if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
		return u
	}
	base := strings.TrimRight(strings.TrimSpace(frontendURL), "/")
	if base == "" {
		return u
	}
	if !strings.HasPrefix(u, "/") {
		u = "/" + u
	}
	return base + u
}

func buildCampaignEmailHTML(storeName, subject, bodyText, imageURL, ctaText, linkURL string) string {
	escStore := html.EscapeString(storeName)
	escSubj := html.EscapeString(subject)
	escBody := strings.ReplaceAll(html.EscapeString(bodyText), "\n", "<br/>")

	imgBlock := ""
	if strings.HasPrefix(imageURL, "http://") || strings.HasPrefix(imageURL, "https://") {
		imgBlock = fmt.Sprintf(
			`<div style="margin:0 0 20px 0;"><img src="%s" alt="%s" style="width:100%%;max-height:280px;object-fit:cover;border-radius:12px;display:block;"/></div>`,
			html.EscapeString(imageURL), escSubj,
		)
	}

	ctaBlock := ""
	if strings.TrimSpace(linkURL) != "" {
		label := strings.TrimSpace(ctaText)
		if label == "" {
			label = "Lihat Promo Sekarang"
		}
		ctaBlock = fmt.Sprintf(
			`<div style="margin-top:24px;"><a href="%s" style="display:inline-block;background:#00aa13;color:#ffffff;text-decoration:none;font-weight:700;padding:12px 24px;border-radius:999px;font-size:14px;">%s &rarr;</a></div>`,
			html.EscapeString(linkURL), html.EscapeString(label),
		)
	}

	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="id">
<head><meta charset="UTF-8"><meta name="viewport" content="width=device-width,initial-scale=1.0"></head>
<body style="margin:0;padding:24px;background:#f3f5f7;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,sans-serif;color:#1c1d1d;">
  <div style="max-width:600px;margin:0 auto;background:#ffffff;border-radius:18px;overflow:hidden;border:1px solid #e5e7eb;">
    <div style="background:linear-gradient(135deg,#121a16 0%%,#1f3526 100%%);padding:20px 26px;color:#ffffff;">
      <div style="font-size:18px;font-weight:800;letter-spacing:-0.02em;">%s</div>
      <div style="font-size:12px;color:#a7d7b3;margin-top:2px;">Info Promo &amp; Penawaran Resmi</div>
    </div>
    <div style="padding:26px;">
      %s
      <h2 style="margin:0 0 12px 0;font-size:20px;line-height:1.3;color:#101820;">%s</h2>
      <div style="font-size:14px;line-height:1.65;color:#374151;">%s</div>
      %s
    </div>
    <div style="padding:16px 26px;background:#f8f9fa;border-top:1px solid #eef0f2;font-size:12px;color:#6b7280;">
      &copy; %d %s &bull; Email ini dikirim secara resmi kepada pelanggan terdaftar.
    </div>
  </div>
</body>
</html>`, escStore, imgBlock, escSubj, escBody, ctaBlock, time.Now().Year(), escStore)
}

// sendCompanySMTP mengirimkan email HTML menggunakan server SMTP perusahaan (mendukung Port 465 SSL/TLS & Port 587 STARTTLS)
func sendCompanySMTP(cfg SMTPConfig, toEmail, subject, htmlBody string) error {
	host := strings.TrimSpace(cfg.Host)
	if host == "" {
		return fmt.Errorf("SMTP Host belum diisi di Pengaturan Email Company")
	}
	port := cfg.Port
	if port <= 0 {
		if cfg.UseTLS {
			port = 465
		} else {
			port = 587
		}
	}
	fromEmail := strings.TrimSpace(cfg.FromEmail)
	if fromEmail == "" {
		fromEmail = strings.TrimSpace(cfg.Username)
	}
	if fromEmail == "" {
		return fmt.Errorf("Email Pengirim (From Email) belum diisi")
	}
	fromName := strings.TrimSpace(cfg.FromName)
	if fromName == "" {
		fromName = "BEDILER INDONESIA"
	}

	toEmail = strings.TrimSpace(toEmail)
	if toEmail == "" || !strings.Contains(toEmail, "@") {
		return fmt.Errorf("alamat email tujuan tidak valid")
	}

	cleanSubj := strings.NewReplacer("\r", "", "\n", " ").Replace(subject)
	cleanFromName := strings.NewReplacer("\r", "", "\n", " ", "\"", "").Replace(fromName)

	var msg bytes.Buffer
	msg.WriteString(fmt.Sprintf("From: \"%s\" <%s>\r\n", cleanFromName, fromEmail))
	msg.WriteString(fmt.Sprintf("To: %s\r\n", toEmail))
	msg.WriteString(fmt.Sprintf("Subject: %s\r\n", cleanSubj))
	msg.WriteString("MIME-Version: 1.0\r\n")
	msg.WriteString("Content-Type: text/html; charset=\"UTF-8\"\r\n")
	msg.WriteString("\r\n")
	msg.WriteString(htmlBody)

	addr := fmt.Sprintf("%s:%d", host, port)
	tlsCfg := &tls.Config{ServerName: host}

	var client *smtp.Client
	var err error

	if port == 465 || cfg.UseTLS {
		dialer := &net.Dialer{Timeout: 12 * time.Second}
		conn, dErr := tls.DialWithDialer(dialer, "tcp", addr, tlsCfg)
		if dErr != nil {
			return fmt.Errorf("gagal koneksi SSL/TLS ke %s: %v", addr, dErr)
		}
		client, err = smtp.NewClient(conn, host)
		if err != nil {
			_ = conn.Close()
			return fmt.Errorf("gagal inisialisasi SMTP TLS: %v", err)
		}
	} else {
		conn, dErr := net.DialTimeout("tcp", addr, 12*time.Second)
		if dErr != nil {
			return fmt.Errorf("gagal koneksi ke SMTP %s: %v", addr, dErr)
		}
		client, err = smtp.NewClient(conn, host)
		if err != nil {
			_ = conn.Close()
			return fmt.Errorf("gagal inisialisasi SMTP: %v", err)
		}
		if ok, _ := client.Extension("STARTTLS"); ok {
			if tErr := client.StartTLS(tlsCfg); tErr != nil {
				_ = client.Close()
				return fmt.Errorf("gagal STARTTLS: %v", tErr)
			}
		}
	}
	defer client.Close()

	if strings.TrimSpace(cfg.Username) != "" {
		auth := smtp.PlainAuth("", strings.TrimSpace(cfg.Username), cfg.Password, host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("autentikasi SMTP gagal (cek username/password): %v", err)
		}
	}
	if err := client.Mail(fromEmail); err != nil {
		return fmt.Errorf("SMTP MAIL FROM ditolak: %v", err)
	}
	if err := client.Rcpt(toEmail); err != nil {
		return fmt.Errorf("SMTP RCPT TO ditolak: %v", err)
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("SMTP DATA gagal: %v", err)
	}
	if _, err := w.Write(msg.Bytes()); err != nil {
		_ = w.Close()
		return fmt.Errorf("gagal menulis isi email: %v", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("gagal menutup data email: %v", err)
	}
	_ = client.Quit()
	return nil
}

// sendWhatsAppGateway mengirimkan pesan WhatsApp melalui Fonnte, Wablas, Whacenter, atau Custom Gateway API
func sendWhatsAppGateway(cfg WAGatewayConfig, phone, message, imageURL string) error {
	target := normalizeIndonesianPhone(phone)
	if target == "" {
		return fmt.Errorf("nomor WhatsApp tidak valid: %s", phone)
	}
	apiKey := strings.TrimSpace(cfg.APIKey)
	provider := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if provider == "" {
		provider = "fonnte"
	}

	httpClient := &http.Client{Timeout: 15 * time.Second}
	var req *http.Request
	var err error

	switch provider {
	case "fonnte":
		endpoint := strings.TrimSpace(cfg.APIURL)
		if endpoint == "" {
			endpoint = "https://api.fonnte.com/send"
		}
		if apiKey == "" {
			return fmt.Errorf("API Key / Token Fonnte belum diisi")
		}
		form := url.Values{}
		form.Set("target", target)
		form.Set("message", message)
		if strings.HasPrefix(imageURL, "http://") || strings.HasPrefix(imageURL, "https://") {
			form.Set("url", imageURL)
		}
		req, err = http.NewRequest("POST", endpoint, strings.NewReader(form.Encode()))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", apiKey)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	case "wablas":
		base := strings.TrimRight(strings.TrimSpace(cfg.APIURL), "/")
		if base == "" {
			base = "https://jkt.wablas.com"
		}
		if apiKey == "" {
			return fmt.Errorf("API Token Wablas belum diisi")
		}
		endpoint := base
		if !strings.Contains(base, "/api/") {
			endpoint = base + "/api/send-message"
		}
		payload := map[string]any{
			"phone":   target,
			"message": message,
		}
		raw, _ := json.Marshal(payload)
		req, err = http.NewRequest("POST", endpoint, bytes.NewReader(raw))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", apiKey)
		req.Header.Set("Content-Type", "application/json")

	case "whacenter":
		base := strings.TrimRight(strings.TrimSpace(cfg.APIURL), "/")
		if base == "" {
			base = "https://app.whacenter.com"
		}
		deviceID := strings.TrimSpace(cfg.DeviceID)
		if deviceID == "" {
			deviceID = apiKey
		}
		if deviceID == "" {
			return fmt.Errorf("Device ID / API Key Whacenter belum diisi")
		}
		endpoint := base
		if !strings.Contains(base, "/api/") {
			endpoint = base + "/api/send"
		}
		form := url.Values{}
		form.Set("device_id", deviceID)
		form.Set("number", target)
		form.Set("message", message)
		if strings.HasPrefix(imageURL, "http://") || strings.HasPrefix(imageURL, "https://") {
			form.Set("file", imageURL)
		}
		req, err = http.NewRequest("POST", endpoint, strings.NewReader(form.Encode()))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	default: // "custom"
		endpoint := strings.TrimSpace(cfg.APIURL)
		if endpoint == "" {
			return fmt.Errorf("API URL Custom WA Gateway belum diisi")
		}
		payload := map[string]any{
			"target":    target,
			"phone":     target,
			"number":    target,
			"message":   message,
			"image_url": imageURL,
			"device_id": strings.TrimSpace(cfg.DeviceID),
			"sender":    strings.TrimSpace(cfg.SenderNumber),
		}
		raw, _ := json.Marshal(payload)
		req, err = http.NewRequest("POST", endpoint, bytes.NewReader(raw))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		if apiKey != "" {
			req.Header.Set("Authorization", apiKey)
			req.Header.Set("X-API-Key", apiKey)
		}
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("gagal menghubungi WA Gateway (%s): %v", provider, err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 400 {
		return fmt.Errorf("WA Gateway HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	// Beberapa gateway (misal Fonnte / Wablas) mengembalikan HTTP 200 dengan {"status": false, "reason": "..."}
	var parsed map[string]any
	if json.Unmarshal(body, &parsed) == nil {
		if st, ok := parsed["status"].(bool); ok && !st {
			reason := ""
			if r, ok := parsed["reason"].(string); ok && r != "" {
				reason = r
			} else if m, ok := parsed["message"].(string); ok && m != "" {
				reason = m
			}
			if reason == "" {
				reason = strings.TrimSpace(string(body))
			}
			return fmt.Errorf("WA Gateway menolak pengiriman: %s", reason)
		}
	}
	return nil
}

// resolveCampaignAudience mengumpulkan penerima dari gm_users & gm_orders sesuai segmen target
func (srv *Server) resolveCampaignAudience(target, customTargets string) []CampaignRecipient {
	target = strings.ToLower(strings.TrimSpace(target))

	if target == "custom" {
		parts := strings.FieldsFunc(customTargets, func(r rune) bool {
			return r == ',' || r == ';' || r == '\n' || r == '\r'
		})
		out := make([]CampaignRecipient, 0, len(parts))
		seen := map[string]bool{}
		for _, raw := range parts {
			item := strings.TrimSpace(raw)
			if item == "" {
				continue
			}
			key := strings.ToLower(item)
			if seen[key] {
				continue
			}
			seen[key] = true
			if strings.Contains(item, "@") {
				out = append(out, CampaignRecipient{
					Name:  strings.Split(item, "@")[0],
					Email: strings.ToLower(item),
				})
			} else if ph := normalizeIndonesianPhone(item); ph != "" {
				out = append(out, CampaignRecipient{
					Name:  "Pelanggan",
					Phone: ph,
				})
			}
		}
		return out
	}

	users := srv.store.ListUsers()
	orders := srv.store.ListOrders()

	buyerEmails := map[string]bool{}
	buyerUserIDs := map[string]bool{}
	phoneByEmail := map[string]string{}

	for _, o := range orders {
		if o.Status == "CANCELLED" {
			continue
		}
		if o.UserID != "" {
			buyerUserIDs[o.UserID] = true
		}
		em := strings.ToLower(strings.TrimSpace(o.Buyer.Email))
		if em != "" {
			buyerEmails[em] = true
			if ph := normalizeIndonesianPhone(o.Buyer.NoHP); ph != "" && phoneByEmail[em] == "" {
				phoneByEmail[em] = ph
			}
		}
	}

	out := make([]CampaignRecipient, 0)
	seenEmail := map[string]bool{}
	seenPhone := map[string]bool{}

	for _, u := range users {
		if u.Role == "admin" {
			continue
		}
		em := strings.ToLower(strings.TrimSpace(u.Email))
		ph := normalizeIndonesianPhone(u.NoHP)
		if ph == "" && em != "" {
			ph = phoneByEmail[em]
		}
		isBuyer := buyerUserIDs[u.ID] || (em != "" && buyerEmails[em])

		if target == "buyers" && !isBuyer {
			continue
		}
		if target == "non_buyers" && isBuyer {
			continue
		}
		if em == "" && ph == "" {
			continue
		}
		if em != "" {
			seenEmail[em] = true
		}
		if ph != "" {
			seenPhone[ph] = true
		}
		out = append(out, CampaignRecipient{
			Name:  u.Nama,
			Email: em,
			Phone: ph,
		})
	}

	// Sertakan juga pembeli tamu dari gm_orders untuk segmen "all" atau "buyers"
	if target == "all" || target == "buyers" || target == "" {
		for _, o := range orders {
			if o.Status == "CANCELLED" {
				continue
			}
			em := strings.ToLower(strings.TrimSpace(o.Buyer.Email))
			ph := normalizeIndonesianPhone(o.Buyer.NoHP)
			if (em != "" && seenEmail[em]) || (em == "" && ph != "" && seenPhone[ph]) {
				continue
			}
			if em == "" && ph == "" {
				continue
			}
			if em != "" {
				seenEmail[em] = true
			}
			if ph != "" {
				seenPhone[ph] = true
			}
			out = append(out, CampaignRecipient{
				Name:  o.Buyer.Nama,
				Email: em,
				Phone: ph,
			})
		}
	}

	return out
}
