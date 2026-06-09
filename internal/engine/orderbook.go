package engine

import (
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
	"orderbook/internal/models"
)

// PriceLevelOrders holds all orders at a given price
type PriceLevelOrders struct {
	Price  float64
	Orders []*models.Order
}

// OrderBook holds the bid/ask sides for one symbol
type OrderBook struct {
	symbol string
	mu     sync.RWMutex

	// bids: sorted descending by price
	bids []*PriceLevelOrders
	// asks: sorted ascending by price
	asks []*PriceLevelOrders

	// fast lookup by order ID
	orderIndex map[string]*models.Order

	tradeCh chan []models.Trade
	diffCh  chan models.OrderBookDiff
}

func NewOrderBook(symbol string, tradeCh chan []models.Trade, diffCh chan models.OrderBookDiff) *OrderBook {
	return &OrderBook{
		symbol:     symbol,
		bids:       make([]*PriceLevelOrders, 0),
		asks:       make([]*PriceLevelOrders, 0),
		orderIndex: make(map[string]*models.Order),
		tradeCh:    tradeCh,
		diffCh:     diffCh,
	}
}

// PlaceOrder matches and/or queues an order, returns resulting trades
func (ob *OrderBook) PlaceOrder(order *models.Order) ([]models.Trade, error) {
	ob.mu.Lock()
	defer ob.mu.Unlock()

	order.ID = uuid.New().String()
	order.Status = models.Open
	order.CreatedAt = time.Now()
	order.UpdatedAt = time.Now()

	var trades []models.Trade

	if order.Type == models.Market {
		trades = ob.matchMarket(order)
	} else {
		trades = ob.matchLimit(order)
		if order.Remaining() > 0 {
			ob.addToBook(order)
			ob.orderIndex[order.ID] = order
		}
	}

	// publish diff
	diff := ob.buildDiff(trades)
	select {
	case ob.diffCh <- diff:
	default:
	}

	if len(trades) > 0 {
		select {
		case ob.tradeCh <- trades:
		default:
		}
	}

	return trades, nil
}

// CancelOrder removes an order from the book
func (ob *OrderBook) CancelOrder(orderID string) bool {
	ob.mu.Lock()
	defer ob.mu.Unlock()

	order, exists := ob.orderIndex[orderID]
	if !exists {
		return false
	}

	order.Status = models.Cancelled
	order.UpdatedAt = time.Now()
	ob.removeFromBook(order)
	delete(ob.orderIndex, orderID)
	return true
}

// Snapshot returns current bid/ask depth
func (ob *OrderBook) Snapshot(depth int) models.OrderBookSnapshot {
	ob.mu.RLock()
	defer ob.mu.RUnlock()

	snap := models.OrderBookSnapshot{
		Symbol:    ob.symbol,
		Timestamp: time.Now(),
	}

	for i, lvl := range ob.bids {
		if i >= depth {
			break
		}
		qty := 0.0
		for _, o := range lvl.Orders {
			qty += o.Remaining()
		}
		snap.Bids = append(snap.Bids, models.PriceLevel{
			Price:    lvl.Price,
			Quantity: qty,
			Orders:   len(lvl.Orders),
		})
	}

	for i, lvl := range ob.asks {
		if i >= depth {
			break
		}
		qty := 0.0
		for _, o := range lvl.Orders {
			qty += o.Remaining()
		}
		snap.Asks = append(snap.Asks, models.PriceLevel{
			Price:    lvl.Price,
			Quantity: qty,
			Orders:   len(lvl.Orders),
		})
	}

	return snap
}

// matchLimit tries to fill a limit order against the opposite side
func (ob *OrderBook) matchLimit(order *models.Order) []models.Trade {
	var trades []models.Trade

	if order.Side == models.Buy {
		for len(ob.asks) > 0 && order.Remaining() > 0 {
			bestAsk := ob.asks[0]
			if bestAsk.Price > order.Price {
				break
			}
			trades = append(trades, ob.fillAgainstLevel(order, bestAsk)...)
			if len(bestAsk.Orders) == 0 {
				ob.asks = ob.asks[1:]
			}
		}
	} else {
		for len(ob.bids) > 0 && order.Remaining() > 0 {
			bestBid := ob.bids[0]
			if bestBid.Price < order.Price {
				break
			}
			trades = append(trades, ob.fillAgainstLevel(order, bestBid)...)
			if len(bestBid.Orders) == 0 {
				ob.bids = ob.bids[1:]
			}
		}
	}

	return trades
}

