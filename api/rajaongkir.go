package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const rajaOngkirBaseURL = "https://rajaongkir.komerce.id/api/v1"

type DestinationResult struct {
	ID              string `json:"id"`
	Label           string `json:"label"`
	SubdistrictName string `json:"subdistrict_name"`
	DistrictName    string `json:"district_name"`
	CityName        string `json:"city_name"`
	ProvinceName    string `json:"province_name"`
	ZipCode         string `json:"zip_code"`
}

type ShippingRate struct {
	Name        string `json:"name"`
	Code        string `json:"code"`
	Service     string `json:"service"`
	Description string `json:"description"`
	Cost        int64  `json:"cost"`
	ETD         string `json:"etd"`
}

var demoDestinations = []DestinationResult{
	{ID: "17485", Label: "KEMAYORAN, JAKARTA PUSAT, DKI JAKARTA, 10620", SubdistrictName: "Kemayoran", DistrictName: "Kemayoran", CityName: "Jakarta Pusat", ProvinceName: "DKI Jakarta", ZipCode: "10620"},
	{ID: "17490", Label: "MENTENG, JAKARTA PUSAT, DKI JAKARTA, 10310", SubdistrictName: "Menteng", DistrictName: "Menteng", CityName: "Jakarta Pusat", ProvinceName: "DKI Jakarta", ZipCode: "10310"},
	{ID: "17520", Label: "KEBAYORAN BARU, JAKARTA SELATAN, DKI JAKARTA, 12160", SubdistrictName: "Kebayoran Baru", DistrictName: "Kebayoran Baru", CityName: "Jakarta Selatan", ProvinceName: "DKI Jakarta", ZipCode: "12160"},
	{ID: "21201", Label: "CIANTRA, CIKARANG SELATAN, BEKASI, JAWA BARAT, 17530", SubdistrictName: "Ciantra", DistrictName: "Cikarang Selatan", CityName: "Kab. Bekasi", ProvinceName: "Jawa Barat", ZipCode: "17530"},
	{ID: "21250", Label: "BEKASI BARAT, KOTA BEKASI, JAWA BARAT, 17134", SubdistrictName: "Bintara", DistrictName: "Bekasi Barat", CityName: "Kota Bekasi", ProvinceName: "Jawa Barat", ZipCode: "17134"},
	{ID: "22101", Label: "CIANJUR, KABUPATEN CIANJUR, JAWA BARAT, 43211", SubdistrictName: "Pamoyanan", DistrictName: "Cianjur", CityName: "Kab. Cianjur", ProvinceName: "Jawa Barat", ZipCode: "43211"},
	{ID: "22115", Label: "CIPANAS, KABUPATEN CIANJUR, JAWA BARAT, 43253", SubdistrictName: "Cipanas", DistrictName: "Cipanas", CityName: "Kab. Cianjur", ProvinceName: "Jawa Barat", ZipCode: "43253"},
	{ID: "23101", Label: "COBLONG, KOTA BANDUNG, JAWA BARAT, 40132", SubdistrictName: "Dago", DistrictName: "Coblong", CityName: "Kota Bandung", ProvinceName: "Jawa Barat", ZipCode: "40132"},
	{ID: "24101", Label: "BOGOR TENGAH, KOTA BOGOR, JAWA BARAT, 16121", SubdistrictName: "Pabaton", DistrictName: "Bogor Tengah", CityName: "Kota Bogor", ProvinceName: "Jawa Barat", ZipCode: "16121"},
	{ID: "25101", Label: "SERPONG, TANGERANG SELATAN, BANTEN, 15310", SubdistrictName: "Serpong", DistrictName: "Serpong", CityName: "Tangerang Selatan", ProvinceName: "Banten", ZipCode: "15310"},
	{ID: "31101", Label: "SEMARANG TENGAH, KOTA SEMARANG, JAWA TENGAH, 50132", SubdistrictName: "Sekayu", DistrictName: "Semarang Tengah", CityName: "Kota Semarang", ProvinceName: "Jawa Tengah", ZipCode: "50132"},
	{ID: "34101", Label: "GONDOKUSUMAN, KOTA YOGYAKARTA, DI YOGYAKARTA, 55221", SubdistrictName: "Terban", DistrictName: "Gondokusuman", CityName: "Kota Yogyakarta", ProvinceName: "DI Yogyakarta", ZipCode: "55221"},
	{ID: "35101", Label: "GUBENG, KOTA SURABAYA, JAWA TIMUR, 60281", SubdistrictName: "Gubeng", DistrictName: "Gubeng", CityName: "Kota Surabaya", ProvinceName: "Jawa Timur", ZipCode: "60281"},
	{ID: "35201", Label: "KLOJEN, KOTA MALANG, JAWA TIMUR, 65111", SubdistrictName: "Klojen", DistrictName: "Klojen", CityName: "Kota Malang", ProvinceName: "Jawa Timur", ZipCode: "65111"},
	{ID: "51101", Label: "DENPASAR SELATAN, KOTA DENPASAR, BALI, 80221", SubdistrictName: "Sanur", DistrictName: "Denpasar Selatan", CityName: "Kota Denpasar", ProvinceName: "Bali", ZipCode: "80221"},
	{ID: "12101", Label: "MEDAN BARAT, KOTA MEDAN, SUMATERA UTARA, 20111", SubdistrictName: "Kesawan", DistrictName: "Medan Barat", CityName: "Kota Medan", ProvinceName: "Sumatera Utara", ZipCode: "20111"},
	{ID: "16101", Label: "ILIR TIMUR I, KOTA PALEMBANG, SUMATERA SELATAN, 30121", SubdistrictName: "Sungai Pangeran", DistrictName: "Ilir Timur I", CityName: "Kota Palembang", ProvinceName: "Sumatera Selatan", ZipCode: "30121"},
	{ID: "73101", Label: "PANAKKUKANG, KOTA MAKASSAR, SULAWESI SELATAN, 90231", SubdistrictName: "Masale", DistrictName: "Panakkukang", CityName: "Kota Makassar", ProvinceName: "Sulawesi Selatan", ZipCode: "90231"},
	{ID: "64101", Label: "BALIKPAPAN KOTA, KOTA BALIKPAPAN, KALIMANTAN TIMUR, 76111", SubdistrictName: "Klandasan Ulu", DistrictName: "Balikpapan Kota", CityName: "Kota Balikpapan", ProvinceName: "Kalimantan Timur", ZipCode: "76111"},
}

