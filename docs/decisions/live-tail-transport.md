# Quyết định: Live Tail Transport — SSE + 1 Shared Redpanda Consumer + In-Memory Fan-Out
**Trạng thái:** Accepted

## Bối cảnh

LogStorm cần tính năng live tail để stream log event mới lên trình duyệt gần như real-time mà không cần refresh thủ công. Bốn phương án transport được đánh giá:

1. SSE polling ClickHouse
2. SSE + in-process fan-out kích hoạt bởi `LogProcessor` flush (sau khi write vào ClickHouse)
3. SSE + dedicated Redpanda consumer riêng mỗi SSE connection
4. SSE + 1 shared Redpanda consumer + in-memory fan-out (Phương án 3b)

Lựa chọn ảnh hưởng trực tiếp đến latency, chi phí cloud, tài nguyên broker và deployment topology.

Phương án 2 được chọn ban đầu, sau đó chuyển sang Phương án 3b sau khi so sánh với thực tiễn ngành (Datadog, Grafana Loki, Splunk) và đánh giá lại yêu cầu latency.

## Quyết định

Dùng **SSE + 1 shared Redpanda consumer + in-memory fan-out** (Phương án 3b).

Một goroutine `LiveTailConsumer` chạy song song với `LogProcessor`, đọc từ cùng topic `logstorm.logs` dưới consumer group riêng (`logstorm.livetail`). Nó bắt đầu từ offset mới nhất và broadcast event vào `Hub` in-memory. Mỗi SSE connection subscribe vào Hub được lọc theo `project_id`. Không cần thêm thành phần hạ tầng nào.

## Lý do

1. **Latency dưới 1 giây — chuẩn ngành** — Phương án 2 broadcast sau khi `LogProcessor.flush()` thành công, nghĩa là latency bị giới hạn bởi batch interval 5 giây (trung bình 2.5s, tệ nhất 5s). Điều này đủ để phá vỡ feedback loop trong quá trình development hoặc debug staging. Phương án 3b tap trực tiếp vào Redpanda — cùng điểm tap mà Loki (ingester), Datadog (intake) và Splunk (index buffer) sử dụng — cho latency dưới 1 giây. Mọi hệ thống observability production đều tap tại hoặc gần ingestion, không bao giờ tại cold storage.

2. **Chi phí cloud (loại Phương án 1)** — Phương án 1 cần một ClickHouse query mỗi poll cycle mỗi connection đang active. Với cloud pricing tính theo resource consumption, đây là chi phí đáng kể. Phương án 3b thay thế mọi poll query bằng một in-memory channel send.

3. **1 consumer group, không phải N (loại Phương án 3 gốc)** — Một consumer group dùng chung cho tất cả live tail session loại bỏ vấn đề N connections = N consumer groups. Phương án 3 gốc tạo một consumer group cho mỗi SSE connection; mỗi consumer đọc toàn bộ topic và bỏ qua các message không khớp; zombie consumer groups tích lũy trên broker nếu cleanup thất bại. Phương án 3b chỉ có đúng một consumer group dù có bao nhiêu user đang xem live tail.

4. **`LogProcessor` không bị thay đổi** — Khác với Phương án 2, Phương án 3b không cần bất kỳ thay đổi nào với `LogProcessor`. Pipeline ingestion vẫn độc lập. `LiveTailConsumer` là thành phần độc lập trong module `livetail`.

5. **Single-instance là deployment boundary đúng đắn** — Các deployment mục tiêu (cá nhân, team, nội bộ công ty) là single-instance. Giới hạn in-memory Hub áp dụng như nhau cho cả Phương án 2 và 3b. Upgrade path (Redis Pub/Sub) đã được document và interface `Hub` isolate sự thay đổi; `LiveTailConsumer`, SSE handler và frontend đều không bị ảnh hưởng.

## Phương án thay thế

- **Phương án 1 — SSE polling ClickHouse** — Bị loại: chi phí tăng tuyến tính theo số connection; latency bằng flush interval 5s cộng thêm thời gian thực thi query; query cold storage cho tính năng "live".

- **Phương án 2 — Fan-out từ LogProcessor sau flush** — Bị loại: latency bị giới hạn bởi batch interval 5s (trung bình 2.5s); đủ dùng cho auto-refresh nhưng phá vỡ feedback loop của live tail trong development và staging. Yêu cầu sửa đổi `LogProcessor`. Mọi hệ thống tương đương (Loki, Datadog, Splunk) đều tap trước cold storage, không phải sau.

- **Phương án 3 — Redpanda consumer riêng mỗi connection** — Bị loại: N consumer group cho N connection; mỗi consumer đọc toàn bộ topic và bỏ qua message không khớp; consumer group cleanup khi disconnect là rủi ro resource leak ở mức broker.

## Hệ quả

- Latency live tail dưới 1 giây kể từ khi SDK publish lên Redpanda.
- Log event xuất hiện trên live tail **trước** khi được ghi vào ClickHouse. Đây là hành vi có chủ ý, nhất quán với Loki và Datadog.
- `LiveTailConsumer` bắt đầu từ offset mới nhất (`kgo.NewOffsetFromEnd()`). Log lịch sử không bao giờ được replay khi consumer restart. Các message cũ hơn ngưỡng (~30s) bị drop âm thầm sau restart để tránh hiển thị data cũ như "live".
- Tính khả dụng của live tail phụ thuộc vào Redpanda, không phải ClickHouse. Nếu Redpanda không khả dụng, live tail dừng; ClickHouse search không bị ảnh hưởng.
- `Hub` là in-process: live tail event chỉ được giao bởi API instance đang chạy `LiveTailConsumer`. Đây là giới hạn đã biết cho multi-instance deployment. Upgrade path là Redis Pub/Sub; interface `Hub` isolate sự thay đổi này.
- SSE consumer chậm nhận event bị drop (non-blocking channel send) thay vì gây back-pressure lên consumer.

## Liên quan

- Tham khảo: Grafana Loki live tail — tap tại ingester (in-memory buffer trước object storage)
- Tham khảo: Datadog Live Tail — dual ingestion path, tap trước indexing
- Relevant files:
  - `app/api/internal/modules/livetail/consumer.go`
  - `app/api/internal/modules/livetail/hub.go`
  - `app/api/internal/config/config.go`
