package core

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

func (d Definition) Validate(from time.Time) (Definition, error) {
	d.Name = strings.TrimSpace(d.Name)
	d.HandlerKey = strings.TrimSpace(d.HandlerKey)
	d.CronExpression = strings.TrimSpace(d.CronExpression)
	d.Timezone = strings.TrimSpace(d.Timezone)
	if d.Name == "" || utf8.RuneCountInString(d.Name) > 100 || d.TimeoutMs < 1000 || d.TimeoutMs > 3600000 {
		return Definition{}, errors.New("invalid scheduled task name or timeout")
	}
	schedule, err := ParseSchedule(d.CronExpression, d.Timezone)
	if err != nil {
		return Definition{}, err
	}
	if _, err = schedule.Next(from); err != nil {
		return Definition{}, err
	}
	d.Parameters, err = Parameters(d.HandlerKey, d.Parameters)
	if err != nil {
		return Definition{}, err
	}
	return d, nil
}