func searchRajaOngkirDestinations(cfg RajaOngkirConfig, query string) ([]DestinationResult, string, error) {
	query = strings.TrimSpace(query)
	apiKey := strings.TrimSpace(cfg.APIKey)

	if apiKey != "" && len(query) >= 2 {
		endpoint := fmt.Sprintf("%s/destination/domestic-destination?search=%s&limit=15&offset=0",
			rajaOngkirBaseURL, url.QueryEscape(query))
		req, err := http.NewRequest("GET", endpoint, nil)
		if err != nil {
			return nil, "live", err
		}
		req.Header.Set("key", apiKey)
		req.Header.Set("Accept", "application/json")

		client := &http.Client{Timeout: 10 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			return nil, "live", err
		}
		defer resp.Body.Close()

		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode >= 400 {
			return nil, "live", fmt.Errorf("RajaOngkir API error (%d): %s", resp.StatusCode, string(body))
		}

		var parsed struct {
			Data []struct {
				ID              any    `json:"id"`
				Label           string `json:"label"`
				SubdistrictName string `json:"subdistrict_name"`
				DistrictName    string `json:"district_name"`
				CityName        string `json:"city_name"`
				ProvinceName    string `json:"province_name"`
				ZipCode         string `json:"zip_code"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &parsed); err != nil {
			return nil, "live", err
		}
		results := make([]DestinationResult, 0, len(parsed.Data))
		for _, d := range parsed.Data {
			idStr := fmt.Sprintf("%v", d.ID)
			if f, ok := d.ID.(float64); ok {
				idStr = strconv.FormatInt(int64(f), 10)
			}
			results = append(results, DestinationResult{
				ID:              idStr,
				Label:           d.Label,
				SubdistrictName: d.SubdistrictName,
				DistrictName:    d.DistrictName,
				CityName:        d.CityName,
				ProvinceName:    d.ProvinceName,
				ZipCode:         d.ZipCode,
			})
		}
		return results, "live", nil
	}

	qLower := strings.ToLower(query)
	out := make([]DestinationResult, 0)
	for _, d := range demoDestinations {
		if qLower == "" || strings.Contains(strings.ToLower(d.Label), qLower) ||
			strings.Contains(strings.ToLower(d.CityName), qLower) ||
			strings.Contains(strings.ToLower(d.DistrictName), qLower) {
			out = append(out, d)
		}
	}
	return out, "demo", nil
}

func calculateRajaOngkirCost(cfg RajaOngkirConfig, destinationID string, weightGram int, courier string) ([]ShippingRate, string, error) {
	if weightGram < 1 {
		weightGram = 1000
	}
	if strings.TrimSpace(courier) == "" {
		courier = cfg.ActiveCouriers
	}
	if strings.TrimSpace(courier) == "" {
		courier = "jne:jnt:sicepat:pos"
	}

	apiKey := strings.TrimSpace(cfg.APIKey)
	originID := strings.TrimSpace(cfg.OriginID)
	if originID == "" {
		originID = "17485"
	}

	if apiKey != "" {
		form := url.Values{}
		form.Set("origin", originID)
		form.Set("destination", destinationID)
		form.Set("weight", strconv.Itoa(weightGram))
		form.Set("courier", courier)
		form.Set("price", "lowest")

		req, err := http.NewRequest("POST", rajaOngkirBaseURL+"/calculate/domestic-cost", strings.NewReader(form.Encode()))
		if err != nil {
			return nil, "live", err
		}
		req.Header.Set("key", apiKey)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json")

		client := &http.Client{Timeout: 12 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			return nil, "live", err
		}
		defer resp.Body.Close()

		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode >= 400 {
			return nil, "live", fmt.Errorf("RajaOngkir Cost API error (%d): %s", resp.StatusCode, string(body))
		}

		var parsed struct {
			Data []ShippingRate `json:"data"`
		}
		if err := json.Unmarshal(body, &parsed); err != nil {
			return nil, "live", err
		}
		return parsed.Data, "live", nil
	}

	kg := int64(math.Ceil(float64(weightGram) / 1000.0))
	if kg < 1 {
		kg = 1
	}

	zoneMultiplier := int64(1)
	etdReg := "1-2 hari"
	if strings.HasPrefix(destinationID, "2") {
		zoneMultiplier = 1
		etdReg = "1-2 hari"
	} else if strings.HasPrefix(destinationID, "3") {
		zoneMultiplier = 2
		etdReg = "2-3 hari"
	} else if strings.HasPrefix(destinationID, "5") || strings.HasPrefix(destinationID, "12") || strings.HasPrefix(destinationID, "16") {
		zoneMultiplier = 3
		etdReg = "3-4 hari"
	} else if strings.HasPrefix(destinationID, "6") || strings.HasPrefix(destinationID, "7") {
		zoneMultiplier = 4
		etdReg = "4-6 hari"
	}

	selected := map[string]bool{}
	for _, c := range strings.Split(strings.ToLower(courier), ":") {
		c = strings.TrimSpace(c)
		if c != "" {
			selected[c] = true
		}
	}

	rates := []ShippingRate{}
	if selected["jne"] {
		rates = append(rates,
			ShippingRate{Name: "JNE", Code: "jne", Service: "REG", Description: "Layanan Reguler", Cost: (9000 + zoneMultiplier*4000) * kg, ETD: etdReg},
			ShippingRate{Name: "JNE", Code: "jne", Service: "YES", Description: "Yakin Esok Sampai", Cost: (18000 + zoneMultiplier*7000) * kg, ETD: "1 hari"},
		)
	}
	if selected["jnt"] {
		rates = append(rates,
			ShippingRate{Name: "J&T Express", Code: "jnt", Service: "EZ", Description: "Reguler J&T", Cost: (10000 + zoneMultiplier*3500) * kg, ETD: etdReg},
		)
	}
	if selected["sicepat"] {
		rates = append(rates,
			ShippingRate{Name: "SiCepat", Code: "sicepat", Service: "REG", Description: "Layanan Reguler", Cost: (9500 + zoneMultiplier*3500) * kg, ETD: etdReg},
			ShippingRate{Name: "SiCepat", Code: "sicepat", Service: "BEST", Description: "Besok Sampai Tujuan", Cost: (17000 + zoneMultiplier*6500) * kg, ETD: "1 hari"},
		)
	}
	if selected["pos"] {
		rates = append(rates,
			ShippingRate{Name: "POS Indonesia", Code: "pos", Service: "Pos Reguler", Description: "Paket Kilat Khusus", Cost: (8500 + zoneMultiplier*3000) * kg, ETD: etdReg},
		)
	}
	if selected["anteraja"] {
		rates = append(rates,
			ShippingRate{Name: "AnterAja", Code: "anteraja", Service: "REG", Description: "Regular Service", Cost: (9000 + zoneMultiplier*3500) * kg, ETD: etdReg},
		)
	}
	return rates, "demo", nil
}
