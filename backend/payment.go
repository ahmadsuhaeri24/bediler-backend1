package backend

import (
	"bytes"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

func createMidtransTransaction(cfg MidtransConfig, order Order) (PaymentInfo, error) {
	p := PaymentInfo{
		Method:     "midtrans",
		Status:     "UNPAID",
		ExternalID: order.ID,
	}

	serverKey := strings.TrimSpace(cfg.ServerKey)
	if serverKey == "" {
		p.GatewayMode = "demo"
		p.PaymentURL = ""
		p.SnapToken = "DEMO-SNAP-" + order.ID
		return p, nil
	}

	snapURL := "https://app.sandbox.midtrans.com/snap/v1/transactions"
	p.GatewayMode = "sandbox"
	if cfg.IsProduction {
		snapURL = "https://app.midtrans.com/snap/v1/transactions"
		p.GatewayMode = "live"
	}

	itemDetails := make([]map[string]any, 0, len(order.Items)+1)
	for _, it := range order.Items {
		name := it.Nama
		if len(name) > 48 {
			name = name[:48]
		}
		itemDetails = append(itemDetails, map[string]any{
			"id":       it.ProductID,
			"price":    it.Harga,
			"quantity": it.Qty,
			"name":     name,
		})
	}
	if order.ShippingFee > 0 {
		itemDetails = append(itemDetails, map[string]any{
			"id":       "SHIPPING",
			"price":    order.ShippingFee,
			"quantity": 1,
			"name":     fmt.Sprintf("Ongkir %s %s", order.Shipping.CourierName, order.Shipping.Service),
		})
	}

	payload := map[string]any{
		"transaction_details": map[string]any{
			"order_id":     order.ID,
			"gross_amount": order.GrandTotal,
		},
		"item_details": itemDetails,
		"customer_details": map[string]any{
			"first_name": order.Buyer.Nama,
			"email":      order.Buyer.Email,
			"phone":      order.Buyer.NoHP,
		},
	}

	rawBody, _ := json.Marshal(payload)
	req, err := http.NewRequest("POST", snapURL, bytes.NewReader(rawBody))
	if err != nil {
		return p, err
	}
	auth := base64.StdEncoding.EncodeToString([]byte(serverKey + ":"))
	req.Header.Set("Authorization", "Basic "+auth)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return p, err
	}
	defer resp.Body.Close()

	respBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return p, fmt.Errorf("Midtrans Snap error (%d): %s", resp.StatusCode, string(respBytes))
	}

	var result struct {
		Token       string `json:"token"`
		RedirectURL string `json:"redirect_url"`
	}
	if err := json.Unmarshal(respBytes, &result); err != nil {
		return p, err
	}

	p.SnapToken = result.Token
	p.PaymentURL = result.RedirectURL
	return p, nil
}

func verifyMidtransSignature(orderID, statusCode, grossAmount, serverKey, signatureKey string) bool {
	if strings.TrimSpace(serverKey) == "" {
		return false
	}
	sum := sha512.Sum512([]byte(orderID + statusCode + grossAmount + serverKey))
	expected := hex.EncodeToString(sum[:])
	return strings.EqualFold(expected, signatureKey)
}

func createXenditInvoice(cfg XenditConfig, order Order, frontendBaseURL string) (PaymentInfo, error) {
	p := PaymentInfo{
		Method:     "xendit",
		Status:     "UNPAID",
		ExternalID: order.ID,
	}

	secretKey := strings.TrimSpace(cfg.SecretKey)
	if secretKey == "" {
		p.GatewayMode = "demo"
		p.PaymentURL = ""
		return p, nil
	}

	if strings.HasPrefix(secretKey, "xnd_development_") {
		p.GatewayMode = "sandbox"
	} else {
		p.GatewayMode = "live"
	}

	payload := map[string]any{
		"external_id":          order.ID,
		"amount":               order.GrandTotal,
		"payer_email":          order.Buyer.Email,
		"description":          fmt.Sprintf("Pembayaran Pesanan %s", order.ID),
		"currency":             "IDR",
		"invoice_duration":     86400,
		"success_redirect_url": fmt.Sprintf("%s/order/%s?payment=success", frontendBaseURL, order.ID),
		"failure_redirect_url": fmt.Sprintf("%s/order/%s?payment=failed", frontendBaseURL, order.ID),
		"customer": map[string]any{
			"given_names":   order.Buyer.Nama,
			"email":         order.Buyer.Email,
			"mobile_number": order.Buyer.NoHP,
		},
	}

	rawBody, _ := json.Marshal(payload)
	req, err := http.NewRequest("POST", "https://api.xendit.co/v2/invoices", bytes.NewReader(rawBody))
	if err != nil {
		return p, err
	}
	auth := base64.StdEncoding.EncodeToString([]byte(secretKey + ":"))
	req.Header.Set("Authorization", "Basic "+auth)
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return p, err
	}
	defer resp.Body.Close()

	respBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return p, fmt.Errorf("Xendit Invoice error (%d): %s", resp.StatusCode, string(respBytes))
	}

	var result struct {
		ID         string `json:"id"`
		InvoiceURL string `json:"invoice_url"`
	}
	if err := json.Unmarshal(respBytes, &result); err != nil {
		return p, err
	}

	p.ExternalID = result.ID
	p.PaymentURL = result.InvoiceURL
	return p, nil
}
