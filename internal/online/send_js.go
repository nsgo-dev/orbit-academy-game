//go:build js

package online

import (
	"context"
	"errors"
	"syscall/js"
	"time"
)

// sendTimeout bounds a request whose context has no deadline, as the native client's timeout does.
const sendTimeout = 15 * time.Second

// send makes one request with the browser's fetch and returns the answer's status and body, at most maxBody bytes of it. Go's net/http client would do the same through fetch, but linking its transport adds about 4.5 MiB to the game's WebAssembly, past its size budget (see the report on nsgo-dev/nsgo-game and nsgo-dev/nsgo). A mini game has no fetch of its own: NSGo puts fetch and AbortController over the host's request on the global Go runs in, and a server whose domain is not on the game's allow-list rejects with the host's message (request:fail url not in domain list), which the game takes as being offline.
func (c *Client) send(ctx context.Context, method, url, token string, body []byte) (int, []byte, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, sendTimeout)
		defer cancel()
	}
	object := js.Global().Get("Object")
	headers := object.New()
	if body != nil {
		headers.Set("Content-Type", "application/json")
	}
	if token != "" {
		headers.Set("Authorization", "Bearer "+token)
	}
	abort := js.Global().Get("AbortController").New()
	init := object.New()
	init.Set("method", method)
	init.Set("headers", headers)
	init.Set("mode", "cors")
	init.Set("cache", "no-store")
	init.Set("signal", abort.Get("signal"))
	if body != nil {
		init.Set("body", string(body))
	}

	type answer struct {
		status int
		body   []byte
		err    error
	}
	done := make(chan answer, 1)
	var status int
	var onResponse, onText, onError js.Func
	onError = js.FuncOf(func(_ js.Value, args []js.Value) any {
		msg := "fetch failed"
		if len(args) > 0 && !args[0].IsUndefined() && !args[0].IsNull() {
			msg = args[0].Call("toString").String()
		}
		done <- answer{err: errors.New(msg)}
		return nil
	})
	onText = js.FuncOf(func(_ js.Value, args []js.Value) any {
		text := args[0].String()
		if len(text) > maxBody {
			text = text[:maxBody]
		}
		done <- answer{status: status, body: []byte(text)}
		return nil
	})
	onResponse = js.FuncOf(func(_ js.Value, args []js.Value) any {
		status = args[0].Get("status").Int()
		args[0].Call("text").Call("then", onText, onError)
		return nil
	})
	defer func() {
		onResponse.Release()
		onText.Release()
		onError.Release()
	}()
	js.Global().Call("fetch", url, init).Call("then", onResponse, onError)
	select {
	case a := <-done:
		return a.status, a.body, a.err
	case <-ctx.Done():
		abort.Call("abort")
		// The aborted fetch settles through onError; wait for it so the callbacks are not released while it may still call them.
		<-done
		return 0, nil, ctx.Err()
	}
}
