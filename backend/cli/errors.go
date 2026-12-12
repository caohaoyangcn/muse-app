package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

const (
	exitOK        = 0
	exitInternal  = 1
	exitUsage     = 2
	exitNotFound  = 3
	exitAmbiguous = 4
	exitDatabase  = 5
)

type candidate struct {
	ID       int64  `json:"id"`
	Code     string `json:"code,omitempty"`
	FileName string `json:"fileName"`
	Path     string `json:"path"`
	Part     string `json:"part,omitempty"`
}

type cliError struct {
	code       string
	message    string
	exit       int
	candidates []candidate
}

func (e *cliError) Error() string { return e.message }

func usageError(format string, args ...any) *cliError {
	return &cliError{code: "usage", message: fmt.Sprintf(format, args...), exit: exitUsage}
}

func notFoundError(format string, args ...any) *cliError {
	return &cliError{code: "not_found", message: fmt.Sprintf(format, args...), exit: exitNotFound}
}

func ambiguousError(candidates []candidate, format string, args ...any) *cliError {
	return &cliError{code: "ambiguous", message: fmt.Sprintf(format, args...), exit: exitAmbiguous, candidates: candidates}
}

func databaseError(format string, args ...any) *cliError {
	return &cliError{code: "database_unavailable", message: fmt.Sprintf(format, args...), exit: exitDatabase}
}

type errorBody struct {
	Code       string      `json:"code"`
	Message    string      `json:"message"`
	Candidates []candidate `json:"candidates,omitempty"`
}

type errorEnvelope struct {
	Error errorBody `json:"error"`
}

func writeError(w io.Writer, jsonMode bool, err error) {
	var ce *cliError
	if !errors.As(err, &ce) {
		ce = &cliError{code: "internal", message: err.Error(), exit: exitInternal}
	}
	if jsonMode {
		_ = json.NewEncoder(w).Encode(errorEnvelope{Error: errorBody{
			Code:       ce.code,
			Message:    ce.message,
			Candidates: ce.candidates,
		}})
		return
	}
	_, _ = fmt.Fprintf(w, "muse-cli: %s\n", ce.message)
	for _, c := range ce.candidates {
		code := c.Code
		if code == "" {
			code = "-"
		}
		_, _ = fmt.Fprintf(w, "  id=%d code=%s file=%s\n", c.ID, code, c.FileName)
	}
}
