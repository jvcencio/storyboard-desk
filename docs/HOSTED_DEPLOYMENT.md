# Hosted Multi-Collaborator Deployment Runbook

This runbook covers building, launching, proxying, authenticating, and operating **Storyboard Desk** in `-hosted` mode for a studio team on a single Linux/macOS host.

---

## 1. Build the Single Binary

Storyboard Desk compiles its Go-WASM browser client and embeds it directly into the server binary. Build the release package with:

```bash
go -C gosx-host run ./cmd/package
```

For an explicit standalone server binary after refreshing client assets:

```bash
go -C gosx-host run ./cmd/client
go -C gosx-host build -o ./dist/storyboard-desk .
```

Prerequisites on the host machine:
- `ffmpeg` and `ffprobe` on `PATH` (for video probing, range extraction, and selects reel exports).
- A dedicated, writable project data directory (for example `/var/lib/storyboard-desk/projects`, mode `0700`).

---

## 2. Launch in `-hosted` Mode

Bind the Go server to loopback (`127.0.0.1:8443`) behind a TLS-terminating reverse proxy and pass the public HTTPS origin and a strong session signing secret:

```bash
export STORYBOARD_DATA_DIR="/var/lib/storyboard-desk/projects"
export STORYBOARD_SESSION_SECRET="$(openssl rand -hex 32)"

# Optional fixed invite/API tokens (auto-generated on startup if omitted):
export STORYBOARD_HOST_TOKEN="$(openssl rand -hex 24)"
export STORYBOARD_EDITOR_INVITE="$(openssl rand -hex 24)"
export STORYBOARD_VIEWER_INVITE="$(openssl rand -hex 24)"
export STORYBOARD_MCP_TOKEN="$(openssl rand -hex 24)"

./dist/storyboard-desk \
  -hosted \
  -init-data-dir \
  -public-origin https://storyboard.example.com \
  -host-addr 127.0.0.1:8443 \
  -session-secret "$STORYBOARD_SESSION_SECRET"
```

Key flags & behavior:
- `-hosted`: Enables multi-project hosted mode with session cookies, role-based access (`owner`, `editor`, `viewer`), per-project WebSocket presence (`/hosted/events`), and MCP (`/mcp`).
- `-public-origin`: Required whenever listening on a non-loopback address; must be an `https://` origin in production so cookies use `Secure` + `SameSite=Lax/Strict` and WebSocket `Origin` checks enforce the exact public origin.
- `-host-addr`: Loopback listen address (default `127.0.0.1:4492`). Keep it on `127.0.0.1` so only your reverse proxy can reach it.
- `-session-secret` (or `STORYBOARD_SESSION_SECRET`): Signs session cookies across restarts. If omitted, an ephemeral secret is generated per process and restarts invalidate sessions.

---

## 3. Google Cloud OAuth 2.0 Setup (Fail-Closed RBAC)

Hosted mode supports GoSX's built-in Google OAuth 2.0 sign-in (`/auth/google` -> `/auth/google/callback`) alongside invite codes.

### Google Cloud Console
1. Create an **OAuth 2.0 Client ID** (Application type: **Web application**).
2. Add the **Authorized redirect URI**:
   ```text
   https://<your-domain>/auth/google/callback
   ```
3. Copy the Client ID and Client Secret into the server environment.

### Environment Variables

```bash
export STORYBOARD_GOOGLE_CLIENT_ID="1234567890-xxxx.apps.googleusercontent.com"
export STORYBOARD_GOOGLE_CLIENT_SECRET="GOCSPX-xxxxxxxxxxxx"
# Optional override; defaults to <public-origin>/auth/google/callback:
export STORYBOARD_GOOGLE_REDIRECT_URL="https://storyboard.example.com/auth/google/callback"

# Role allowlists (comma-separated, case-insensitive):
export STORYBOARD_GOOGLE_OWNERS="director@example.com"
export STORYBOARD_GOOGLE_EDITORS="editor1@example.com,editor2@example.com"
export STORYBOARD_GOOGLE_VIEWERS="client@example.com"

# Optional workspace domain allowlist + fallback role ("editor" or "viewer"):
export STORYBOARD_GOOGLE_DOMAINS="example.com"
export STORYBOARD_GOOGLE_DEFAULT_ROLE="viewer"
```

### Fail-Closed Policy
- **Unlisted accounts are denied.** If a Google account is not matched by `STORYBOARD_GOOGLE_OWNERS`, `STORYBOARD_GOOGLE_EDITORS`, `STORYBOARD_GOOGLE_VIEWERS`, or (`STORYBOARD_GOOGLE_DOMAINS` + `STORYBOARD_GOOGLE_DEFAULT_ROLE`), sign-in fails closed with HTTP `403`.
- Precedence is `owner` > `editor` > `viewer` > domain default (`editor` or `viewer`).
- `STORYBOARD_GOOGLE_DEFAULT_ROLE` only accepts `editor` or `viewer` (never `owner`).

