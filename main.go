package main

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
)

// ---------- CONFIG ----------
var (
	apiKey = "d5diui1r01qur4isih6gd5diui1r01qur4isih70"

	symbol = "OANDA:XAU_USD"

	// Indicator params
	emaShortPeriod = 50
	emaLongPeriod  = 200
	rsiPeriod      = 14
	srLookback     = 100 // for better S/R
)

// ---------- Types (unchanged) ----------
type fhMsg struct {
	Type string `json:"type"`
	Data []struct {
		S string  `json:"s"`
		P float64 `json:"p"`
		T int64   `json:"t"`
		V float64 `json:"v"`
	} `json:"data"`
}

type wsSubscribe struct {
	Type   string `json:"type"`
	Symbol string `json:"symbol"`
}

type Candle struct {
	Time   time.Time
	Open   float64
	High   float64
	Low    float64
	Close  float64
	Volume float64
}

// ---------- CandleBuilder (unchanged) ----------
type CandleBuilder struct {
	sync.Mutex
	currMinute time.Time
	candle     Candle
	history    []Candle
	maxStore   int
}

func NewCandleBuilder(maxStore int) *CandleBuilder {
	return &CandleBuilder{maxStore: maxStore}
}

func (cb *CandleBuilder) AddTick(price float64, tsMs int64, vol float64) (completed *Candle) {
	cb.Lock()
	defer cb.Unlock()

	ts := time.Unix(0, tsMs*int64(time.Millisecond))
	min := ts.Truncate(time.Minute)

	if cb.currMinute.IsZero() {
		cb.currMinute = min
		cb.candle = Candle{Time: min, Open: price, High: price, Low: price, Close: price, Volume: vol}
		return nil
	}

	if min.Equal(cb.currMinute) {
		if price > cb.candle.High {
			cb.candle.High = price
		}
		if price < cb.candle.Low {
			cb.candle.Low = price
		}
		cb.candle.Close = price
		cb.candle.Volume += vol
		return nil
	}

	finished := cb.candle
	cb.history = append(cb.history, finished)
	if len(cb.history) > cb.maxStore {
		cb.history = cb.history[len(cb.history)-cb.maxStore:]
	}

	cb.currMinute = min
	cb.candle = Candle{Time: min, Open: price, High: price, Low: price, Close: price, Volume: vol}
	return &finished
}

func (cb *CandleBuilder) GetCloses() []float64 {
	cb.Lock()
	defer cb.Unlock()
	closes := make([]float64, len(cb.history))
	for i, c := range cb.history {
		closes[i] = c.Close
	}
	return closes
}

func (cb *CandleBuilder) GetCandles() []Candle {
	cb.Lock()
	defer cb.Unlock()
	candles := make([]Candle, len(cb.history))
	copy(candles, cb.history)
	return candles
}

// ---------- INDICATORS ----------
func EMA(prices []float64, period int) []float64 {
	if len(prices) < period {
		return nil
	}
	k := 2.0 / (float64(period) + 1)
	ema := make([]float64, len(prices))
	ema[period-1] = SMA(prices[:period], period)[0] // seed with SMA
	for i := period; i < len(prices); i++ {
		ema[i] = (prices[i] * k) + (ema[i-1] * (1 - k))
	}
	return ema[period-1:] // align with last (len - period + 1) prices
}

func SMA(prices []float64, period int) []float64 {
	if len(prices) < period {
		return nil
	}
	n := len(prices)
	res := make([]float64, n-period+1)
	sum := 0.0
	for i := 0; i < period; i++ {
		sum += prices[i]
	}
	res[0] = sum / float64(period)
	for i := period; i < n; i++ {
		sum += prices[i] - prices[i-period]
		res[i-period+1] = sum / float64(period)
	}
	return res
}

