# Quyết định: Pattern Giao Tiếp Giữa Các Module
**Trạng thái:** Accepted

## Bối cảnh

Khi LogStorm mở rộng sang nhiều domain (user, auth, workspace, log ingestion), các module cần giao tiếp với nhau. Cách đơn giản nhất — import service của module khác trực tiếp — tạo ra tight coupling và cho phép module tiêu thụ gọi bất kỳ method nào của dependency, phá vỡ domain boundary.

Cần một pattern giao tiếp rõ ràng, an toàn, và có thể mở rộng mà không tạo ra mạng lưới cross-import chằng chịt.

## Quyết định

Ba pattern giao tiếp được dùng tùy theo use case:

### 1. Narrow interface (đồng bộ, cần kết quả ngay)

Module tiêu thụ tự định nghĩa interface chỉ chứa các method nó cần. Service của module cung cấp thỏa mãn interface đó một cách ngầm định.

```go
// modules/auth/deps.go — auth sở hữu interface này
type UserReader interface {
    GetByEmail(ctx context.Context, email string) (*UserInfo, error)
}

// bootstrap/app.go — wire: *user.UserService thỏa mãn auth.UserReader
authMod := auth.NewModule(db, userMod.Service())
```

Dùng khi: một module cần kết quả từ module khác để tiếp tục xử lý (ví dụ: auth cần tra cứu user khi đăng nhập).

### 2. Domain events (bất đồng bộ, fire-and-forget)

Package `internal/events` dùng chung chỉ định nghĩa event types (không có logic). Module phát sự kiện publish; các module tiêu thụ subscribe độc lập.

```go
// internal/events/events.go
type UserRegistered struct {
    UserID uuid.UUID
    Email  string
}
```

Dùng khi: một module muốn thông báo cho các module khác rằng có điều gì đó xảy ra, mà không cần biết hay quan tâm ai xử lý (ví dụ: user đăng ký → gửi email chào mừng).

### 3. Shared kernel (kiểu nguyên thủy dùng chung)

Package `internal/domain` tối giản chứa các kiểu ID cơ bản và value objects dùng chung giữa các module.

```go
// internal/domain/ids.go
type UserID      uuid.UUID
type WorkspaceID uuid.UUID
```

Dùng khi: một kiểu dữ liệu quá cơ bản đến mức việc duplicate nó ở khắp nơi tạo ra noise (không dành cho services hay logic).

## Lý do

- Narrow interfaces ngăn module tiêu thụ truy cập ngoài ý muốn vào toàn bộ API của module khác
- Giao tiếp qua event tách rời các module cho async flow mà không cần đưa message broker vào ở giai đoạn này
- Shared kernel cố tình giữ tối giản — chỉ có kiểu nguyên thủy, không bao giờ có services

## Phương án thay thế

- **Import trực tiếp service của module khác** — bị loại vì expose toàn bộ service API cho module tiêu thụ và tạo tight coupling; bất kỳ thay đổi nào ở module cung cấp đều có thể phá vỡ tất cả các module tiêu thụ
- **Shared service registry / service locator** — bị loại vì che giấu dependencies và tương đương với global state
- **Message broker (Kafka, RabbitMQ) ngay từ đầu** — bị loại vì quá sớm ở quy mô hiện tại; interface của event publisher có thể swap sau

## Hệ quả

- Mỗi module phụ thuộc vào module khác phải tự định nghĩa interface trong file `deps.go`
- Cross-module dependencies hiển thị ở cấp độ constructor signature — dễ audit
- Async event handling chỉ được thêm khi có use case cụ thể (ví dụ: notification module)
- Circular dependency không thể xảy ra về mặt cấu trúc: một module chỉ có thể phụ thuộc vào interfaces, không phải concrete module packages

## Liên quan

- Related decisions: `domain-module-structure.md`
- Relevant files: `app/api/internal/modules/`, `app/api/internal/bootstrap/app.go`
