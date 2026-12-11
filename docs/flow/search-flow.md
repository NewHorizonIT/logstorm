```mermaid
sequenceDiagram
    participant Browser as Browser / Client
    participant API as HTTP Handler
    participant JWTMw as JWT Middleware
    participant SearchSvc as SearchService
    participant PG as PostgreSQL
    participant CH as ClickHouse

    Browser->>API: GET /api/v1/projects/:id/logs<br/>Authorization: Bearer JWT<br/>?level=error&service=api&text=timeout<br/>&from=2024-01-01T00:00:00Z&to=2024-01-02T00:00:00Z<br/>&limit=50&offset=0
    API->>JWTMw: Authenticate JWT → userID
    JWTMw-->>API: userID

    API->>API: parse & validate params<br/>UUID, RFC3339 dates, integer limit/offset
    alt invalid params
        API-->>Browser: 400 Bad Request
    else ok
        API->>SearchSvc: SearchLogs(ctx, ownerID, query)

        SearchSvc->>PG: projectRepo.GetByID(projectID, ownerID)
        alt project not found / not owner
            PG-->>SearchSvc: ErrProjectNotFound
            SearchSvc-->>API: ErrForbidden
            API-->>Browser: 403 FORBIDDEN
        else ok
            PG-->>SearchSvc: *Project

            SearchSvc->>SearchSvc: query.Validate()<br/>default limit=100, max limit=1000<br/>default from=now-24h

            SearchSvc->>CH: logRepo.Search(ctx, query)
            Note over CH: SELECT ... FROM logs<br/>WHERE project_id = ?<br/>AND (level = ? OR level = '')<br/>AND (service ILIKE ? OR service = '')<br/>AND (message ILIKE ? OR text = '')<br/>AND timestamp BETWEEN ? AND ?<br/>ORDER BY timestamp DESC<br/>LIMIT ? OFFSET ?
            CH-->>SearchSvc: []LogRecord, total int64

            SearchSvc-->>API: *SearchResult { Logs, Total }
            API-->>Browser: 200 OK<br/>{ logs: [...], total: N, limit: 50, offset: 0 }
        end
    end
```
