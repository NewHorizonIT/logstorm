```mermaid
sequenceDiagram
    participant Browser as Browser / Client
    participant API as HTTP Handler
    participant AuthSvc as AuthService
    participant PG as PostgreSQL

    %% ─── Register ───────────────────────────────────────────
    Note over Browser,PG: Register
    Browser->>API: POST /auth/register<br/>{ email, full_name, password }
    API->>AuthSvc: Register(input)
    AuthSvc->>AuthSvc: bcrypt.GenerateFromPassword(password)
    AuthSvc->>PG: users.CreateUser(email, full_name, password_hash)
    PG-->>AuthSvc: *User
    AuthSvc-->>API: *User
    API-->>Browser: 201 Created { id, email, full_name, ... }

    %% ─── Login ──────────────────────────────────────────────
    Note over Browser,PG: Login
    Browser->>API: POST /auth/login<br/>{ email, password }
    API->>AuthSvc: Login(input)
    AuthSvc->>PG: users.GetByEmail(email)
    PG-->>AuthSvc: *User (with password_hash)
    AuthSvc->>AuthSvc: bcrypt.CompareHashAndPassword
    alt invalid credentials
        AuthSvc-->>API: ErrInvalidCredentials
        API-->>Browser: 401 INVALID_CREDENTIALS
    else ok
        AuthSvc->>AuthSvc: GenerateAccessToken(userID) → JWT
        AuthSvc->>AuthSvc: GenerateRefreshToken() → (raw, sha256_hash)
        AuthSvc->>PG: refresh_tokens.Create(userID, hash, expires_at)
        PG-->>AuthSvc: ok
        AuthSvc-->>API: accessToken, rawRefreshToken
        API-->>Browser: 200 { access_token, token_type, expires_in }<br/>Set-Cookie: refresh_token (HttpOnly, SameSite=Lax)
    end

    %% ─── Refresh ────────────────────────────────────────────
    Note over Browser,PG: Refresh
    Browser->>API: POST /auth/refresh<br/>Cookie: refresh_token=raw
    API->>AuthSvc: Refresh(rawRefreshToken)
    AuthSvc->>AuthSvc: sha256(raw) → hash
    AuthSvc->>PG: refresh_tokens.GetByHash(hash)
    PG-->>AuthSvc: *RefreshToken
    alt token expired
        AuthSvc-->>API: ErrTokenExpired
        API-->>Browser: 401 TOKEN_EXPIRED
    else valid
        AuthSvc->>AuthSvc: GenerateAccessToken(userID) → new JWT
        AuthSvc->>AuthSvc: GenerateRefreshToken() → (newRaw, newHash)
        AuthSvc->>PG: refresh_tokens.Rotate(oldHash, newHash, expires_at)
        Note over PG: revoke old token, insert new token
        PG-->>AuthSvc: ok
        AuthSvc-->>API: newAccessToken, newRawRefreshToken
        API-->>Browser: 200 { access_token, ... }<br/>Set-Cookie: refresh_token rotated (HttpOnly)
    end

    %% ─── Logout ─────────────────────────────────────────────
    Note over Browser,PG: Logout
    Browser->>API: POST /auth/logout<br/>Cookie: refresh_token=raw
    API->>AuthSvc: Logout(rawRefreshToken)
    AuthSvc->>AuthSvc: sha256(raw) → hash
    AuthSvc->>PG: refresh_tokens.Revoke(hash)<br/>SET revoked_at = NOW()
    PG-->>AuthSvc: ok
    AuthSvc-->>API: nil
    API-->>Browser: 204 No Content<br/>Set-Cookie: refresh_token cleared (MaxAge=-1)
```
