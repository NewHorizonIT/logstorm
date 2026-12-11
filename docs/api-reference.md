# API Reference

Base path: `/api/v1`

| Method | Endpoint | Auth | Description |
|---|---|---|---|
| POST | `/auth/register` | — | Register |
| POST | `/auth/login` | — | Login |
| POST | `/auth/logout` | JWT | Logout |
| POST | `/auth/refresh` | — | Refresh access token |
| GET | `/users/me` | JWT | Get current user |
| PUT | `/users/me` | JWT | Update profile |
| PUT | `/users/me/password` | JWT | Change password |
| POST | `/projects` | JWT | Create project |
| GET | `/projects` | JWT | List projects |
| GET | `/projects/:id` | JWT | Get project |
| PUT | `/projects/:id` | JWT | Update project |
| DELETE | `/projects/:id` | JWT | Delete project |
| POST | `/api-keys` | JWT | Create API key |
| GET | `/api-keys` | JWT | List API keys |
| DELETE | `/api-keys/:id` | JWT | Revoke API key |
| POST | `/logs` | API Key | Ingest single log |
| POST | `/logs/batch` | API Key | Ingest batch |
| GET | `/search/:project_id/logs` | JWT | Search logs |
| GET | `/dashboard/:project_id` | JWT | Get stats |
| GET | `/livetail/:project_id` | JWT | Live log stream (SSE) |
| GET | `/health` | — | Health check |
