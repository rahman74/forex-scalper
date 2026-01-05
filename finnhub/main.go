package main

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
)

// ---------------- CONFIG ----------------
var (
	apiKey         = "d3pe911r01qt2em6v1r0d3pe911r01qt2em6v1rg"
	symbol         = "OANDA:XAU_USD"
	timeframe      = time.Minute
	telegramToken  = "8211066299:AAHEpKeGl1gGIyhz1L0IDDHpKL87xAC0tO0"
	telegramChatID = "-4827956836"

	// Strategy params
	emaFastPeriod    = 9
	emaSlowPeriod    = 21
	rsiPeriod        = 14
	volatilityPeriod = 20
	minVolumeFactor  = 1.2  // volume must be > avg * factor
	rsiOverbought    = 70.0 // ← changed to float64
	rsiOversold      = 30.0 // ← changed to float64
	lastSignalTime   = time.Time{}
	signalCooldown   = 2 * time.Minute // prevent duplicate signals
)

// ---------------- STRUCTS ----------------
type FinnhubMessage struct {
	Type string `json:"type"`
	Data []struct {
		P float64 `json:"p"`
		T int64   `json:"t"`
		V float64 `json:"v"`
		S string  `json:"s"`
	} `json:"data"`
}

type Candle struct {
	Time   time.Time
	Open   float64
	High   float64
	Low    float64
	Close  float64
	Volume float64
}

// ---------------- GLOBALS ----------------
var (
	candles []Candle
	ticks   []float64
)

