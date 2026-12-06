package mcp

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
)

type rpcErrorBody struct {
	Code    int            `json:"code"`
	Message string         `json:"message"`
	Data    map[string]any `json:"data"`
}

type rpcErrorEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Error   rpcErrorBody    `json:"error"`
}

// WriteError writes a JSON-RPC error envelope. id is echoed, or null.
func WriteError(w http.ResponseWriter, id json.RawMessage, requestID string, err *gwerr.Error) {
	if err == nil {
		err = gwerr.Internal(nil)
	}
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	data := map[string]any{
		"reason":    string(err.Reason),
		"hint":      err.Hint,
		"docs":      err.DocsURL(),
		"retryable": err.Retryable,
	}
	if requestID != "" {
		data["requestId"] = requestID
	}
	for k, v := range err.Data {
		data[k] = v
	}
	status := err.HTTPStatus
	if status == 0 {
		status = http.StatusInternalServerError
	}
	if err.WWWAuthenticate != "" {
		w.Header().Set("WWW-Authenticate", err.WWWAuthenticate)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	env := rpcErrorEnvelope{
		JSONRPC: "2.0",
		ID:      id,
		Error: rpcErrorBody{
			Code:    err.RPCCode,
			Message: err.Message,
			Data:    data,
		},
	}
	_ = json.NewEncoder(w).Encode(env)
}

// WriteResponse copies a buffered or streaming upstream response to the client.
func WriteResponse(w http.ResponseWriter, resp *Response) error {
	if resp == nil {
		http.Error(w, "empty response", http.StatusInternalServerError)
		return gwerr.Internal(nil)
	}
	status := resp.HTTPStatus
	if status == 0 {
		status = http.StatusOK
	}
	for k, vs := range resp.Header {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	if resp.ContentType != "" && w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", resp.ContentType)
	}
	if resp.Stream != nil {
		w.WriteHeader(status)
		err := copyFlush(w, resp.Stream)
		closeErr := resp.Stream.Close()
		if err != nil {
			return err
		}
		return closeErr
	}
	body, err := resp.Bytes()
	if err != nil {
		return err
	}
	w.WriteHeader(status)
	_, err = w.Write(body)
	return err
}

func copyFlush(w http.ResponseWriter, src io.Reader) error {
	buf := make([]byte, 32*1024)
	flusher, canFlush := w.(http.Flusher)
	for {
		n, err := src.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return werr
			}
			if canFlush {
				flusher.Flush()
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
