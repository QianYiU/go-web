package auth

import (
	"strconv"
	"testing"
	"testing/synctest"
	"time"
)

func TestLocalCounters(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var c localCounters
		if c.count("user", true) != 1 {
			t.Fatal("first failure")
		}
		time.Sleep(attemptWindow - time.Second)
		if c.count("user", true) != 2 {
			t.Fatal("lost count")
		}
		time.Sleep(time.Second)
		if c.count("user", false) != 0 {
			t.Error("later failure extended the window")
		}
		for i := range maxLocal + 1 {
			c.count(strconv.Itoa(i), true)
		}
		if len(c.keys) != maxLocal || c.count("0", false) != 0 || c.count("1", false) != 1 {
			t.Fatal("bounded eviction")
		}
		c.clear("1")
		if c.count("1", false) != 0 {
			t.Fatal("success did not reset counter")
		}
	})
}
