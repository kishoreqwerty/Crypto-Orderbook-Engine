package engine

import (
	"fmt"
	"testing"
	"time"

	"orderbook/internal/models"
)

func BenchmarkOrderMatching(b *testing.B) {
	tradeCh := make(chan []models.Trade, 10000)
	diffCh := make(chan models.OrderBookDiff, 10000)
	book := NewOrderBook("BTC-USDT", tradeCh, diffCh)

	// pre-seed the book with sell orders
	for i := 0; i < 1000; i++ {
		price := 50000.0 + float64(i)*10
		order := &models.Order{
			Symbol:   "BTC-USDT",
			Side:     models.Sell,
			Type:     models.Limit,
			Price:    price,
			Quantity: 1.0,
		}
		book.PlaceOrder(order)
	}

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		order := &models.Order{
			Symbol:   "BTC-USDT",
			Side:     models.Buy,
			Type:     models.Limit,
			Price:    50000.0 + float64(i%100)*10,
			Quantity: 0.1,
		}
		book.PlaceOrder(order)
	}
}

func TestMatchingEngine_LimitOrder(t *testing.T) {
	tradeCh := make(chan []models.Trade, 100)
	diffCh := make(chan models.OrderBookDiff, 100)
	book := NewOrderBook("BTC-USDT", tradeCh, diffCh)

	// place a sell order
	sell := &models.Order{
		Symbol:   "BTC-USDT",
		Side:     models.Sell,
		Type:     models.Limit,
		Price:    50000.0,
		Quantity: 1.0,
	}
	_, err := book.PlaceOrder(sell)
	if err != nil {
		t.Fatalf("place sell: %v", err)
	}

	// place a matching buy
	buy := &models.Order{
		Symbol:   "BTC-USDT",
		Side:     models.Buy,
		Type:     models.Limit,
		Price:    50000.0,
		Quantity: 1.0,
	}
	trades, err := book.PlaceOrder(buy)
	if err != nil {
		t.Fatalf("place buy: %v", err)
	}

	if len(trades) != 1 {
		t.Fatalf("expected 1 trade, got %d", len(trades))
	}
	if trades[0].Quantity != 1.0 {
		t.Errorf("expected trade qty 1.0, got %f", trades[0].Quantity)
	}
	if trades[0].Price != 50000.0 {
		t.Errorf("expected trade price 50000, got %f", trades[0].Price)
	}
}

func TestMatchingEngine_PartialFill(t *testing.T) {
	tradeCh := make(chan []models.Trade, 100)
	diffCh := make(chan models.OrderBookDiff, 100)
	book := NewOrderBook("ETH-USDT", tradeCh, diffCh)

	sell := &models.Order{
		Symbol:   "ETH-USDT",
		Side:     models.Sell,
		Type:     models.Limit,
		Price:    3000.0,
		Quantity: 2.0,
	}
	book.PlaceOrder(sell)

	buy := &models.Order{
		Symbol:   "ETH-USDT",
		Side:     models.Buy,
		Type:     models.Limit,
		Price:    3000.0,
		Quantity: 1.0,
	}
	trades, _ := book.PlaceOrder(buy)

	if len(trades) != 1 {
		t.Fatalf("expected 1 trade, got %d", len(trades))
	}
	if trades[0].Quantity != 1.0 {
		t.Errorf("expected partial fill of 1.0, got %f", trades[0].Quantity)
	}
}

func TestMatchingEngine_Throughput(t *testing.T) {
	tradeCh := make(chan []models.Trade, 100000)
	diffCh := make(chan models.OrderBookDiff, 100000)
	book := NewOrderBook("BTC-USDT", tradeCh, diffCh)

	// seed asks
	for i := 0; i < 500; i++ {
		book.PlaceOrder(&models.Order{
			Symbol:   "BTC-USDT",
			Side:     models.Sell,
			Type:     models.Limit,
			Price:    50000.0 + float64(i)*5,
			Quantity: 1.0,
		})
	}

	n := 10000
	start := time.Now()
	for i := 0; i < n; i++ {
		book.PlaceOrder(&models.Order{
			Symbol:   "BTC-USDT",
			Side:     models.Buy,
			Type:     models.Limit,
			Price:    49000.0 + float64(i%100),
			Quantity: 0.1,
		})
	}
	elapsed := time.Since(start)
	opsPerSec := float64(n) / elapsed.Seconds()
	fmt.Printf("[throughput] %d orders in %v → %.0f orders/sec\n", n, elapsed, opsPerSec)

	if opsPerSec < 100000 {
		t.Logf("warning: throughput %.0f ops/sec below 100k threshold", opsPerSec)
	}
}

func TestCancelOrder(t *testing.T) {
	tradeCh := make(chan []models.Trade, 100)
	diffCh := make(chan models.OrderBookDiff, 100)
	book := NewOrderBook("BTC-USDT", tradeCh, diffCh)

	order := &models.Order{
		Symbol:   "BTC-USDT",
		Side:     models.Buy,
		Type:     models.Limit,
		Price:    48000.0,
		Quantity: 1.0,
	}
	book.PlaceOrder(order)

	if !book.CancelOrder(order.ID) {
		t.Fatal("expected cancel to succeed")
	}
	if book.CancelOrder(order.ID) {
		t.Fatal("expected second cancel to fail")
	}
}
