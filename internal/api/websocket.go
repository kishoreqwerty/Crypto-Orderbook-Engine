package api

import (
	"context"
	"fmt"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin: func(r *http.Request) bool {
		return true // allow all origins for dev
	},
}

type WSHandler struct {
	rdb *redis.Client
}

func NewWSHandler(rdb *redis.Client) *WSHandler {
	return &WSHandler{rdb: rdb}
}

func (w *WSHandler) RegisterRoutes(r *gin.Engine) {
	r.GET("/ws/orderbook/:symbol", w.StreamOrderBook)
	r.GET("/ws/trades", w.StreamTrades)
}

// StreamOrderBook streams real-time order book diffs for a symbol
// GET /ws/orderbook/:symbol
func (w *WSHandler) StreamOrderBook(c *gin.Context) {
	symbol := c.Param("symbol")
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		log.Printf("[ws] upgrade error: %v", err)
		return
	}
	defer conn.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	channel := fmt.Sprintf("orderbook:diff:%s", symbol)
	pubsub := w.rdb.Subscribe(ctx, channel)
	defer pubsub.Close()

	log.Printf("[ws] client subscribed to %s", channel)

	// handle client disconnect
	go func() {
		for {
			_, _, err := conn.ReadMessage()
			if err != nil {
				cancel()
				return
			}
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case msg := <-pubsub.Channel():
			if err := conn.WriteMessage(websocket.TextMessage, []byte(msg.Payload)); err != nil {
				log.Printf("[ws] write error: %v", err)
				return
			}
		}
	}
}

// StreamTrades streams all executed trades across symbols
// GET /ws/trades
func (w *WSHandler) StreamTrades(c *gin.Context) {
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		log.Printf("[ws] upgrade error: %v", err)
		return
	}
	defer conn.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	pubsub := w.rdb.Subscribe(ctx, "orderbook:trades")
	defer pubsub.Close()

	log.Printf("[ws] client subscribed to trades")

	go func() {
		for {
			_, _, err := conn.ReadMessage()
			if err != nil {
				cancel()
				return
			}
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case msg := <-pubsub.Channel():
			if err := conn.WriteMessage(websocket.TextMessage, []byte(msg.Payload)); err != nil {
				log.Printf("[ws] write error: %v", err)
				return
			}
		}
	}
}
