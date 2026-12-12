# Quyết định: Lưu Trữ Refresh Token — DB + Background Goroutine
**Trạng thái:** Accepted

## Bối cảnh

Sprint 3 yêu cầu quản lý refresh token để hỗ trợ logout thực sự (true revocation). Các phương án được xem xét gồm DB storage, Redis và stateless token. Câu hỏi là phương án nào cân bằng được giữa bảo mật, đơn giản và chi phí hạ tầng ở giai đoạn hiện tại của LogStorm.

Yêu cầu đã xác nhận:
- Logout phải thực sự revoke refresh token (không chỉ xóa phía client)
- Session management (liệt kê / kill active sessions) nằm ngoài scope hiện tại

## Quyết định

Lưu hash của refresh token trong PostgreSQL. Khi logout, đánh dấu token là đã revoke (`revoked_at`). Một background goroutine chạy theo lịch (ví dụ mỗi 6 tiếng) để xóa các token hết hạn hoặc đã revoke khỏi bảng.

- Raw refresh token không bao giờ được lưu — chỉ lưu SHA-256 hash
- Lookup theo `token_hash` (unique index)
- Cleanup goroutine khởi động cùng lifecycle ứng dụng qua `fx.Lifecycle`

## Lý do

- Không cần hạ tầng mới — PostgreSQL đã có trong stack
- Đáp ứng yêu cầu hiện tại duy nhất (logout revocation) mà không over-engineer
- Cleanup goroutine đơn giản trong Go (ticker + DELETE query) và tránh phụ thuộc vào external cronjob
- Redis là lựa chọn tốt hơn nếu cần session management hoặc token validation thông lượng cao — deferring đến khi có yêu cầu thực tế

## Phương án thay thế

- **Redis** — bị loại vì Redis chưa có trong stack hiện tại; thêm vào chỉ để lưu token là quá sớm khi DB đủ đáp ứng quy mô và yêu cầu hiện tại
- **Stateless refresh token (không lưu)** — bị loại vì logout sẽ không thực sự revoke token; token bị đánh cắp vẫn hợp lệ cho đến khi hết hạn tự nhiên
- **External cronjob** — bị loại để ưu tiên background goroutine in-process; đơn giản hơn khi vận hành, không phụ thuộc scheduler ngoài

## Hệ quả

- Bảng `refresh_tokens` trong PostgreSQL lưu hashed token với cột `expires_at` và `revoked_at`
- Ứng dụng khởi động background goroutine định kỳ xóa rows có `expires_at < NOW() OR revoked_at IS NOT NULL`
- Nếu session management được thêm sau, schema bảng đã hỗ trợ sẵn (foreign key `user_id`, cột `revoked_at`)
- Migration sang Redis khả thi sau này mà không thay đổi interface `AuthRepository` — chỉ thay implementation

## Liên quan

- Related decisions: `use-uber-fx-for-di.md`
- Relevant files: `app/api/migrations/000002_create_refresh_tokens.up.sql`, `app/api/internal/modules/auth/`
