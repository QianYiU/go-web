package core

import (
	"strings"
	"testing"
	"time"
)

const testUUID = "bc11d5c9-a687-4008-9187-6254664f0d34"

func TestKeys(t *testing.T) {
	key, err := ManualKey(10, 9, " "+testUUID+" ")
	if err != nil || key != "manual:10:9:"+testUUID {
		t.Fatal(key, err)
	}
	for _, invalid := range []string{"", "abc", strings.ReplaceAll(testUUID, "-", ""), "urn:uuid:" + testUUID} {
		if _, err := ManualKey(10, 9, invalid); err == nil {
			t.Error("accepted", invalid)
		}
	}
	key, err = ScheduledKey(9, 2, time.UnixMilli(123456))
	if err != nil || key != "scheduled:9:v2:123456" || JobID(key) != "scheduled-e1660a8db9c994b8480d0a63a6f9feb6406432c589184fb500fcbce7bd435e23" {
		t.Fatal(key, JobID(key), err)
	}
}
