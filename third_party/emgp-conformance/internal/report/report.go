package report

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type Report struct {
	SchemaVersion  string       `json:"schema_version"`
	SuiteVersion   string       `json:"suite_version"`
	ProfileVersion string       `json:"profile_version"`
	GeneratedAt    time.Time    `json:"generated_at"`
	Target         Target       `json:"target"`
	Outcome        string       `json:"outcome"`
	Counts         Counts       `json:"counts"`
	Tests          []TestResult `json:"tests"`
	Limitations    []string     `json:"limitations,omitempty"`
}

type Target struct {
	Name            string `json:"name,omitempty"`
	Endpoint        string `json:"endpoint"`
	ProtocolVersion string `json:"protocol_version"`
}

type Counts struct {
	Pass  int `json:"pass"`
	Fail  int `json:"fail"`
	Error int `json:"error"`
	Skip  int `json:"skip"`
}

type TestResult struct {
	ID        string        `json:"id"`
	Module    string        `json:"module"`
	Title     string        `json:"title"`
	Status    string        `json:"status"`
	Message   string        `json:"message,omitempty"`
	Evidence  []string      `json:"evidence,omitempty"`
	Duration  time.Duration `json:"duration_ns"`
	StartedAt time.Time     `json:"started_at"`
}

func (r *Report) Recount() {
	r.Counts = Counts{}
	for _, t := range r.Tests {
		switch t.Status {
		case "PASS":
			r.Counts.Pass++
		case "FAIL":
			r.Counts.Fail++
		case "ERROR":
			r.Counts.Error++
		case "SKIP":
			r.Counts.Skip++
		}
	}
	if r.Counts.Fail > 0 || r.Counts.Error > 0 {
		r.Outcome = "failed"
	} else if r.Counts.Skip > 0 {
		r.Outcome = "incomplete"
	} else {
		// The runner is scoped by the selected test IDs and cannot certify the
		// entire profile unless every required module is covered.
		r.Outcome = "selected-tests-passed"
	}
}

func WriteJSON(path string, r Report) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil && filepath.Dir(path) != "." {
		return err
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

type junitSuites struct {
	XMLName xml.Name     `xml:"testsuites"`
	Suites  []junitSuite `xml:"testsuite"`
}
type junitSuite struct {
	Name     string      `xml:"name,attr"`
	Tests    int         `xml:"tests,attr"`
	Failures int         `xml:"failures,attr"`
	Errors   int         `xml:"errors,attr"`
	Skipped  int         `xml:"skipped,attr"`
	Time     float64     `xml:"time,attr"`
	Cases    []junitCase `xml:"testcase"`
}
type junitCase struct {
	ID      string        `xml:"id,attr"`
	Name    string        `xml:"name,attr"`
	Time    float64       `xml:"time,attr"`
	Failure *junitProblem `xml:"failure,omitempty"`
	Error   *junitProblem `xml:"error,omitempty"`
	Skipped *junitProblem `xml:"skipped,omitempty"`
}
type junitProblem struct {
	Message string `xml:"message,attr,omitempty"`
	Body    string `xml:",chardata"`
}

func WriteJUnit(path string, r Report) error {
	js := junitSuite{Name: "EMGP", Tests: len(r.Tests)}
	for _, t := range r.Tests {
		c := junitCase{ID: t.ID, Name: t.Title, Time: t.Duration.Seconds()}
		js.Time += c.Time
		switch t.Status {
		case "FAIL":
			js.Failures++
			c.Failure = &junitProblem{Message: t.Message}
		case "ERROR":
			js.Errors++
			c.Error = &junitProblem{Message: t.Message}
		case "SKIP":
			js.Skipped++
			c.Skipped = &junitProblem{Message: t.Message}
		}
		js.Cases = append(js.Cases, c)
	}
	data, err := xml.MarshalIndent(junitSuites{Suites: []junitSuite{js}}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil && filepath.Dir(path) != "." {
		return err
	}
	return os.WriteFile(path, append([]byte(xml.Header), data...), 0o644)
}

func Summary(r Report) string {
	return fmt.Sprintf("%s: %d passed, %d failed, %d errors, %d skipped", r.Outcome, r.Counts.Pass, r.Counts.Fail, r.Counts.Error, r.Counts.Skip)
}
