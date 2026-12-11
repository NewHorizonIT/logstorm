# Quyết định: Dùng UUID làm Định Danh Resource cho Project
**Trạng thái:** Accepted

## Bối cảnh

`GET /projects/:id` và `PUT /projects/:id` cần một identifier để định danh resource. Có hai lựa chọn: UUID (primary key) hoặc slug (human-readable name).

## Quyết định

`:id` param trong project HTTP routes dùng **UUID**.

## Lý do

- UUID là identity cố định, không thay đổi theo lifecycle của resource
- Nhất quán với service layer: `GetByID(ctx, id uuid.UUID, ownerID uuid.UUID)` nhận UUID trực tiếp, không cần thêm bước lookup
- Nếu sau này slug được phép đổi (rename project), URL dùng UUID vẫn stable

## Phương án thay thế

- **Slug** — URL đẹp hơn nhưng dùng slug làm identifier không an toàn nếu slug thay đổi; handler sẽ phải gọi `GetByOwnerAndSlug` thay vì `GetByID`, lệch với service layer hiện tại

## Hệ quả

- Client phải lưu UUID của project sau khi tạo để gọi các endpoint tiếp theo
- Handler parse `:id` bằng `uuid.Parse()`, trả 400 nếu không hợp lệ

## Liên quan

- Related decisions: `domain-module-structure.md`
- Relevant files: `app/api/internal/modules/project/handler.go`, `app/api/internal/modules/project/service.go`
