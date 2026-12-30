package guest

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"aphel/database"
	"aphel/fault"
	"aphel/modules/wasm_runtime/catalog"
	"aphel/plugin/wasm"
)

const (
	unnamedFailure  = "plugin_error"
	internalCode    = "internal_error"
	longestCode     = 64
	codeCharacters  = "abcdefghijklmnopqrstuvwxyz0123456789_"
	concurrentWrite = "a concurrent write got in the way; reload and apply the change again"
)

var kindOfStatus = map[int]fault.Kind{
	http.StatusUnauthorized: fault.Unauthorized, http.StatusForbidden: fault.Forbidden, http.StatusNotFound: fault.NotFound,
	http.StatusConflict: fault.Conflict, http.StatusRequestEntityTooLarge: fault.TooLarge, http.StatusTooManyRequests: fault.RateLimited,
	http.StatusServiceUnavailable: fault.Unavailable,
}

func (c *call) refused(ctx context.Context, err error) error {
	var answered *wasm.Error
	if err == nil {
		return nil
	}
	if !errors.As(err, &answered) {
		slog.WarnContext(ctx, "plugin call failed", "plugin", c.plugin.Key, "error", err)
		return fault.Newf(fault.Unavailable, catalog.CodeFailed, "the plugin %s failed to run", c.plugin.Key)
	}
	code := answered.Code
	if code == "" || len(code) > longestCode || strings.Trim(code, codeCharacters) != "" {
		code = unnamedFailure
	}
	kind := fault.Validation
	if answered.Status != nil && len(answered.Fields) == 0 {
		if known, found := kindOfStatus[int(*answered.Status)]; found {
			kind = known
		}
	}
	failure := fault.New(kind, code, answered.Message)
	for _, problem := range answered.Fields {
		failure.Fields = append(failure.Fields, fault.Violation{Field: problem.Field, Message: problem.Message})
	}
	return failure
}

func (c *call) answer(ctx context.Context, err error) error {
	if database.Contended(err) {
		return answered("version_conflict", concurrentWrite, http.StatusConflict)
	}
	known := fault.From(err)
	status := known.Status()
	if status == http.StatusInternalServerError || known.Kind == fault.Configuration || known.Kind == fault.Unavailable && known.Code == "" {
		slog.ErrorContext(ctx, "plugin host call failed", "plugin", c.plugin.Key, "error", err)
		return answered(internalCode, "internal error", http.StatusInternalServerError)
	}
	reply := answered(known.CodeName(), known.Public(), status)
	for _, problem := range known.Fields {
		reply.Fields = append(reply.Fields, wasm.FieldError{Field: problem.Field, Message: problem.Message})
	}
	return reply
}

func answered(code, message string, status int) *wasm.Error {
	written := uint16(status)
	return &wasm.Error{Code: code, Message: message, Status: &written}
}

func invalid(format string, arguments ...any) error {
	return fault.Newf(fault.Validation, "", format, arguments...)
}
