package backend

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

type cloudinaryUploadResponse struct {
	SecureURL string `json:"secure_url"`
	Error     struct {
		Message string `json:"message"`
	} `json:"error"`
}

func imageStorageReady() bool {
	return strings.TrimSpace(os.Getenv("CLOUDINARY_CLOUD_NAME")) != "" &&
		strings.TrimSpace(os.Getenv("CLOUDINARY_API_KEY")) != "" &&
		strings.TrimSpace(os.Getenv("CLOUDINARY_API_SECRET")) != ""
}

func cloudinarySignature(params map[string]string, secret string) string {
	keys := make([]string, 0, len(params))
	for key := range params {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+params[key])
	}
	mac := hmac.New(sha1.New, []byte(secret))
	_, _ = mac.Write([]byte(strings.Join(parts, "&")))
	return hex.EncodeToString(mac.Sum(nil))
}

func uploadImageToCloudinary(data []byte, filename, folder string) (string, error) {
	cloudName := strings.TrimSpace(os.Getenv("CLOUDINARY_CLOUD_NAME"))
	apiKey := strings.TrimSpace(os.Getenv("CLOUDINARY_API_KEY"))
	apiSecret := strings.TrimSpace(os.Getenv("CLOUDINARY_API_SECRET"))
	if cloudName == "" || apiKey == "" || apiSecret == "" {
		return "", fmt.Errorf("konfigurasi Cloudinary belum lengkap")
	}
	if len(data) == 0 {
		return "", fmt.Errorf("file gambar kosong")
	}

	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	publicID := strings.TrimSuffix(filename, ".jpg")
	publicID = strings.TrimSuffix(publicID, ".jpeg")
	publicID = strings.TrimSuffix(publicID, ".png")
	publicID = strings.TrimSuffix(publicID, ".webp")
	publicID = strings.TrimSuffix(publicID, ".svg")
	publicID = strings.TrimSuffix(publicID, ".ico")
	params := map[string]string{
		"folder":    folder,
		"public_id": publicID,
		"timestamp": timestamp,
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	_ = writer.WriteField("api_key", apiKey)
	_ = writer.WriteField("timestamp", timestamp)
	_ = writer.WriteField("folder", folder)
	_ = writer.WriteField("public_id", publicID)
	_ = writer.WriteField("signature", cloudinarySignature(params, apiSecret))

	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		return "", err
	}
	if _, err := part.Write(data); err != nil {
		return "", err
	}
	if err := writer.Close(); err != nil {
		return "", err
	}

	endpoint := "https://api.cloudinary.com/v1_1/" + url.PathEscape(cloudName) + "/image/upload"
	req, err := http.NewRequest(http.MethodPost, endpoint, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	client := &http.Client{Timeout: 45 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("gagal menghubungi Cloudinary: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	var result cloudinaryUploadResponse
	if err := json.Unmarshal(raw, &result); err != nil {
		return "", fmt.Errorf("respons Cloudinary tidak valid")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || result.SecureURL == "" {
		if result.Error.Message != "" {
			return "", fmt.Errorf("Cloudinary: %s", result.Error.Message)
		}
		return "", fmt.Errorf("Cloudinary menolak upload (HTTP %d)", resp.StatusCode)
	}
	return result.SecureURL, nil
}
