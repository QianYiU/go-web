package core

import (
	"testing"
	"time"
)

func TestDefinitionValidation(t *testing.T) {
	valid := Definition{" test ", HealthCheck, nil, "0 12 * * *", "UTC", DefaultTimeoutMs}
	d, err := valid.Validate(time.Unix(0, 0))
	if err != nil || d.Name != "test" || string(d.Parameters) != "{}" {
		t.Fatal(d, err)
	}
	for _, expr := range []string{
		"* * * *", "* * * * * * *", "0 0 31 2 *", "* * * * 9", "*/0 * * * *", "1,,2 3 * * *", "TZ=UTC * * * * *",
		"0 0 * * 2#6", "0 0 * * 5-7/0", "0 0 * * 7-6", "0 0 * * 7/2/3", "0 0 * * 1-8/2", "0 0 * * BAD/2", "0 0 * * 0--0",
		"0 0 L,L * *", "0 0 * * 1L,1L", "0 0 * * 1L,8L", "0 0 * * L", "0 0 * * 1#1,5L", "* * * 31 2,4 *",
	} {
		bad := valid
		bad.CronExpression = expr
		if _, err := bad.Validate(time.Unix(0, 0)); err == nil {
			t.Error("accepted", expr)
		}
	}
	for _, zone := range []string{"", "Local", "Mars/Olympus", "../UTC"} {
		if _, err := ParseSchedule("* * * * *", zone); err == nil {
			t.Error("accepted", zone)
		}
	}
	for _, timeout := range []int32{0, 999, 3600001} {
		bad := valid
		bad.TimeoutMs = timeout
		if _, err := bad.Validate(time.Unix(0, 0)); err == nil {
			t.Error("accepted timeout", timeout)
		}
	}
}
