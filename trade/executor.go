package trade

import "fmt"

type TradeExecutor struct {
	Symbol string
}

func (e *TradeExecutor) OpenBuy(lotSize float64) {
	fmt.Printf("[TRADE] 🟢 OPEN BUY on %s | Lot: %.2f\n", e.Symbol, lotSize)
	// Di sini Anda bisa panggil API broker: e.g., oanda.PlaceOrder(...)
}

func (e *TradeExecutor) OpenSell(lotSize float64) {
	fmt.Printf("[TRADE] 🔴 OPEN SELL on %s | Lot: %.2f\n", e.Symbol, lotSize)
}

func (e *TradeExecutor) CloseAll() {
	fmt.Printf("[TRADE] ⏹️ CLOSE ALL POSITIONS on %s\n", e.Symbol)
}
