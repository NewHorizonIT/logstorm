# Quyết định: Cấu Trúc File Domain Module
**Trạng thái:** Accepted

## Bối cảnh

LogStorm mở rộng theo chiều dọc (nhiều domain: user, auth, project, API key, log ingestion). Cần một cấu trúc file nhất quán cho mỗi domain module để developer không phải quyết định lại khi thêm domain mới.

## Quyết định

Mỗi domain module nằm tại `internal/modules/<name>/` với layout cố định:

```
internal/modules/<name>/
├── entity.go             — Domain entity struct (pure Go, không import infra)
├── errors.go             — Sentinel errors (errors.New)
├── repository.go         — Repository interface + Params structs
├── service.go            — Business logic, validation, orchestration
├── handler.go            — HTTP handlers (Gin), dùng response package
├── router.go             — RegisterRoutes(*gin.RouterGroup, *Handler)
├── module.go             — fx.Module cung cấp Service (và Handler nếu có)
├── deps.go               — Narrow interfaces cho cross-module deps (nếu cần)
└── postgres/
    ├── repository.go     — PostgreSQL implementation dùng sqlc
    ├── repository_test.go — Integration tests với testcontainers-go
    └── module.go         — fx.Module binding impl → interface qua fx.Annotate+fx.As
```

### Quy tắc từng file

**entity.go**: Chỉ chứa domain struct. Không import infrastructure. Dùng `uuid.UUID` và `time.Time` (không phải pgtype).

**errors.go**: Chỉ dùng `errors.New`. Tên theo pattern `Err<Domain><Condition>`.

**repository.go**: Interface + Params structs. Methods nhận `ownerID` để enforce tenant isolation khi cần.

**service.go**: Nhận Repository interface (không phải concrete type). Validation xảy ra ở đây, không ở handler.

**handler.go**: Dùng `internal/response` package — không gọi `c.JSON` trực tiếp. Extract userID qua `auth.UserIDFromContext(c)`.

**router.go**: Chỉ chứa hàm `RegisterRoutes`. Route group do caller quyết định (public hay protected).

**module.go** (domain): `fx.Module("<name>", fx.Provide(NewService, NewHandler, NewMiddleware, ...))`.

**postgres/module.go**: Binding implementation → interface:

```go
var Module = fx.Module("<name>/postgres",
    fx.Provide(
        fx.Annotate(
            NewPostgres<Name>Repository,
            fx.As(new(<name>.<Name>Repository)),
        ),
    ),
)
```

**postgres/repository_test.go**: Dùng `TestMain` + testcontainers-go. `applySchema` đọc tất cả `*.up.sql` từ migrations dir. Helper `create<Dependency>` cho fixtures. `t.Cleanup` để dọn data sau mỗi test.

### sqlc queries

Query file tại: `internal/db/queries/<name>.sql`

Tất cả queries có điều kiện `owner_id` (hoặc tenant field tương đương) để enforce isolation.

### Bootstrap wiring

```go
// cmd/server/main.go
fx.New(
    bootstrap.Module,
    user.Module,        userpostgres.Module,
    auth.Module,        authpostgres.Module,
    project.Module,     projectpostgres.Module,
    // ...
)
```

## Lý do

- Nhất quán: developer biết chính xác file nào chứa gì khi đọc bất kỳ module nào
- Separation of concerns rõ ràng theo từng file
- Entity không biết về infra → dễ test, dễ thay đổi storage
- Handler không chứa business logic → service testable với mock

## Phương án thay thế

- **Flat structure** (tất cả trong một package) — bị loại vì trộn lẫn concerns, khó test service độc lập với HTTP
- **Shared repository package** — bị loại vì vi phạm tenant isolation, mỗi module tự enforce isolation của mình

## Hệ quả

- Mỗi domain mới phải tạo đủ các file theo layout trên
- `postgres/module.go` bắt buộc — repository không được inject trực tiếp concrete type
- Handler không được import repository trực tiếp, chỉ được dùng service
- Cross-module dependency phải đi qua narrow interface tại `deps.go`

## Liên quan

- Related decisions: `use-uber-fx-for-di.md`
- Related decisions: `inter-module-communication-pattern.md`
- Relevant files: `app/api/internal/modules/user/`, `app/api/internal/modules/auth/`
