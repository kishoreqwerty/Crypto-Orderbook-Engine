package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
	"orderbook/internal/models"
)

const (
	OrderQueueKey  = "orderbook:orders"
	TradeChannel   = "orderbook:trades"
	DiffChannel    = "orderbook:diff:%s"
	OrderWorkers   = 8
)

type Metrics struct {
	OrdersProcessed atomic.Int64
	TradesExecuted  atomic.Int64
	TotalLatencyNs  atomic.Int64
}

type Manager struct {
	books   map[string]*OrderBook
	mu      sync.RWMutex
	rdb     *redis.Client
	tradeCh chan []models.Trade
	diffCh  chan models.OrderBookDiff
	metrics *Metrics
	ctx     context.Context
	cancel  context.CancelFunc
}

func NewManager(rdb *redis.Client) *Manager {
	ctx, cancel := context.WithCancel(context.Background())
	m := &Manager{
		books:   make(map[string]*OrderBook),
		rdb:     rdb,
		tradeCh: make(chan []models.Trade, 1000),
		diffCh:  make(chan models.OrderBookDiff, 1000),
		metrics: &Metrics{},
		ctx:     ctx,
		cancel:  cancel,
	}
	return m
}

func (m *Manager) Start(symbols []string) {
	// init order books for each symbol
	for _, sym := range symbols {
		m.mu.Lock()
		m.books[sym] = NewOrderBook(sym, m.tradeCh, m.diffCh)
		m.mu.Unlock()
		log.Printf("[engine] initialized order book for %s", sym)
	}

	// start worker goroutines reading from Redis queue
	for i := 0; i < OrderWorkers; i++ {
		go m.orderWorker(i)
	}

	// start trade publisher
	go m.tradePublisher()

	// start diff publisher
	go m.diffPublisher()

	log.Printf("[engine] started %d order workers", OrderWorkers)
}

func (m *Manager) Stop() {
	m.cancel()
}

// PlaceDirect places an order directly (used by REST API)
func (m *Manager) PlaceDirect(order *models.Order) ([]models.Trade, error) {
	start := time.Now()

	m.mu.RLock()
	book, ok := m.books[order.Symbol]
	m.mu.RUnlock()

	if !ok {
		return nil, fmt.Errorf("unknown symbol: %s", order.Symbol)
	}

	trades, err := book.PlaceOrder(order)
	if err != nil {
		return nil, err
	}

	latency := time.Since(start).Nanoseconds()
	m.metrics.OrdersProcessed.Add(1)
	m.metrics.TradesExecuted.Add(int64(len(trades)))
	m.metrics.TotalLatencyNs.Add(latency)

	return trades, nil
}

// Enqueue pushes an order to Redis queue for async processing
func (m *Manager) Enqueue(ctx context.Context, order *models.Order) error {
	data, err := json.Marshal(order)
	if err != nil {
		return err
	}
	return m.rdb.LPush(ctx, OrderQueueKey, data).Err()
}

// CancelOrder cancels by ID across all books
func (m *Manager) CancelOrder(symbol, orderID string) bool {
	m.mu.RLock()
	book, ok := m.books[symbol]
	m.mu.RUnlock()
	if !ok {
		return false
	}
	return book.CancelOrder(orderID)
}

// Snapshot returns the order book depth for a symbol
func (m *Manager) Snapshot(symbol string, depth int) (*models.OrderBookSnapshot, error) {
	m.mu.RLock()
	book, ok := m.books[symbol]
	m.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("unknown symbol: %s", symbol)
	}
	snap := book.Snapshot(depth)
	return &snap, nil
}

func (m *Manager) GetMetrics() map[string]interface{} {
	processed := m.metrics.OrdersProcessed.Load()
	trades := m.metrics.TradesExecuted.Load()
	totalNs := m.metrics.TotalLatencyNs.Load()

	avgLatencyUs := float64(0)
	if processed > 0 {
		avgLatencyUs = float64(totalNs) / float64(processed) / 1000.0
	}

	return map[string]interface{}{
		"orders_processed":   processed,
		"trades_executed":    trades,
		"avg_latency_us":     avgLatencyUs,
	}
}

// orderWorker reads orders from Redis queue and processes them
func (m *Manager) orderWorker(id int) {
	log.Printf("[worker-%d] started", id)
	for {
		select {
		case <-m.ctx.Done():
			return
		default:
			result, err := m.rdb.BRPop(m.ctx, time.Second, OrderQueueKey).Result()
			if err != nil {
				continue
			}
			if len(result) < 2 {
				continue
			}

			var order models.Order
			if err := json.Unmarshal([]byte(result[1]), &order); err != nil {
				log.Printf("[worker-%d] bad order payload: %v", id, err)
				continue
			}

			start := time.Now()
			m.mu.RLock()
			book, ok := m.books[order.Symbol]
			m.mu.RUnlock()

			if !ok {
				log.Printf("[worker-%d] unknown symbol %s", id, order.Symbol)
				continue
			}

			_, err = book.PlaceOrder(&order)
			if err != nil {
				log.Printf("[worker-%d] match error: %v", id, err)
				continue
			}

			latency := time.Since(start).Nanoseconds()
			m.metrics.OrdersProcessed.Add(1)
			m.metrics.TotalLatencyNs.Add(latency)
		}
	}
}

// tradePublisher publishes executed trades to Redis pub/sub
func (m *Manager) tradePublisher() {
	for {
		select {
		case <-m.ctx.Done():
			return
		case trades := <-m.tradeCh:
			data, err := json.Marshal(trades)
			if err != nil {
				continue
			}
			m.rdb.Publish(m.ctx, TradeChannel, data)
			m.metrics.TradesExecuted.Add(int64(len(trades)))
		}
	}
}

// diffPublisher publishes order book diffs per symbol
func (m *Manager) diffPublisher() {
	for {
		select {
		case <-m.ctx.Done():
			return
		case diff := <-m.diffCh:
			data, err := json.Marshal(diff)
			if err != nil {
				continue
			}
			ch := fmt.Sprintf(DiffChannel, diff.Symbol)
			m.rdb.Publish(m.ctx, ch, data)
		}
	}
}
