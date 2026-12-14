package runner

import (
	"bufio"
	"io"
	"strings"
)

// sseEvent is one dispatched Server-Sent Event. Comments are collected
// separately and are never treated as events.
type sseEvent struct {
	Event string
	Data  string
	ID    string
}

func parseSSE(r io.Reader, onComment func(string), onEvent func(sseEvent) bool) error {
	br := bufio.NewReader(r)
	var msg sseEvent
	var data []string
	firstLine := true
	dispatch := func() bool {
		if len(data) == 0 && msg.Event == "" && msg.ID == "" {
			return true
		}
		msg.Data = strings.Join(data, "\n")
		keep := true
		if onEvent != nil {
			keep = onEvent(msg)
		}
		msg = sseEvent{}
		data = nil
		return keep
	}
	for {
		line, err := br.ReadString('\n')
		gotLine := err == nil || (err == io.EOF && len(line) > 0)
		if gotLine {
			line = strings.TrimSuffix(line, "\n")
			line = strings.TrimSuffix(line, "\r")
			if firstLine {
				line = strings.TrimPrefix(line, "\ufeff")
				firstLine = false
			}
			if line == "" {
				if !dispatch() {
					return nil
				}
			} else if strings.HasPrefix(line, ":") {
				if onComment != nil {
					onComment(strings.TrimPrefix(line, ":"))
				}
			} else {
				field, value, found := strings.Cut(line, ":")
				if !found {
					value = ""
				} else if strings.HasPrefix(value, " ") {
					value = value[1:]
				}
				switch field {
				case "event":
					msg.Event = value
				case "data":
					data = append(data, value)
				case "id":
					if !strings.Contains(value, "\x00") {
						msg.ID = value
					}
				}
			}
		}
		if err != nil {
			if err == io.EOF {
				_ = dispatch()
				return nil
			}
			return err
		}
	}
}