---

## 4. Reverse Proxy Configuration

The reverse proxy must terminate TLS, preserve the public `Host` and `Origin` headers, support WebSocket upgrades for `/hosted/events`, and disable response buffering for `POST /mcp` streaming.

### Caddy (`Caddyfile`)

```caddyfile
storyboard.example.com {
    encode zstd gzip

    reverse_proxy 127.0.0.1:8443 {
        # Caddy forwards Host, Origin, and WebSocket Upgrade automatically.
        flush_interval -1
    }
}
```

### nginx (`/etc/nginx/sites-available/storyboard.conf`)

```nginx
map $http_upgrade $connection_upgrade {
    default upgrade;
    ''      close;
}

server {
    listen 443 ssl http2;
    server_name storyboard.example.com;

    ssl_certificate     /etc/letsencrypt/live/storyboard.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/storyboard.example.com/privkey.pem;

    client_max_body_size 512M;

    # Real-time WebSocket presence & board updates
    location /hosted/events {
        proxy_pass http://127.0.0.1:8443;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $connection_upgrade;
        proxy_read_timeout 3600s;
    }

    # MCP JSON-RPC / streaming endpoint (no proxy buffering)
    location = /mcp {
        proxy_pass http://127.0.0.1:8443;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_buffering off;
        proxy_cache off;
        proxy_read_timeout 300s;
    }

    location / {
        proxy_pass http://127.0.0.1:8443;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

---

## 5. Connecting MCP & WebMCP Clients (Zero-Spend Boundary)

### External MCP Clients (`POST /mcp`)
Authenticate external agents or CLI tools with the Bearer token (`STORYBOARD_MCP_TOKEN`):

```bash
curl -sS -X POST https://storyboard.example.com/mcp \
  -H "Authorization: Bearer $STORYBOARD_MCP_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}' | jq '.result.tools[].name'
```

### Browser WebMCP (`navigator.modelContext`)
Signed-in browser sessions automatically register Storyboard Desk's read/edit tools with `navigator.modelContext` (targeting `/mcp` with session cookie + CSRF token, scoped to the signed-in user's role).

### Verifying the Zero-Spend Boundary
- Confirm `tools/list` exposes only local storyboard inspection/editing tools and **zero** paid cloud generation tools (no image/video generation or paid API submission tools are registered on `/mcp` or `navigator.modelContext`).
- Verify `viewer` sessions are strictly read-only on both HTTP forms and `/mcp` writes.
- Do **not** export `FAL_KEY`, `OPENROUTER_API_KEY`, `ANTHROPIC_API_KEY`, or `OPENAI_API_KEY` into the hosted server's environment unless you intentionally enable server-side paid generation for owners.

---

## 6. Operations: Health, Logs, Backups & Security Checklist

### Health Check (`GET /api/health`)
Use `/api/health` for systemd, Docker, or load-balancer probes:

```bash
curl -fsS http://127.0.0.1:8443/api/health
```

Expected response (`200 OK`, JSON under 4 KiB, no local filesystem paths leaked):
```json
{"app":"Storyboard Desk","backend":"go", ...}
```

### Process Supervision & Log Rotation
- Run under `systemd` (with `Restart=on-failure`, `User=storyboard`, `UMask=0077`) so stdout/stderr go to `journald` with automatic rotation (`SystemMaxUse=` in `/etc/systemd/journald.conf`).
- If writing to a file, configure `logrotate` (`daily`, `rotate 14`, `compress`, `copytruncate`) and keep log files mode `0640`.

### Project Folder Backups
Every project lives as a self-contained folder under `STORYBOARD_DATA_DIR` (`project.json`, `media/`, `exports/`).
- Snapshot `STORYBOARD_DATA_DIR` nightly with `rsync` or `restic` to off-host encrypted storage.
- Periodically verify backups by restoring a project folder into a staging directory and running `storyboard-desk -verify-release <export.zip>` on exported release archives.

### Security Checklist
- [ ] Server listens on `127.0.0.1` only; public traffic enters exclusively over HTTPS via Caddy/nginx.
- [ ] `-public-origin` matches the exact public `https://` origin.
- [ ] `STORYBOARD_SESSION_SECRET` is at least 32 random bytes and stored in a root/service-only env file (`chmod 600`).
- [ ] Google OAuth allowlists (`STORYBOARD_GOOGLE_OWNERS` / `_EDITORS` / `_VIEWERS` / `_DOMAINS`) are explicitly set and verified to fail closed for unauthorized accounts.
- [ ] `STORYBOARD_MCP_TOKEN` is rotated periodically and never committed to git.
- [ ] Paid provider keys (`FAL_KEY`, `OPENROUTER_API_KEY`, `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`) are unset unless explicitly required.
- [ ] `STORYBOARD_DATA_DIR` has `0700` permissions owned by the service user and automated off-host backups are tested.
