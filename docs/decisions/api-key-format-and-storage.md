# Quyết định: Format và Chiến Lược Lưu Trữ API Key
**Trạng thái:** Accepted

## Bối cảnh

LogStorm cần generate API key cho SDK log ingestion. Mỗi key phải:
- Xác thực được request từ SDK (authentication)
- Hiển thị được trong UI và logs để developer nhận dạng (identification)
- Không bị exploit nếu DB bị breach (security)

Ba câu hỏi cần quyết định: format của raw key, cách lưu trong DB, và cách hỗ trợ identification.

## Quyết định

### 1. Format của raw key

```
lsk_<hex(32 random bytes)>
```

Ví dụ: `lsk_b3f8a2c1d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1`

- Prefix `lsk_` (4 chars): nhận dạng ngay là LogStorm API key, hỗ trợ secret scanners (truffleHog, GitHub secret scanning)
- `hex(32 bytes)` = 64 chars, tổng 68 chars
- Raw key chỉ trả về **một lần duy nhất** khi tạo — không lưu, không hiển thị lại

### 2. Lưu trữ trong DB

Lưu hai trường thay vì raw key:

| Column | Giá trị | Mục đích |
|---|---|---|
| `key_hash` | `sha256(raw_key)` | Authenticate request: hash key từ header, lookup bằng hash |
| `key_prefix` | 12 chars đầu của raw key (ví dụ `lsk_b3f8a2c1`) | Hiển thị trong UI và trace trong logs |

Raw key không bao giờ được lưu vào DB.

### 3. Authentication flow

```
SDK request → X-API-Key: lsk_b3f8a2c1...
           → sha256(raw_key) → lookup key_hash trong DB
           → tìm thấy + revoked_at IS NULL → authenticated
           → lấy project_id từ row → ingest log
```

## Lý do

- **Hash thay vì plaintext**: API key là long-lived credential (tồn tại đến khi revoke). DB breach với plaintext → attacker có ngay toàn bộ keys của mọi user. Hash SHA-256 là one-way — không thể reverse để lấy raw key.
- **Prefix `lsk_`**: developer nhìn vào log hay `.env` nhận ra ngay đây là LogStorm key. Secret scanners có thể phát hiện nếu key bị commit lên git.
- **`key_prefix` lưu DB**: giải quyết vấn đề identification sau khi hash — developer vẫn trace được "request này dùng key nào" mà không cần lưu raw key.
- **Nhất quán với pattern hiện tại**: refresh token đã dùng SHA-256 hash + lưu hash, không lưu raw token.

## Phương án thay thế

- **Plaintext storage** — UX tốt hơn (user xem lại key được) nhưng DB breach = full compromise. Hợp lý cho internal tools, không phù hợp với developer observability platform xử lý data nhạy cảm.
- **Reversible encryption (AES-GCM)** — middle ground nhưng thêm complexity (quản lý encryption key) không cần thiết ở MVP khi hash đã đủ.
- **Không có prefix** — raw hex 64 chars như refresh token. Đơn giản hơn nhưng không nhận dạng được trong logs, không hỗ trợ secret scanners.

## Hệ quả

- Bảng `api_keys` cần cột `key_hash TEXT NOT NULL UNIQUE` và `key_prefix VARCHAR(12) NOT NULL`
- API key generation không reuse `TokenService.GenerateRefreshToken()` — cần hàm riêng trong module `apikey` vì format khác (có prefix)
- Create response phải include `key` (raw) kèm message rõ ràng rằng đây là lần duy nhất hiển thị
- List/Get response chỉ trả `key_prefix`, không bao giờ trả `key_hash`
- Middleware xác thực SDK request dùng `X-API-Key` header, tách biệt với JWT middleware hiện tại

## Liên quan

- Related decisions: `refresh-token-storage-strategy.md`
- Related decisions: `domain-module-structure.md`