func RSI(prices []float64, period int) []float64 {
	n := len(prices)
	if n <= period {
		return nil
	}
	gains := make([]float64, n)
	losses := make([]float64, n)
	for i := 1; i < n; i++ {
		diff := prices[i] - prices[i-1]
		if diff > 0 {
			gains[i] = diff
		} else {
			losses[i] = -diff
		}
	}
	avgGain := 0.0
	avgLoss := 0.0
	for i := 1; i <= period; i++ {
		avgGain += gains[i]
		avgLoss += losses[i]
	}
	avgGain /= float64(period)
	avgLoss /= float64(period)

	rsi := make([]float64, n)
	if avgLoss == 0 {
		rsi[period] = 100
	} else {
		rs := avgGain / avgLoss
		rsi[period] = 100 - (100 / (1 + rs))
	}

	for i := period + 1; i < n; i++ {
		avgGain = (avgGain*float64(period-1) + gains[i]) / float64(period)
		avgLoss = (avgLoss*float64(period-1) + losses[i]) / float64(period)
		if avgLoss == 0 {
			rsi[i] = 100
		} else {
			rs := avgGain / avgLoss
			rsi[i] = 100 - (100 / (1 + rs))
		}
	}
	return rsi[period:] // align: first valid RSI at index `period`
}

// Golden/Death Cross using EMA
func DetectGoldenCross(closes []float64, shortP, longP int) (golden, death bool) {
	if len(closes) < longP+1 {
		return false, false
	}
	emaShort := EMA(closes, shortP)
	emaLong := EMA(closes, longP)
	if len(emaShort) < 2 || len(emaLong) < 2 {
		return false, false
	}
	// Align: both EMAs end at same candle
	prevShort := emaShort[len(emaShort)-2]
	prevLong := emaLong[len(emaLong)-2]
	currShort := emaShort[len(emaShort)-1]
	currLong := emaLong[len(emaLong)-1]

	golden = prevShort <= prevLong && currShort > currLong
	death = prevShort >= prevLong && currShort < currLong
	return golden, death
}

// Better Support/Resistance: recent swing lows/highs (simplified)
func FindSupportResistance(candles []Candle, lookback int) (float64, float64) {
	if len(candles) == 0 {
		return 0, 0
	}
	if lookback > len(candles) {
		lookback = len(candles)
	}
	start := len(candles) - lookback
	support := math.MaxFloat64
	resistance := -math.MaxFloat64
	for i := start; i < len(candles); i++ {
		if candles[i].Low < support {
			support = candles[i].Low
		}
		if candles[i].High > resistance {
			resistance = candles[i].High
		}
	}
	return support, resistance
}

// ---------- MAIN ----------
func connectAndRun(cb *CandleBuilder) {
	for {
		u := url.URL{Scheme: "wss", Host: "ws.finnhub.io", Path: "/", RawQuery: "token=" + apiKey}
		fmt.Println("🔌 Connecting to Finnhub...")
		c, _, err := websocket.DefaultDialer.Dial(u.String(), nil)
		if err != nil {
			fmt.Printf("❌ Dial error: %v\n", err)
			time.Sleep(5 * time.Second)
			continue
		}

		sub := wsSubscribe{Type: "subscribe", Symbol: symbol}
		if err := c.WriteJSON(sub); err != nil {
			fmt.Printf("❌ Subscribe error: %v\n", err)
			c.Close()
			time.Sleep(2 * time.Second)
			continue
		}
		fmt.Printf("✅ Subscribed to %s at %s\n", symbol, time.Now().Format("15:04:05"))

		done := make(chan struct{})
		go func() {
			defer close(done)
			for {
				_, msg, err := c.ReadMessage()
				if err != nil {
					fmt.Printf("❌ Read error: %v\n", err)
					return
				}
				var m fhMsg
				if err := json.Unmarshal(msg, &m); err != nil {
					continue
				}
				// ✅ FIX: Only process "trade" messages
				if m.Type != "trade" {
					continue
				}
				for _, d := range m.Data {
					if comp := cb.AddTick(d.P, d.T, d.V); comp != nil {
						go analyzeAndLog(cb, *comp)
					}
				}
			}
		}()

		interrupt := make(chan os.Signal, 1)
		signal.Notify(interrupt, os.Interrupt, syscall.SIGTERM)
		select {
		case <-done:
			fmt.Println("⚠️ Connection closed. Reconnecting...")
		case <-interrupt:
			fmt.Println("\n🛑 Shutting down...")
			c.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
			time.Sleep(time.Second)
			c.Close()
			return
		}
		c.Close()
		time.Sleep(3 * time.Second)
	}
}

