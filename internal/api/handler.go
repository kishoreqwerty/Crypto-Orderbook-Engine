package api

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"orderbook/internal/engine"
	"orderbook/internal/models"
)

type Handler struct {
	manager *engine.Manager
}

func NewHandler(manager *engine.Manager) *Handler {
	return &Handler{manager: manager}
}

func (h *Handler) RegisterRoutes(r *gin.Engine) {
	v1 := r.Group("/api/v1")
	{
		v1.POST("/orders", h.PlaceOrder)
		v1.DELETE("/orders/:symbol/:id", h.CancelOrder)
		v1.GET("/orderbook/:symbol", h.GetOrderBook)
		v1.GET("/metrics", h.GetMetrics)
		v1.GET("/health", h.Health)
	}
}

// PlaceOrder godoc
// POST /api/v1/orders
// Body: { "symbol": "BTC-USDT", "side": "BUY", "type": "LIMIT", "price": 50000, "quantity": 0.5 }
func (h *Handler) PlaceOrder(c *gin.Context) {
	var order models.Order
	if err := c.ShouldBindJSON(&order); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if order.Symbol == "" || order.Quantity <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "symbol and quantity are required"})
		return
	}
	if order.Type == models.Limit && order.Price <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "limit orders require a price"})
		return
	}

	trades, err := h.manager.PlaceDirect(&order)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"order":  order,
		"trades": trades,
	})
}

// CancelOrder godoc
// DELETE /api/v1/orders/:symbol/:id
func (h *Handler) CancelOrder(c *gin.Context) {
	symbol := c.Param("symbol")
	orderID := c.Param("id")

	ok := h.manager.CancelOrder(symbol, orderID)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "order not found"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "order cancelled"})
}

// GetOrderBook godoc
// GET /api/v1/orderbook/:symbol?depth=20
func (h *Handler) GetOrderBook(c *gin.Context) {
	symbol := c.Param("symbol")
	depth := 20
	if d := c.Query("depth"); d != "" {
		if parsed, err := strconv.Atoi(d); err == nil && parsed > 0 {
			depth = parsed
		}
	}

	snap, err := h.manager.Snapshot(symbol, depth)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, snap)
}

// GetMetrics godoc
// GET /api/v1/metrics
func (h *Handler) GetMetrics(c *gin.Context) {
	c.JSON(http.StatusOK, h.manager.GetMetrics())
}

func (h *Handler) Health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}