// ---------------- UTILS ----------------
func max(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func min(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

// ---------------- EMA ----------------
func EMA(data []float64, period int) float64 {
	if len(data) < period {
		return 0
	}
	k := 2.0 / (float64(period) + 1)
	ema := data[0]
	for i := 1; i < len(data); i++ {
		ema = data[i]*k + ema*(1-k)
	}
	return ema
}

// ---------------- RSI ----------------
func RSI(prices []float64, period int) float64 {
	if len(prices) <= period {
		return 50
	}
	gains := 0.0
	losses := 0.0

	for i := len(prices) - period; i < len(prices)-1; i++ {
		change := prices[i+1] - prices[i]
		if change > 0 {
			gains += change
		} else {
			losses -= change
		}
	}

	if losses == 0 {
		return 100
	}
	if gains == 0 {
		return 0
	}

	rs := gains / losses
	return 100 - (100 / (1 + rs))
}

// ---------------- SUPPORT/RESISTANCE (SWING-BASED) ----------------
func getSupportResistance(candles []Candle, lookback int) (support, resistance float64) {
	if len(candles) < lookback {
		return 0, 0
	}

	// Use last N candles
	start := len(candles) - lookback
	if start < 0 {
		start = 0
	}

	lows := make([]float64, 0, lookback)
	highs := make([]float64, 0, lookback)

	for i := start; i < len(candles); i++ {
		lows = append(lows, candles[i].Low)
		highs = append(highs, candles[i].High)
	}

	sort.Float64s(lows)
	sort.Float64s(highs)

	// Take 20th percentile low as support, 80th high as resistance
	support = lows[int(float64(len(lows))*0.2)]
	resistance = highs[int(float64(len(highs))*0.8)]

	return support, resistance
}

// ---------------- AVERAGE VOLUME ----------------
func avgVolume(candles []Candle, period int) float64 {
	if len(candles) < period {
		return 0
	}
	total := 0.0
	for i := len(candles) - period; i < len(candles); i++ {
		total += candles[i].Volume
	}
	return total / float64(period)
}

// ---------------- TELEGRAM ----------------
func sendTelegram(text string) {
	if telegramToken == "" || telegramChatID == "" {
		return
	}

	// FIX: Remove trailing spaces in URL
	endpoint := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", telegramToken)
	data := url.Values{}
	data.Set("chat_id", telegramChatID)
	data.Set("text", text)
	data.Set("parse_mode", "Markdown")

	resp, err := http.Post(endpoint, "application/x-www-form-urlencoded", strings.NewReader(data.Encode()))
	if err != nil {
		log.Println("[TELEGRAM ERROR]", err)
		return
	}
	defer resp.Body.Close()
	log.Println("[TELEGRAM] Sent:", text)
}

// ---------------- STRATEGY ----------------
func checkSignal() {
	if len(candles) < 50 {
		return
	}

	// Prevent signal spam
	if time.Since(lastSignalTime) < signalCooldown {
		return
	}

	var closes []float64
	for _, c := range candles {
		closes = append(closes, c.Close)
	}

	emaFast := EMA(closes, emaFastPeriod)
	emaSlow := EMA(closes, emaSlowPeriod)
	rsi := RSI(closes, rsiPeriod)
	price := closes[len(closes)-1]

	support, resistance := getSupportResistance(candles, 20)
	avgVol := avgVolume(candles, 20)
	currentVol := candles[len(candles)-1].Volume

	// Volume filter
	if currentVol < avgVol*minVolumeFactor {
		return
	}

	// Avoid Asian session (low volatility for XAU/USD): roughly 23:00–07:00 UTC
	now := time.Now().UTC()
	hour := now.Hour()
	isLowVolSession := hour >= 23 || hour < 7
	if isLowVolSession {
		return
	}

	log.Printf("[STRATEGY] Price=%.2f | EMA%d=%.2f | EMA%d=%.2f | RSI=%.1f | S=%.2f | R=%.2f | Vol=%.0f",
		price, emaFastPeriod, emaFast, emaSlowPeriod, emaSlow, rsi, support, resistance, currentVol)

	// BUY: EMA fast > slow, price > resistance, RSI not overbought
	if emaFast > emaSlow && price > resistance && rsi < rsiOverbought {
		lastSignalTime = time.Now()
		msg := fmt.Sprintf("🚀 *SCALP BUY*\nPrice: %.2f\nResistance: %.2f\nEMA%d/EMA%d: %.2f/%.2f\nRSI: %.1f\nTime: %s UTC",
			price, resistance, emaFastPeriod, emaSlowPeriod, emaFast, emaSlow, rsi, now.Format("15:04"))
		log.Println(msg)
		sendTelegram(msg)
		return
	}

	// SELL: EMA fast < slow, price < support, RSI not oversold
	if emaFast < emaSlow && price < support && rsi > rsiOversold {
		lastSignalTime = time.Now()
		msg := fmt.Sprintf("🔻 *SCALP SELL*\nPrice: %.2f\nSupport: %.2f\nEMA%d/EMA%d: %.2f/%.2f\nRSI: %.1f\nTime: %s UTC",
			price, support, emaFastPeriod, emaSlowPeriod, emaFast, emaSlow, rsi, now.Format("15:04"))
		log.Println(msg)
		sendTelegram(msg)
		return
	}
}

// ---------------- CANDLE BUILDER ----------------
func buildCandle(price float64, volume float64) {
	now := time.Now().Truncate(timeframe)
	if len(candles) == 0 || candles[len(candles)-1].Time.Before(now) {
		candles = append(candles, Candle{
			Time:   now,
			Open:   price,
			High:   price,
			Low:    price,
			Close:  price,
			Volume: volume,
		})
	} else {
		last := &candles[len(candles)-1]
		last.High = max(last.High, price)
		last.Low = min(last.Low, price)
		last.Close = price
		last.Volume += volume
	}
}

// ---------------- MAIN ----------------
func main() {
	if apiKey == "" {
		log.Fatal("❌ FINNHUB_KEY belum di-set")
	}
	if telegramToken == "" || telegramChatID == "" {
		log.Println("⚠️ Telegram notifikasi tidak aktif")
	}

	log.Println("✅ Starting Scalping Bot for", symbol)

	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, syscall.SIGINT, syscall.SIGTERM)

	u := url.URL{
		Scheme: "wss",
		Host:   "ws.finnhub.io",
		Path:   "/",
	}
	q := u.Query()
	q.Set("token", apiKey)
	u.RawQuery = q.Encode()

	dialer := websocket.Dialer{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: false},
	}
	c, _, err := dialer.Dial(u.String(), nil)
	if err != nil {
		log.Fatal("dial error:", err)
	}
	defer c.Close()

	subMsg := fmt.Sprintf(`{"type":"subscribe","symbol":"%s"}`, symbol)
	if err := c.WriteMessage(websocket.TextMessage, []byte(subMsg)); err != nil {
		log.Fatal("subscribe error:", err)
	}
	log.Printf("📡 Subscribed to %s", symbol)

	done := make(chan struct{})

	go func() {
		defer close(done)
		for {
			_, message, err := c.ReadMessage()
			if err != nil {
				log.Println("read error:", err)
				return
			}

			var msg FinnhubMessage
			if err := json.Unmarshal(message, &msg); err != nil {
				continue
			}
			if msg.Type != "trade" {
				continue
			}

			for _, d := range msg.Data {
				price := d.P
				volume := d.V
				t := time.UnixMilli(d.T)

				// Only process recent ticks (avoid old data)
				if time.Since(t) > 10*time.Second {
					continue
				}

				log.Printf("📥 Tick: %.2f @ %s", price, t.Format("15:04:05"))
				buildCandle(price, volume)
				checkSignal()
			}
		}
	}()

	<-interrupt
	log.Println("🛑 Shutting down...")
	c.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
	time.Sleep(time.Second)
}
