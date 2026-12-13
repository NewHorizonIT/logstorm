# API Reference

Base path: `/api/v1`

| Method | Endpoint                   | Auth    | Description           |
| ------ | -------------------------- | ------- | --------------------- |
| POST   | `/auth/register`           | —       | Register              |
| POST   | `/auth/login`              | —       | Login                 |
| POST   | `/auth/logout`             | JWT     | Logout                |
| POST   | `/auth/refresh`            | —       | Refresh access token  |
| GET    | `/users/me`                | JWT     | Get current user      |
| PUT    | `/users/me`                | JWT     | Update profile        |
| PUT    | `/users/me/password`       | JWT     | Change password       |
| POST   | `/projects`                | JWT     | Create project        |
| GET    | `/projects`                | JWT     | List projects         |
| GET    | `/projects/:id`            | JWT     | Get project           |
| PUT    | `/projects/:id`            | JWT     | Update project        |
| DELETE | `/projects/:id`            | JWT     | Delete project        |
| POST   | `/api-keys`                | JWT     | Create API key        |
| GET    | `/api-keys`                | JWT     | List API keys         |
| DELETE | `/api-keys/:id`            | JWT     | Revoke API key        |
| POST   | `/logs`                    | API Key | Ingest single log     |
| POST   | `/logs/batch`              | API Key | Ingest batch          |
| GET    | `/search/:project_id/logs` | JWT     | Search logs           |
| GET    | `/dashboard/:project_id`   | JWT     | Get stats             |
| GET    | `/livetail/:project_id`    | JWT     | Live log stream (SSE) |
| GET    | `/health`                  | —       | Health check          |

## Project object

Returned by all `/projects` endpoints (inside `data`).

```json
{
  "id": "uuid",
  "owner_id": "uuid",
  "name": "My App",
  "slug": "my-app",
  "description": "",
  "environment": "production",
  "created_at": "2026-12-13T10:00:00Z",
  "updated_at": "2026-12-13T10:00:00Z",
  "log_retention_days": 30
}
```

`log_retention_days` is read-only. In v1 it is a global value (logs older than 30 days are
dropped by a ClickHouse TTL); it is not configurable per project yet.

## Log retention

Logs are retained for **30 days**. Older data is dropped automatically by ClickHouse
(table TTL with `ttl_only_drop_parts = 1`, partitioned by day), so a log may survive up to
about one extra day past the limit. Search and dashboard queries over a range longer than
the retention period do not fail; they return no data for the expired days.
