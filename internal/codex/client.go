package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"

	"github.com/coder/websocket"
)

// maxMessage allows for turns that carry long command output.
const maxMessage = 64 << 20

// client talks to the Codex background service: JSON messages over a
// WebSocket on a Unix socket. Calls are made one at a time.
type client struct {
	conn *websocket.Conn
	next int
}

func dial(ctx context.Context, socket, version string) (*client, error) {
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", socket)
	}}
	conn, _, err := websocket.Dial(ctx, "ws://localhost/", &websocket.DialOptions{HTTPClient: &http.Client{Transport: transport}})
	if err != nil {
		return nil, err
	}
	conn.SetReadLimit(maxMessage)
	c := &client{conn: conn}
	hello := map[string]any{"clientInfo": map[string]string{"name": "agentaut", "version": version}}
	if err := c.call(ctx, "initialize", hello, nil); err != nil {
		c.close()
		return nil, err
	}
	if err := c.send(ctx, map[string]any{"method": "initialized"}); err != nil {
		c.close()
		return nil, err
	}
	return c, nil
}

func (c *client) close() { _ = c.conn.CloseNow() }

func (c *client) send(ctx context.Context, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.conn.Write(ctx, websocket.MessageText, b)
}

// rpcError is an answer from the service that says no. The connection is fine.
type rpcError struct {
	Method  string `json:"-"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return fmt.Sprintf("codex %s: %s", e.Method, e.Message) }

// call sends one request and waits for its answer. Notifications and requests
// from the service are skipped: agentaut only reads.
func (c *client) call(ctx context.Context, method string, params, result any) error {
	c.next++
	id := c.next
	if err := c.send(ctx, map[string]any{"id": id, "method": method, "params": params}); err != nil {
		return err
	}
	for {
		_, b, err := c.conn.Read(ctx)
		if err != nil {
			return err
		}
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Result json.RawMessage `json:"result"`
			Error  *rpcError       `json:"error"`
		}
		if err := json.Unmarshal(b, &m); err != nil {
			return fmt.Errorf("codex %s: %w", method, err)
		}
		if m.Method != "" || string(m.ID) != fmt.Sprint(id) {
			continue
		}
		if m.Error != nil {
			m.Error.Method = method
			return m.Error
		}
		if result == nil {
			return nil
		}
		return json.Unmarshal(m.Result, result)
	}
}
