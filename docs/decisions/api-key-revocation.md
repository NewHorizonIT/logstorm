# Quyết định: Chiến Lược Revoke API Key
**Trạng thái:** Accepted

## Bối cảnh

Khi user revoke một API key, cần quyết định xóa row khỏi DB (hard delete) hay đánh dấu thời điểm revoke (soft delete).

## Quyết định

Soft-delete bằng cột `revoked_at TIMESTAMPTZ` nullable.

```sql
-- Revoke
UPDATE api_keys SET revoked_at = NOW() WHERE id = $1 AND owner_id = $2;

-- Auth lookup (chỉ match active keys)
SELECT * FROM api_keys WHERE key_hash = $1 AND revoked_at IS NULL;
```

## Lý do

- Audit trail: biết key nào bị revoke lúc nào — quan trọng khi debug incident (log giả, key bị lộ)
- User thấy được lịch sử revoked keys trong UI
- Nhất quán với `refresh_tokens.revoked_at` đã có trong codebase
- API key ít bị revoke hơn refresh token (user action thủ công) → rows tích lũy chậm, không cần cleanup goroutine ở MVP

## Phương án thay thế

- **Hard delete** — đơn giản, table luôn sạch, nhưng mất hoàn toàn audit trail. Không phù hợp khi cần trace security incident.

## Hệ quả

- Bảng `api_keys` có cột `revoked_at TIMESTAMPTZ` nullable (NULL = active)
- Auth middleware lookup thêm điều kiện `AND revoked_at IS NULL`
- List response trả `revoked_at` để UI phân biệt active/revoked keys
- Không cần cleanup goroutine ở MVP — có thể thêm sau nếu table growth thành vấn đề

## Liên quan

- Related decisions: `refresh-token-storage-strategy.md`
- Related decisions: `api-key-format-and-storage.md`
