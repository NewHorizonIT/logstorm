// Package sdkgo is the Go SDK for sending logs to LogStorm.
//
// The package name is sdkgo, so import it with that name:
//
//	import sdkgo "github.com/NewHorizonIT/logstorm/packages/sdk-go"
//
// Create a Client with your workspace API key, log events with the level
// methods, and call Shutdown before your program exits so buffered events
// are flushed:
//
//	client, err := sdkgo.New("lsk_xxx",
//		sdkgo.WithService("payment-service"),
//		sdkgo.WithEnvironment("production"),
//	)
//	if err != nil {
//		log.Fatal(err)
//	}
//	defer client.Shutdown(context.Background())
//
//	client.Info("user logged in", sdkgo.F("user_id", "123"))
//
// Events are buffered and sent in batches (by default 50 events or every
// 500ms, whichever comes first). Logging never blocks the caller: when the
// buffer is full, new events are dropped.
package sdkgo