func analyzeAndLog(cb *CandleBuilder, finished Candle) {
	candles := cb.GetCandles()
	if len(candles) < 200 {
		fmt.Printf("🕒 %s | Not enough data (%d candles)\n", finished.Time.Format("15:04:05"), len(candles))
		return
	}

	closes := cb.GetCloses()
	rsiAll := RSI(closes, rsiPeriod)
	if len(rsiAll) == 0 {
		return
	}
	curRSI := rsiAll[len(rsiAll)-1]

	golden, death := DetectGoldenCross(closes, emaShortPeriod, emaLongPeriod)

	bullishEngulf, bearishEngulf := false, false
	if len(candles) >= 2 {
		prev, curr := candles[len(candles)-2], candles[len(candles)-1]
		bullishEngulf = prev.Close < prev.Open && curr.Close > curr.Open &&
			curr.Open < prev.Close && curr.Close > prev.Open
		bearishEngulf = prev.Close > prev.Open && curr.Close < curr.Open &&
			curr.Open > prev.Close && curr.Close < prev.Open
	}

	support, resistance := FindSupportResistance(candles, srLookback)
	price := finished.Close
	tolerance := 0.002 // 0.2% tolerance

	nearSupport := price <= support*(1+tolerance)
	nearResistance := price >= resistance*(1-tolerance)

	// LOG
	fmt.Printf("🕒 %s | Price: %.5f | RSI: %.1f | S: %.2f | R: %.2f\n",
		finished.Time.Format("15:04:05"), price, curRSI, support, resistance)

	if nearSupport {
		fmt.Println("🟢 Near SUPPORT")
	}
	if nearResistance {
		fmt.Println("🔴 Near RESISTANCE")
	}
	if curRSI > 70 {
		fmt.Println("⚠️ RSI > 70 (Overbought)")
	}
	if curRSI < 30 {
		fmt.Println("⚠️ RSI < 30 (Oversold)")
	}
	if golden {
		fmt.Println("📈 Golden Cross (Bullish)")
	}
	if death {
		fmt.Println("📉 Death Cross (Bearish)")
	}
	if bullishEngulf {
		fmt.Println("🟢 Bullish Engulfing")
	}
	if bearishEngulf {
		fmt.Println("🔴 Bearish Engulfing")
	}

	// 🔥 ENHANCED SIGNAL LOGIC
	signal := "NEUTRAL"
	buyCondition := (golden || nearSupport) && curRSI < 55 && bullishEngulf
	sellCondition := (death || nearResistance) && curRSI > 45 && bearishEngulf

	if buyCondition {
		signal = "🟢 STRONG BUY"
	} else if sellCondition {
		signal = "🔴 STRONG SELL"
	}

	fmt.Printf("🎯 FINAL SIGNAL: %s\n", signal)
	fmt.Println(strings.Repeat("-", 50))
}

func main() {
	if apiKey == "" {
		log.Fatal("Set FINNHUB_KEY environment variable")
	}
	if symbol == "" {
		log.Fatal("Symbol not set")
	}

	fmt.Println("🚀 Starting Advanced Forex Signal Bot...")
	fmt.Printf("Symbol: %s | Strategy: EMA+RSI+Price Action\n", symbol)
	cb := NewCandleBuilder(500)
	connectAndRun(cb)
}
