# factory24-go

Shared Go packages for every factory24 backend: configuration, auth middleware, service identity, HTTP client, database, cache,
search, observability, and the integrations (message bus, secrets, search engine, tracing, payments, storage, push).

```go
import (
	"github.com/factory24/factory24-go/middleware"          // was github.com/factory24/flow-system/pkg/middleware
	"github.com/factory24/factory24-go/integrations/pulsar" // was github.com/factory24/athari-thirdparty/pulsar
)
```

- Packages at the root came from `flow-system` (v0.18.12, `759becb`); `integrations/` came from the third-party module (v0.12.4,
  `c74ad10`). The move changed import paths only.
- Database pool, service-token backoff and the token key-set limit read env as before: `DB_MAX_OPEN_CONNS`, `DB_MAX_IDLE_CONNS`,
  `DB_CONN_MAX_LIFETIME`, `DB_CONN_MAX_IDLE_TIME`.
- Every push to `main` that passes CI is tagged (patch bump). Breaking changes bump the minor version by hand until v2.

```bash
go test ./...
```
