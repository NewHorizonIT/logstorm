# LogStorm Go SDK

Go SDK for ingesting logs into LogStorm.

## Installation

```bash
go get github.com/NewHorizonIT/logstorm/packages/sdk-go
```

## Usage

```go
import sdkgo "github.com/NewHorizonIT/logstorm/packages/sdk-go"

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

## Timestamp limits

Each event is stamped with the local clock (`time.Now()`) when you log it. The API only accepts
timestamps inside this window, measured against server time:

- **Not older than the retention period (30 days).** Older logs would be deleted by retention
  right away, so they are rejected instead of silently lost. A log just inside the window is
  accepted but is still deleted when it reaches 30 days.
- **Not more than 15 minutes in the future.** This tolerates normal clock skew but catches
  misconfigured clocks and timezone bugs.

A batch is accepted or rejected as a whole: if any event is out of range, the API returns
`422 VALIDATION_ERROR` and stores none of the batch. The SDK does not retry; it drops the batch
and writes `logstorm: flush failed: unexpected status: 422` to stderr. If you see this, check the
host's clock (NTP) and timezone settings.

## License

[MIT](./LICENSE)
