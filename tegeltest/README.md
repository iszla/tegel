# tegeltest

Runs tegel apps in-process for tests. Each app gets:
- random local ports
- a temporary working directory
- an isolated environment (the process environment is never read)
- logs written to the test output, so they only show for failing or `-v` tests

```go
func TestTodos(t *testing.T) {
    app := tegeltest.New(t,
        tegeltest.WithConfig("app:\n  name: todo\n"),
        tegeltest.WithEnv("TEGEL_DB_URL="+containers.Postgres(t)),
    )
    todo.New(app, postgres.New(app))
    srv := tegeltest.Start(t, app)          // stopped automatically when the test ends

    var todos []TodoDTO
    res := srv.GetJSON("/todos", &todos)
    if res.Status != http.StatusOK { t.Fatal(res.Body) }

    srv.GetManagement("/health/ready")      // works for a separate or shared management port
}
```

| API | |
|---|---|
| `New(t, ...Option) *core.App` | `WithEnv("K=V")`, `WithConfig(yaml)`, `WithCoreOptions(...)` |
| `Start(t, app) *Server` | fails the test on startup errors; stops on cleanup |
| `Server.URL`, `Server.ManagementURL`, `Server.Client` | |
| `Get`, `GetJSON`, `GetManagement`, `NewRequest`, `Do` | return a fully read `Response{Status, Header, Body}` |

## containers (separate module)

`github.com/iszla/tegel/tegeltest/containers` starts real dependencies with testcontainers. It's a separate module so the Docker SDK only reaches services that use it. Put tests that use it behind `//go:build integration`.

| Helper | Returns |
|---|---|
| `containers.Postgres(t)` | DSN of a **fresh database** on a Postgres 18 server shared by the test binary; the database is dropped after the test |
| `containers.NATS(t)` | `nats://` URL of a shared NATS server with JetStream (use unique subjects and streams) |

On SELinux hosts testcontainers' reaper needs `TESTCONTAINERS_RYUK_CONTAINER_PRIVILEGED=true`. The Taskfile sets it for you. Set it yourself when calling `go test -tags integration` directly.