// matchMarket fills a market order at best available price
func (ob *OrderBook) matchMarket(order *models.Order) []models.Trade {
	var trades []models.Trade

	if order.Side == models.Buy {
		for len(ob.asks) > 0 && order.Remaining() > 0 {
			bestAsk := ob.asks[0]
			trades = append(trades, ob.fillAgainstLevel(order, bestAsk)...)
			if len(bestAsk.Orders) == 0 {
				ob.asks = ob.asks[1:]
			}
		}
	} else {
		for len(ob.bids) > 0 && order.Remaining() > 0 {
			bestBid := ob.bids[0]
			trades = append(trades, ob.fillAgainstLevel(order, bestBid)...)
			if len(bestBid.Orders) == 0 {
				ob.bids = ob.bids[1:]
			}
		}
	}

	return trades
}

func (ob *OrderBook) fillAgainstLevel(taker *models.Order, level *PriceLevelOrders) []models.Trade {
	var trades []models.Trade

	i := 0
	for i < len(level.Orders) && taker.Remaining() > 0 {
		maker := level.Orders[i]
		fillQty := min(taker.Remaining(), maker.Remaining())

		trade := models.Trade{
			ID:          uuid.New().String(),
			Symbol:      ob.symbol,
			Price:       level.Price,
			Quantity:    fillQty,
			Timestamp:   time.Now(),
		}

		if taker.Side == models.Buy {
			trade.BuyOrderID = taker.ID
			trade.SellOrderID = maker.ID
		} else {
			trade.BuyOrderID = maker.ID
			trade.SellOrderID = taker.ID
		}

		taker.Filled += fillQty
		maker.Filled += fillQty
		taker.UpdatedAt = time.Now()
		maker.UpdatedAt = time.Now()

		if maker.Remaining() == 0 {
			maker.Status = models.Filled
			delete(ob.orderIndex, maker.ID)
			level.Orders = append(level.Orders[:i], level.Orders[i+1:]...)
		} else {
			maker.Status = models.Partial
			i++
		}

		if taker.Remaining() == 0 {
			taker.Status = models.Filled
		} else {
			taker.Status = models.Partial
		}

		trades = append(trades, trade)
	}

	return trades
}

func (ob *OrderBook) addToBook(order *models.Order) {
	if order.Side == models.Buy {
		ob.bids = insertLevel(ob.bids, order, true)
	} else {
		ob.asks = insertLevel(ob.asks, order, false)
	}
}

func insertLevel(levels []*PriceLevelOrders, order *models.Order, descending bool) []*PriceLevelOrders {
	for _, lvl := range levels {
		if lvl.Price == order.Price {
			lvl.Orders = append(lvl.Orders, order)
			return levels
		}
	}
	newLevel := &PriceLevelOrders{
		Price:  order.Price,
		Orders: []*models.Order{order},
	}
	levels = append(levels, newLevel)
	sort.Slice(levels, func(i, j int) bool {
		if descending {
			return levels[i].Price > levels[j].Price
		}
		return levels[i].Price < levels[j].Price
	})
	return levels
}

func (ob *OrderBook) removeFromBook(order *models.Order) {
	if order.Side == models.Buy {
		ob.bids = removeLevelOrder(ob.bids, order)
	} else {
		ob.asks = removeLevelOrder(ob.asks, order)
	}
}

func removeLevelOrder(levels []*PriceLevelOrders, order *models.Order) []*PriceLevelOrders {
	for i, lvl := range levels {
		if lvl.Price == order.Price {
			for j, o := range lvl.Orders {
				if o.ID == order.ID {
					lvl.Orders = append(lvl.Orders[:j], lvl.Orders[j+1:]...)
					break
				}
			}
			if len(lvl.Orders) == 0 {
				return append(levels[:i], levels[i+1:]...)
			}
			return levels
		}
	}
	return levels
}

func (ob *OrderBook) buildDiff(trades []models.Trade) models.OrderBookDiff {
	diff := models.OrderBookDiff{
		Symbol:    ob.symbol,
		Trades:    trades,
		Timestamp: time.Now(),
	}

	// top 5 bid/ask levels for diff
	for i, lvl := range ob.bids {
		if i >= 5 {
			break
		}
		qty := 0.0
		for _, o := range lvl.Orders {
			qty += o.Remaining()
		}
		diff.Bids = append(diff.Bids, models.PriceLevel{Price: lvl.Price, Quantity: qty, Orders: len(lvl.Orders)})
	}
	for i, lvl := range ob.asks {
		if i >= 5 {
			break
		}
		qty := 0.0
		for _, o := range lvl.Orders {
			qty += o.Remaining()
		}
		diff.Asks = append(diff.Asks, models.PriceLevel{Price: lvl.Price, Quantity: qty, Orders: len(lvl.Orders)})
	}

	return diff
}

func min(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
