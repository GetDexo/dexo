package manager

import (
	"errors"
	"time"
)

const maxScheduleDelay = 365 * 24 * time.Hour

func parseNotBefore(raw string, now time.Time) (*time.Time, error) {
	if raw == "" {
		return nil, nil
	}
	at, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return nil, errors.New("not_before must be an RFC3339 timestamp")
	}
	if err := validateNotBefore(&at, now); err != nil {
		return nil, err
	}
	at = at.UTC()
	return &at, nil
}

func validateNotBefore(at *time.Time, now time.Time) error {
	if at == nil {
		return nil
	}
	if !at.After(now) {
		return errors.New("not_before must be in the future")
	}
	if at.Sub(now) > maxScheduleDelay {
		return errors.New("not_before must be within 365 days")
	}
	return nil
}
