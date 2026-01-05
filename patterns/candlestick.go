package patterns

type Candle struct {
	Open, High, Low, Close float64
}

func IsBullishEngulfing(candles []Candle) bool {
	if len(candles) < 2 {
		return false
	}
	prev, curr := candles[len(candles)-2], candles[len(candles)-1]
	return prev.Close < prev.Open && // bearish sebelumnya
		curr.Close > curr.Open && // bullish sekarang
		curr.Open < prev.Close &&
		curr.Close > prev.Open
}

func IsBearishEngulfing(candles []Candle) bool {
	if len(candles) < 2 {
		return false
	}
	prev, curr := candles[len(candles)-2], candles[len(candles)-1]
	return prev.Close > prev.Open && // bullish sebelumnya
		curr.Close < curr.Open && // bearish sekarang
		curr.Open > prev.Close &&
		curr.Close < prev.Open
}
