package admin

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
)

var (
	errReportUnset   = errors.New("conformance report path is unset")
	errReportMissing = errors.New("conformance report is missing")
	errReportRead    = errors.New("conformance report could not be read")
	errReportBig     = errors.New("conformance report is too large")
	errReportInvalid = errors.New("conformance report is not valid JSON")
)

// Conformance writes the JSON report at admin.conformance_report_path.
// An empty path or a missing file is HTTP 404. The body never includes the
// path, an operating-system error, or a token.
func (h *Handler) Conformance(w http.ResponseWriter, r *http.Request) {
	if !requireGET(w, r) {
		return
	}
	path := ""
	if cfg := h.config(); cfg != nil {
		path = cfg.Admin.ConformanceReportPath
	}
	body, err := loadReport(path)
	if err != nil {
		writeReportError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func loadReport(path string) ([]byte, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, errReportUnset
	}
	// Path comes from admin.conformance_report_path, never from the query string.
	f, err := os.Open(path) //nolint:gosec // G304: admin.conformance_report_path is operator configuration, not request input.
	if err != nil {
		if os.IsNotExist(err) {
			return nil, errReportMissing
		}
		return nil, errReportRead
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return nil, errReportRead
	}
	if st.IsDir() {
		return nil, errReportMissing
	}
	if st.Size() > maxReportBytes {
		return nil, errReportBig
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxReportBytes+1))
	if err != nil {
		return nil, errReportRead
	}
	if int64(len(raw)) > maxReportBytes {
		return nil, errReportBig
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, errReportInvalid
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, errReportInvalid
	}
	v = scrubJSON(v)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, errReportInvalid
	}
	return scrubEncoded(buf.Bytes()), nil
}

func writeReportError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errReportUnset):
		writeJSON(w, http.StatusNotFound, apiError{
			Error:   "not_found",
			Message: "conformance report is not configured",
			Hint:    "Set admin.conformance_report_path to the suite JSON report.",
		})
	case errors.Is(err, errReportMissing):
		writeJSON(w, http.StatusNotFound, apiError{
			Error:   "not_found",
			Message: "conformance report file is missing",
			Hint:    "Write the suite JSON report to admin.conformance_report_path.",
		})
	case errors.Is(err, errReportBig):
		writeJSON(w, http.StatusRequestEntityTooLarge, apiError{
			Error:   "too_large",
			Message: "conformance report is larger than 4 MiB",
			Hint:    "Point admin.conformance_report_path at a single suite JSON report.",
		})
	case errors.Is(err, errReportRead):
		writeJSON(w, http.StatusInternalServerError, apiError{
			Error:   "read_failed",
			Message: "conformance report could not be read",
			Hint:    "Check that the gateway process can read admin.conformance_report_path.",
		})
	default:
		writeJSON(w, http.StatusInternalServerError, apiError{
			Error:   "invalid_report",
			Message: "conformance report must be one JSON value",
			Hint:    "Replace the file with the suite JSON report.",
		})
	}
}
