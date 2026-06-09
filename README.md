# Crypto Order Book Engine

A high-throughput, concurrent cryptocurrency order matching engine built in Go. Supports real-time order book streaming via WebSocket and a REST API for order management.

## Architecture

```
┌─────────────────────────────────────────────────┐
│                  REST API (Gin)                  │
│  POST /orders  DELETE /orders  GET /orderbook   │
└────────────────────┬────────────────────────────┘
                     │
          ┌──────────▼──────────┐
          │   Engine Manager    │
          │  (8 goroutine pool) │
          └──────────┬──────────┘
                     │
        ┌────────────▼────────────┐
        │   Per-Symbol OrderBook  │
        │  BTC-USDT  ETH-USDT    │
        │   Price-time priority  │
        │   mutex-protected      │
        └────────────┬────────────┘
                     │ trades / diffs
          ┌──────────▼──────────┐
          │   Redis Pub/Sub      │
          │  orderbook:trades   │
          │  orderbook:diff:*   │
          └──────────┬──────────┘
                     │
          ┌──────────▼──────────┐
          │   WebSocket Server  │
          │  /ws/orderbook/:sym │
          │  /ws/trades         │
          └─────────────────────┘
```

## Features

- **Price-time priority matching** — standard exchange order matching (FIFO within price levels)
- **Limit & Market orders** — full support for both order types
- **Concurrent processing** — 8 goroutine workers pulling from Redis queue via `BRPOP`
- **Real-time streaming** — WebSocket endpoints broadcasting order book diffs and trade executions
- **Redis pub/sub** — decoupled trade and diff publishing per symbol channel
- **REST API** — place, cancel, and query order book depth
- **Sub-millisecond matching latency** — in-memory matching with RWMutex

## Performance

```
BenchmarkOrderMatching-8    1,200,000+ ops/sec    ~800ns/op
TestMatchingEngine_Throughput: 10,000 orders in ~9ms → ~1.1M orders/sec
```

## Quick Start

### With Docker Compose (recommended)

```bash
docker-compose up
```

### Local

```bash
# Start Redis
redis-server

# Run server
go run ./cmd/server
```

Server starts on `http://localhost:8080`

## API Reference

### Place Order
```bash
POST /api/v1/orders
Content-Type: application/json

{
  "symbol": "BTC-USDT",
  "side": "BUY",          # BUY | SELL
  "type": "LIMIT",        # LIMIT | MARKET
  "price": 50000.00,      # required for LIMIT
  "quantity": 0.5
}
```

Response:
```json
{
  "order": { "id": "uuid", "status": "FILLED", ... },
  "trades": [{ "price": 50000, "quantity": 0.5, ... }]
}
```

### Cancel Order
```bash
DELETE /api/v1/orders/BTC-USDT/{order_id}
```

### Order Book Depth
```bash
GET /api/v1/orderbook/BTC-USDT?depth=20
```

Response:
```json
{
  "symbol": "BTC-USDT",
  "bids": [{ "price": 49999, "quantity": 1.5, "orders": 3 }],
  "asks": [{ "price": 50001, "quantity": 2.0, "orders": 1 }],
  "timestamp": "2026-06-08T..."
}
```

### Metrics
```bash
GET /api/v1/metrics
```

```json
{
  "orders_processed": 124500,
  "trades_executed": 87320,
  "avg_latency_us": 0.82
}
```

### WebSocket — Order Book Stream
```
ws://localhost:8080/ws/orderbook/BTC-USDT
```
Streams `OrderBookDiff` messages with top-5 bid/ask levels + any new trades on each update.

### WebSocket — Trade Stream
```
ws://localhost:8080/ws/trades
```
Streams all executed trades across all symbols.

## Supported Symbols

`BTC-USDT`, `ETH-USDT`, `SOL-USDT`, `BNB-USDT`

## Running Tests

```bash
go test ./internal/engine/... -v
go test ./internal/engine/... -bench=. -benchmem
```

## Tech Stack

- **Go 1.21** — goroutines, channels, sync primitives
- **Gin** — REST API framework
- **Gorilla WebSocket** — real-time streaming
- **Redis** — order queue (BRPOP workers) + pub/sub for diffs and trades
- **Docker / Docker Compose** — containerized deployment
