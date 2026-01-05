package data

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

type Candle struct {
	Datetime string  `json:"datetime"`
	Open     float64 `json:"open,string"`
	High     float64 `json:"high,string"`
	Low      float64 `json:"low,string"`
	Close    float64 `json:"close,string"`
	Volume   float64 `json:"volume,string"`
}

type Response struct {
	Values []Candle `json:"values"`
	Status string   `json:"status"`
}

// FetchCandles ambil data OHLC dari Twelve Data
func FetchCandles(symbol, interval, apiKey string, limit int) ([]Candle, error) {
	url := fmt.Sprintf(
		"https://api.twelvedata.com/time_series?symbol=%s&interval=%s&outputsize=%d&apikey=%s",
		symbol, interval, limit, apiKey,
	)

	resp, err := http.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var data Response
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, err
	}

	// Urutkan candle dari lama ke baru
	for i, j := 0, len(data.Values)-1; i < j; i, j = i+1, j-1 {
		data.Values[i], data.Values[j] = data.Values[j], data.Values[i]
	}

	return data.Values, nil
}

func CandlesToPrices(candles []Candle) []float64 {
	prices := make([]float64, len(candles))
	for i, c := range candles {
		prices[i] = c.Close
	}
	return prices
}

func ParseTime(ts string) time.Time {
	t, _ := time.Parse("2006-01-02 15:04:05", ts)
	return t
}
