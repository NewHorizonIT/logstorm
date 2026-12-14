# LogStorm Go SDK

Go SDK for ingesting logs into LogStorm.

## Installation

```bash
go get github.com/NewHorizonIT/logstorm-sdk-go
```

## Usage

```go
import sdkgo "github.com/NewHorizonIT/logstorm-sdk-go"

client, err := sdkgo.New("lsk_your_api_key",
    sdkgo.WithEndpoint("http://localhost:8080"),
    sdkgo.WithService("payment-service"),
    sdkgo.WithEnvironment("production"),
)
defer client.Shutdown(context.Background())

client.Info("user logged in", sdkgo.F("user_id", "123"))
client.Error("payment failed", sdkgo.F("order_id", "ord_456"))
```

The SDK buffers events and flushes in batches (default: 50 events every 500ms). Logs are dropped instead of blocking the caller when the buffer is full.

## License

[MIT](./LICENSE)
