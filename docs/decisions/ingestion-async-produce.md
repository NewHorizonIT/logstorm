# Quyết định: Dùng Async Produce cho Redpanda Producer
**Trạng thái:** Accepted

## Bối cảnh

Khi implement `RedpandaProducer.Publish`, cần chọn giữa `ProduceSync` (blocking) và `Produce` (async) của franz-go. Ingestion endpoint trả 202 Accepted — semantic là "đã nhận, chưa persist".

## Quyết định

Dùng async `Produce` với error callback. Handler trả 202 ngay sau khi enqueue record vào buffer của franz-go, không chờ broker ACK. Lỗi publish được log trong callback kèm `topic` và `project_id`.

## Lý do

- **Throughput cao hơn**: franz-go chủ động batch records trong buffer trước khi flush lên broker — hiệu quả hơn `ProduceSync` ở mọi mức concurrency thấp đến trung bình.
- **Latency thấp hơn**: HTTP handler không bị block chờ broker RTT.
- **Nhất quán với 202 Accepted**: semantic "queued" không cam kết persist ngay — blocking để lấy ACK là over-engineer.
- `ProduceSync` và `Produce` khác nhau không chỉ ở latency mà cả throughput do cơ chế batching.

## Phương án thay thế

- **ProduceSync** — có thể propagate lỗi lên HTTP (return 503), nhưng block handler, throughput thấp hơn do mỗi goroutine chờ ACK riêng lẻ.

## Hệ quả

- Lỗi publish Redpanda **không** được trả về client — client luôn nhận 202 kể cả khi broker down.
- Lỗi được log với context (`topic`, `project_id`) để monitoring.
- `Close()` phải gọi `Flush()` trước để drain pending records khi shutdown.

## Liên quan

- Relevant files: `app/api/internal/messaging/producer.go`
