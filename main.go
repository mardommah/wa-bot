package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/joho/godotenv"
	"github.com/robfig/cron/v3"
)

type Pasien struct {
	Nama    string
	NoWA    string
	Tanggal string
}

// ========================
// MAIN
// ========================
func main() {
	if err := godotenv.Load(); err != nil {
		log.Fatal("❌ Gagal load file .env")
	}

	checkEnv(
		"DB_DSN",
		"WA_TOKEN",
		"WA_PHONE_ID",
		"WA_TEMPLATE_NAME",
		"WA_TEMPLATE_LANG",
		"TELEGRAM_BOT_TOKEN",
		"TELEGRAM_CHAT_ID",
	)

	log.Println("✅ Service WA Reminder dimulai")

	c := cron.New(cron.WithSeconds())

	// Setiap hari jam 14:00
	c.AddFunc("0 0 14 * * *", func() {
		log.Println("⏰ Cron aktif - Kirim reminder vaksin")
		kirimReminder()
	})

	c.Start()
	select {}
}

// ========================
// VALIDASI ENV
// ========================
func checkEnv(keys ...string) {
	for _, key := range keys {
		if os.Getenv(key) == "" {
			log.Fatalf("❌ ENV %s belum di-set", key)
		}
	}
}

// ========================
// MAIN LOGIC
// ========================
func kirimReminder() {
	db, err := koneksiDB()
	if err != nil {
		log.Println(err)
		return
	}
	defer db.Close()

	hMinusSatu := time.Now().AddDate(0, 0, -1).Format("2006-01-02")

	rows, err := db.Query(`
		SELECT nama_pasien, no_telepon, tanggal
		FROM pasien_vaksin
		WHERE tanggal = ?
	`, hMinusSatu)

	if err != nil {
		log.Println("❌ Query error:", err)
		return
	}
	defer rows.Close()

	for rows.Next() {
		var p Pasien
		rows.Scan(&p.Nama, &p.NoWA, &p.Tanggal)

		msgID, status, err := kirimWhatsApp(p)
		if err != nil {
			kirimTelegram(formatTelegramMessage(
				p, "-", "failed",
			))
			continue
		}

		kirimTelegram(formatTelegramMessage(
			p, msgID, status,
		))
	}
}

// ========================
// DB
// ========================
func koneksiDB() (*sql.DB, error) {
	cfg, err := mysql.ParseDSN(os.Getenv("DB_DSN"))
	if err != nil {
		return nil, err
	}
	cfg.ParseTime = true
	return sql.Open("mysql", cfg.FormatDSN())
}

// ========================
// WHATSAPP
// ========================
func kirimWhatsApp(p Pasien) (string, string, error) {
	url := fmt.Sprintf(
		"https://graph.facebook.com/v18.0/%s/messages",
		os.Getenv("WA_PHONE_ID"),
	)

	payload := map[string]interface{}{
		"messaging_product": "whatsapp",
		"to":                p.NoWA,
		"type":              "template",
		"template": map[string]interface{}{
			"name": os.Getenv("WA_TEMPLATE_NAME"),
			"language": map[string]string{
				"code": os.Getenv("WA_TEMPLATE_LANG"),
			},
			"components": []map[string]interface{}{
				{
					"type": "body",
					"parameters": []map[string]string{
						{
							"type": "text",
							"text": p.Nama,
						},
					},
				},
			},
		},
	}

	jsonData, _ := json.Marshal(payload)

	req, _ := http.NewRequest("POST", url, bytes.NewBuffer(jsonData))
	req.Header.Set("Authorization", "Bearer "+os.Getenv("WA_TOKEN"))
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "failed", err
	}
	defer resp.Body.Close()

	var waResp struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
	}

	json.NewDecoder(resp.Body).Decode(&waResp)

	if resp.StatusCode >= 300 || len(waResp.Messages) == 0 {
		return "", "failed", fmt.Errorf("WA API error")
	}

	return waResp.Messages[0].ID, "accepted", nil
}

// ========================
// TELEGRAM
// ========================
func kirimTelegram(pesan string) {
	url := fmt.Sprintf(
		"https://api.telegram.org/bot%s/sendMessage",
		os.Getenv("TELEGRAM_BOT_TOKEN"),
	)

	payload := map[string]string{
		"chat_id": os.Getenv("TELEGRAM_CHAT_ID"),
		"text":    pesan,
	}

	jsonData, _ := json.Marshal(payload)
	http.Post(url, "application/json", bytes.NewBuffer(jsonData))
}

// ========================
// FORMAT TELEGRAM MESSAGE
// ========================
func formatTelegramMessage(p Pasien, msgID, status string) string {
	return fmt.Sprintf(
		"Pengiriman Pesan Pasien Vaksinasi Atas Nama: %s\n"+
			"Tanggal: %s\n"+
			"Chat Id No Whatsapp: %s\n"+
			"Whatsapp Message ID: %s\n"+
			"Status: %s",
		p.Nama,
		p.Tanggal,
		p.NoWA,
		msgID,
		status,
	)
}
