package main

import (
	"log"
	"os"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"orderbook/internal/api"
	"orderbook/internal/engine"
)

func main() {
	redisAddr := os.Getenv("REDIS_ADDR")
	if redisAddr == "" {
		redisAddr = "localhost:6379"
	}

	rdb := redis.NewClient(&redis.Options{
		Addr: redisAddr,
	})

	// supported trading pairs
	symbols := []string{"BTC-USDT", "ETH-USDT", "SOL-USDT", "BNB-USDT"}

	mgr := engine.NewManager(rdb)
	mgr.Start(symbols)
	defer mgr.Stop()

	r := gin.Default()

	// CORS middleware
	r.Use(func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Content-Type")
		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(204)
			return
		}
		c.Next()
	})

	restHandler := api.NewHandler(mgr)
	restHandler.RegisterRoutes(r)

	wsHandler := api.NewWSHandler(rdb)
	wsHandler.RegisterRoutes(r)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	log.Printf("[server] listening on :%s", port)
	log.Printf("[server] symbols: %v", symbols)
	if err := r.Run(":" + port); err != nil {
		log.Fatalf("server error: %v", err)
	}
}
