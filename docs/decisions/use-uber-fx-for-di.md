# Quyết định: Dùng uber/fx cho Dependency Injection
**Trạng thái:** Accepted

## Bối cảnh

LogStorm cần một DI framework để wire 5+ domain module (user, auth, workspace, API key, log ingestion, v.v.). Quyết định trước đó chọn Google Wire, nhưng implementation thực tế của Sprint 2 (user module) được xây dựng bằng uber/fx. Codebase hiện dùng uber/fx xuyên suốt bootstrap và tất cả các module.

## Quyết định

Dùng **uber/fx** (`go.uber.org/fx`) làm DI framework cho toàn bộ module wiring.

Mỗi domain module expose một `fx.Module`:

```go
// modules/user/module.go
var Module = fx.Module(
    "user",
    fx.Provide(NewUserService),
)

// modules/user/postgres/module.go
var Module = fx.Module("user/postgres",
    fx.Provide(
        fx.Annotate(
            NewPostgresUserRepository,
            fx.As(new(user.UserRepository)),
        ),
    ),
)
```

Bootstrap wire tất cả qua `fx.New`:

```go
// cmd/server/main.go
fx.New(
    bootstrap.Module,
    user.Module,
    userpostgres.Module,
    auth.Module,
    authpostgres.Module,
)
```

## Lý do

- Sprint 2 đã được implement với uber/fx — viết lại sang Google Wire là churn thuần túy, không có lợi ích chức năng
- uber/fx cung cấp lifecycle management (`fx.Lifecycle`, `OnStart`/`OnStop`) đang được dùng trong `bootstrap/app.go` cho postgres, clickhouse, logger và HTTP server shutdown
- uber/fx interface binding qua `fx.Annotate` + `fx.As` đã được thiết lập là pattern chuẩn để bind repository implementation vào interface
- Nhất quán: toàn bộ code hiện tại dùng fx; trộn lẫn framework sẽ tệ hơn bất kỳ lựa chọn nào

## Phương án thay thế

- **Google Wire** — bị loại vì codebase đã dùng uber/fx và code generation compile-time của Google Wire không mang lại lợi ích đáng kể ở quy mô hiện tại để biện minh cho việc viết lại; ngoài ra thiếu built-in lifecycle management

## Hệ quả

- Mỗi module mới cần một `module.go` với `fx.Module` + `fx.Provide`
- Repository implementations được bind vào interface dùng `fx.Annotate` + `fx.As` trong `postgres/module.go`
- Bootstrap (`bootstrap/app.go`) đăng ký tất cả modules và infrastructure providers
- Không dùng `wire` CLI; không có `wire_gen.go` cần maintain

## Liên quan

- Thay thế: `2026-08-28-use-google-wire-for-di.md` (đã xóa)
- Related decisions: `inter-module-communication-pattern.md`
- Relevant files: `app/api/internal/bootstrap/app.go`, `app/api/internal/modules/user/module.go`, `app/api/internal/modules/user/postgres/module.go`
