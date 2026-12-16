package backend

import (
	"bytes"
	"context"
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
	"strings"
	"time"
)

type cloudinaryConfig struct { cloudName, apiKey, apiSecret string }

func cloudinaryConfigFromEnv() (cloudinaryConfig, error) {
	raw := strings.TrimSpace(os.Getenv("CLOUDINARY_URL"))
	if raw == "" { return cloudinaryConfig{}, fmt.Errorf("CLOUDINARY_URL belum diisi") }
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "cloudinary" || u.User == nil || u.Host == "" {
		return cloudinaryConfig{}, fmt.Errorf("format CLOUDINARY_URL tidak valid")
	}
	key := u.User.Username()
	secret, ok := u.User.Password()
	if !ok || key == "" || secret == "" { return cloudinaryConfig{}, fmt.Errorf("kredensial Cloudinary tidak lengkap") }
	return cloudinaryConfig{cloudName:u.Host, apiKey:key, apiSecret:secret}, nil
}

func cloudinarySignature(params map[string]string, secret string) string {
	keys:=make([]string,0,len(params))
	for k:=range params { keys=append(keys,k) }
	sort.Strings(keys)
	var b strings.Builder
	for i,k:=range keys { if i>0 { b.WriteByte('&') }; b.WriteString(k); b.WriteByte('='); b.WriteString(params[k]) }
	b.WriteString(secret)
	sum:=sha1.Sum([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

func uploadImageToCloudinary(ctx context.Context, data []byte, folder, publicID string) (string,error) {
	cfg,err:=cloudinaryConfigFromEnv(); if err!=nil{return "",err}
	if len(data)==0{return "",fmt.Errorf("file gambar kosong")}
	ts:=fmt.Sprintf("%d",time.Now().Unix())
	params:=map[string]string{"folder":folder,"public_id":publicID,"timestamp":ts}
	sig:=cloudinarySignature(params,cfg.apiSecret)
	var body bytes.Buffer
	mw:=multipart.NewWriter(&body)
	fields:=map[string]string{"api_key":cfg.apiKey,"timestamp":ts,"folder":folder,"public_id":publicID,"signature":sig}
	for k,v:=range fields { if err:=mw.WriteField(k,v);err!=nil{return "",err} }
	part,err:=mw.CreateFormFile("file",publicID);if err!=nil{return "",err}
	if _,err=part.Write(data);err!=nil{return "",err}
	if err=mw.Close();err!=nil{return "",err}
	endpoint:=fmt.Sprintf("https://api.cloudinary.com/v1_1/%s/image/upload",url.PathEscape(cfg.cloudName))
	req,err:=http.NewRequestWithContext(ctx,http.MethodPost,endpoint,&body);if err!=nil{return "",err}
	req.Header.Set("Content-Type",mw.FormDataContentType())
	client:=&http.Client{Timeout:45*time.Second}
	resp,err:=client.Do(req);if err!=nil{return "",fmt.Errorf("koneksi Cloudinary gagal: %w",err)}
	defer resp.Body.Close()
	raw,err:=io.ReadAll(io.LimitReader(resp.Body,1<<20));if err!=nil{return "",err}
	if resp.StatusCode<200||resp.StatusCode>=300 {
		var e struct{Error struct{Message string `json:"message"`} `json:"error"`}
		_ = json.Unmarshal(raw,&e)
		if e.Error.Message!=""{return "",fmt.Errorf("Cloudinary: %s",e.Error.Message)}
		return "",fmt.Errorf("Cloudinary HTTP %d",resp.StatusCode)
	}
	var result struct{SecureURL string `json:"secure_url"`}
	if err:=json.Unmarshal(raw,&result);err!=nil||!strings.HasPrefix(result.SecureURL,"https://"){return "",fmt.Errorf("secure_url Cloudinary tidak valid")}
	return result.SecureURL,nil
}
