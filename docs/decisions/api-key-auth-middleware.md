# Quyết định: Ownership của API Key Authentication Middleware
**Trạng thái:** Accepted

## Bối cảnh

SDK log ingestion dùng `X-API-Key` header thay vì JWT Bearer token. Cần một Gin middleware xác thực API key, inject `project_id` vào context để ingestion handler biết log thuộc project nào.

Câu hỏi: middleware này nằm trong module nào?

## Quyết định

Middleware xác thực API key thuộc module `apikey`, không phải module `auth`.

Module `apikey` cung cấp `Middleware` struct với handler `ValidateAPIKey`:

```
apikey.Middleware.ValidateAPIKey
  → lấy X-API-Key từ header
  → sha256(raw_key)
  → lookup key_hash trong DB (revoked_at IS NULL)
  → inject project_id vào gin context
  → next()
```

`bootstrap/router.go` tạo hai protected route group riêng biệt:

```go
// JWT-protected: web UI requests
protected := api.Group("", authMiddleware.Authenticate)
project.RegisterRoutes(protected, projectHandler)
apikey.RegisterRoutes(protected, apikeyHandler)

// API-key-protected: SDK ingestion
ingestion := api.Group("", apikeyMiddleware.ValidateAPIKey)
```

## Lý do

- Ownership rõ ràng: module `apikey` sở hữu cả storage lẫn authentication logic của API key — không cần module khác biết về `key_hash` lookup
- Tránh coupling ngược: nếu đặt trong `auth` module, `auth` phải import `apikey` repository, vi phạm dependency direction
- Nhất quán với pattern hiện tại: `auth.Middleware` chứa `Authenticate` cho JWT, `apikey.Middleware` chứa `ValidateAPIKey` cho API key — hai cơ chế xác thực khác nhau, hai middleware struct khác nhau
- Ingestion route group độc lập với JWT group — SDK không cần JWT, web UI không dùng API key

## Phương án thay thế

- **Middleware trong `auth` module** — tập trung authentication ở một nơi nhưng `auth` phải phụ thuộc vào `apikey` repository, tạo coupling không cần thiết và vi phạm separation of concerns

## Hệ quả

- Module `apikey` export thêm `Middleware` struct và `NewMiddleware` constructor (nhận `APIKeyRepository`)
- `bootstrap/app.go` thêm `provideAPIKeyMiddleware` và wire vào `SetupRouter`
- `bootstrap/router.go` nhận thêm `apikey.Middleware` parameter, tạo `ingestion` route group
- Context key mới (`apikey_project_id`) để ingestion handlers lấy `project_id` — tách biệt với `auth_user_id` của JWT middleware

## Liên quan

- Related decisions: `domain-module-structure.md`
- Related decisions: `inter-module-communication-pattern.md`
- Related decisions: `api-key-format-and-storage.md`
