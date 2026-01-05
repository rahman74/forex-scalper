package indicators

func CalculateMA(prices []float64, period int) []float64 {
	if len(prices) < period {
		return nil
	}
	ma := make([]float64, len(prices)-period+1)
	sum := 0.0
	for i := 0; i < period; i++ {
		sum += prices[i]
	}
	ma[0] = sum / float64(period)
	for i := period; i < len(prices); i++ {
		sum = sum - prices[i-period] + prices[i]
		ma[i-period+1] = sum / float64(period)
	}
	return ma
}

func DetectGoldenCross(maShort, maLong []float64) bool {
	if len(maShort) < 2 || len(maLong) < 2 {
		return false
	}
	prevShort, currShort := maShort[len(maShort)-2], maShort[len(maShort)-1]
	prevLong, currLong := maLong[len(maLong)-2], maLong[len(maLong)-1]
	return prevShort <= prevLong && currShort > currLong
}

func DetectDeathCross(maShort, maLong []float64) bool {
	if len(maShort) < 2 || len(maLong) < 2 {
		return false
	}
	prevShort, currShort := maShort[len(maShort)-2], maShort[len(maShort)-1]
	prevLong, currLong := maLong[len(maLong)-2], maLong[len(maLong)-1]
	return prevShort >= prevLong && currShort < currLong
}
