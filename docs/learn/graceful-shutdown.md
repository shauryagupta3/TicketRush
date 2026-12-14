# Graceful shutdown

## The problem

A server is stopped many times in its life: every deploy, every scale-down, every Ctrl+C in development. If it simply exits, every request in progress is cut off. For TicketRush that can mean a customer whose hold was committed in the database but who never received the response, so their screen shows an error and they click again.

## What "graceful" means

When asked to stop, the server:

1. **Stops being chosen** — tells the load balancer it is no longer ready (`/readyz` returns 503 "draining").
2. **Stops accepting** — closes its listening socket, so new connections go elsewhere (or are refused).
3. **Closes idle connections** — keep-alive connections with no request in flight.
4. **Finishes in-flight work** — requests already running complete normally.
5. **Gives up after a deadline** — anything still running after `HTTP_SHUTDOWN_TIMEOUT` (20 s) is cut off, so a stuck request cannot block a deploy forever.

## How it is done in Go

```go
ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
defer stop()
// ... ctx is cancelled when Ctrl+C or SIGTERM arrives.
```

`httpx.Serve` (in `backend/internal/platform/httpx/serve.go`) then:

```go
go srv.Serve(ln)        // serve in the background
<-ctx.Done()            // wait for the signal
health.SetDraining()    // step 1
srv.Shutdown(deadline)  // steps 2–4; returns when all requests finished
                        // or the deadline passed (step 5 → srv.Close())
```

`http.Server.Shutdown` is the standard library's implementation of steps 2–4. One subtlety: the signal context is already cancelled, so the shutdown deadline is built from `context.WithoutCancel(ctx)`; a deadline derived from a cancelled context would expire immediately.

## How we know it works

`TestServe_FinishesInFlightRequestBeforeReturning` (in `serve_test.go`) starts a real server, begins a request that blocks, cancels the context (the equivalent of Ctrl+C), checks that:

- the draining hook was called,
- `Serve` has **not** returned while the request is still running,
- the request then completes with its normal response,
- `Serve` returns without error,
- a new connection afterwards is refused.

`TestServe_ReturnsErrorWhenShutdownTimesOut` checks step 5 with a request that never finishes.

## What comes later

- **Load balancer delay.** In production behind a load balancer, there is usually a short pause between failing `/readyz` and closing the listener, so the balancer notices first. Added at deployment time if needed.
- **WebSockets** (step 25) are long-lived connections that `Shutdown` does not wait for; the realtime hub registers its own shutdown hook to close them with a "going away" message so clients reconnect to another instance.
- **Worker jobs** (step 13) follow the same idea: finish the current batch, then exit.
