package schema

import (
	"fmt"
	"runtime"
	"testing"
	"time"
)

// Values shared across compiled schemas hold nothing alive: a cached
// pattern goes once its schemas are collected.

func collectGarbage() {
	for range 6 {
		runtime.GC()
		time.Sleep(time.Millisecond)
	}
}

func TestSharedRegex(t *testing.T) {
	t.Run("share a pattern's regular expression and drop it with the last schema that uses it", func(t *testing.T) {
		collectGarbage()
		before := sharedRegexCount()
		validators := make([]*Validator, 50)
		for i := range validators {
			v, err := Compile(map[string]any{"type": "string", "pattern": fmt.Sprintf("^unique-%d$", i)}, CompileOptions{})
			if err != nil {
				t.Fatal(err)
			}
			validators[i] = v
		}
		again, err := Compile(map[string]any{"type": "string", "pattern": "^unique-0$"}, CompileOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if n := sharedRegexCount(); n != before+50 {
			t.Errorf("count = %d, want %d", n, before+50)
		}
		if !again.Check("unique-0") {
			t.Error("unique-0 does not match")
		}
		runtime.KeepAlive(validators)
		validators = nil
		collectGarbage()
		// again still uses ^unique-0$; the other 49 patterns are gone.
		if n := sharedRegexCount(); n != before+1 {
			t.Errorf("count = %d, want %d", n, before+1)
		}
		runtime.KeepAlive(again)
	})
}
