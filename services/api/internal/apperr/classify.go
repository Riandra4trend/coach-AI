package apperr

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/football-coach-ai/api/internal/messages"
)

const (
	pgUniqueViolation     = "23505"
	pgForeignKeyViolation = "23503"
	pgCheckViolation      = "23514"
	pgExclusionViolation  = "23P01"
	pgInvalidText         = "22P02"
	pgInvalidDatetime     = "22007"
	pgDatetimeOverflow    = "22008"
	pgNumericRange        = "22003"
	pgStringTooLong       = "22001"
	pgSerialization       = "40001"
	pgDeadlock            = "40P01"
	pgQueryCanceled       = "57014"
	pgAdminShutdown       = "57P01"
	pgCannotConnectNow    = "57P03"
	pgTooManyConnections  = "53300"
)

const (
	tableCalendarEvents = "calendar_events"
	tableCurricula      = "curricula"
)

var overlapMessages = map[string]string{
	tableCalendarEvents: messages.CalendarOverlap,
	tableCurricula:      messages.CurriculumOverlap,
}

var duplicateMessages = map[string]string{
	tableCalendarEvents: messages.CalendarDuplicate,
}

var invalidValueCodes = map[string]bool{
	pgCheckViolation: true, pgInvalidText: true, pgInvalidDatetime: true,
	pgDatetimeOverflow: true, pgNumericRange: true, pgStringTooLong: true,
}

var unavailableCodes = map[string]bool{
	pgAdminShutdown: true, pgCannotConnectNow: true, pgTooManyConnections: true,
}

func From(err error) *Error {
	if err == nil {
		return nil
	}
	if known, ok := As(err); ok {
		return known
	}
	switch {
	case errors.Is(err, context.Canceled):
		return Wrap(KindCanceled, messages.Canceled, err)
	case errors.Is(err, context.DeadlineExceeded):
		return Wrap(KindTimeout, messages.Timeout, err)
	case errors.Is(err, pgx.ErrNoRows):
		return Wrap(KindNotFound, messages.NotFound, err)
	}
	if failure, ok := fromPostgres(err); ok {
		return failure
	}
	return Wrap(KindInternal, messages.Internal, err)
}

func fromPostgres(err error) (*Error, bool) {
	var connect *pgconn.ConnectError
	if errors.As(err, &connect) {
		return Wrap(KindUnavailable, messages.Unavailable, err), true
	}
	var pg *pgconn.PgError
	if !errors.As(err, &pg) {
		return nil, false
	}
	switch {
	case pg.Code == pgUniqueViolation:
		return Wrap(KindConflict, tableMessage(duplicateMessages, pg.TableName, messages.Duplicate), err), true
	case pg.Code == pgExclusionViolation:
		return Wrap(KindConflict, tableMessage(overlapMessages, pg.TableName, messages.Overlap), err), true
	case pg.Code == pgForeignKeyViolation:
		return Wrap(KindValidation, messages.ReferenceUnavailable, err), true
	case invalidValueCodes[pg.Code]:
		return Wrap(KindValidation, messages.ValueOutOfRange, err), true
	case pg.Code == pgSerialization, pg.Code == pgDeadlock:
		return Wrap(KindConflict, messages.ChangedWhileSaving, err), true
	case pg.Code == pgQueryCanceled:
		return Wrap(KindTimeout, messages.Timeout, err), true
	case unavailableCodes[pg.Code]:
		return Wrap(KindUnavailable, messages.Unavailable, err), true
	}
	return nil, false
}

func tableMessage(byTable map[string]string, table, fallback string) string {
	if message, known := byTable[table]; known {
		return message
	}
	return fallback
}
