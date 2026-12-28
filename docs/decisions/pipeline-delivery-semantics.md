# Quyết định: Delivery semantics của pipeline log là at-least-once

**Date:** 2026-12-26
**Status:** Accepted

## Bối cảnh

Log đi qua hai chặng, mỗi chặng có một điểm xác nhận:

```
SDK → API ──produce──► Redpanda ──consume──► Processor ──insert──► ClickHouse / DLQ
          ◄──── ack ────┘                ▲                        │
                                         └──── commit offset ◄────┘
```

- **Chặng 1 (task 18):** API chỉ trả 202 sau khi Redpanda ack bản ghi.
- **Chặng 2 (task 19):** trước đây processor dùng autocommit mặc định của franz-go. Cơ chế này commit offset của các record đã poll, bất kể batch đã vào ClickHouse hay chưa. Khi ClickHouse và DLQ cùng lỗi, hoặc processor crash sau autocommit, offset bị commit vượt qua log chưa được lưu → **mất log** mà không để lại dấu vết.

Cần chốt pipeline đảm bảo gì cho người gửi log.

## Quyết định

Pipeline đảm bảo **at-least-once**: không mất log, nhưng có thể trùng.

- Processor dùng `kgo.DisableAutoCommit()` và chỉ gọi `CommitRecords` **sau khi** mọi record của batch đã vào ClickHouse hoặc DLQ.
- Khi ClickHouse và DLQ cùng lỗi, processor giữ batch trong RAM và retry mãi với backoff, không poll tiếp, không commit.
- Khi có rebalance trong lúc retry, processor nhường rebalance (`BlockRebalanceOnPoll` + `AllowRebalance`), bỏ phần batch thuộc partition bị thu hồi, không commit phần đó.
- Log trùng trong ClickHouse được loại bằng dedup theo `id` ở **task 20**.

Chi tiết: `docs/specs/2026-12-21-processor-manual-commit.md`.

## Lý do

- Mất log là lỗi nghiêm trọng nhất của một hệ thống log: user không search được và không có cách khôi phục. Log trùng thì sửa được bằng dedup.
- Đổi thứ tự thành "lưu xong rồi mới commit" biến mọi crash giữa hai bước thành **trùng** thay vì **mất**.
- Redpanda đã là nơi lưu bền: chưa commit thì đọc lại được, không cần buffer riêng.

## Phương án thay thế

- **Exactly-once (insert ClickHouse và commit offset trong một transaction)**: không khả thi. Đây là hai hệ thống riêng, không có bên điều phối transaction chung, và khi crash thì không còn code nào chạy để rollback. Hướng thay thế là at-least-once + ghi idempotent (task 20) = effectively-once.
- **Giữ autocommit (at-most-once)**: đơn giản nhưng mất log khi ClickHouse/DLQ lỗi hoặc khi crash.
- **Bỏ qua batch lỗi và commit khi cả ClickHouse lẫn DLQ cùng chết**: pipeline chạy tiếp, nhưng mất log.

## Hệ quả

- Log có thể **trùng** khi: crash giữa lúc lưu xong và lúc commit; commit lỗi rồi crash; rebalance trong lúc retry; shutdown khi batch mới xong một phần; DLQ mới publish được một phần.
- Khi cả ClickHouse lẫn DLQ cùng chết, partition **đứng lại** cho tới khi một trong hai sống lại; health check `processor` báo `ErrStalled` sau `StallThreshold`.
- "Không mất log" chỉ đúng khi retention của topic dài hơn thời gian ClickHouse và DLQ cùng chết (cấu hình retention thuộc task 22).
- Live tail consumer vẫn dùng autocommit: nó chỉ để xem real-time, chấp nhận mất.

## Liên quan

- `app/api/internal/modules/ingestion/processor.go`
- `docs/specs/2026-12-21-processor-manual-commit.md`
- Task 18 (ack ở chặng 1), task 20 (dedup), task 22 (retention)
