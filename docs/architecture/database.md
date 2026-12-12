# Database Design of Logstorm

## PostgreSQL

```mermaid
erDiagram
    users ||--o{ projects : owns
    projects ||--o{ api_keys : has
    projects ||--o{ ingestion_sources : has

    users {
        bigint id PK
        varchar email
        varchar password_hash
        varchar full_name
        varchar status
        boolean is_verified
        timestamp last_login_at
        timestamp created_at
        timestamp updated_at
    }

    projects {
        bigint id PK
        bigint owner_id FK
        varchar name
        varchar slug
        varchar environment
        timestamp created_at
        timestamp updated_at
    }

    api_keys {
        bigint id PK
        bigint project_id FK
        varchar name
        varchar key_prefix
        varchar key_hash
        timestamp last_used_at
        timestamp expires_at
        timestamp revoked_at
        timestamp created_at
    }

    ingestion_sources {
        bigint id PK
        bigint project_id FK
        varchar name
        varchar type
        varchar status
        json config
        timestamp created_at
        timestamp updated_at
    }

```
