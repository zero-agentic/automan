package harness

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/zero-agentic/automan/internal/llm"
)

func TestZZRoundTrip(t *testing.T) {
	d := OpenDefinitions(t.TempDir())
	for _, tools := range [][]string{{"*"}, {"*", "-*"}, {"phone_?", "-phone_[a-z]*"}, {"phone_*", "-phone_app", "skill"}} {
		def := Definition{Name: "x", Description: "yes", Body: "b", Tools: tools, Model: "123"}
		if err := d.Write(def); err != nil {
			t.Errorf("%v: %v", tools, err)
			continue
		}
		got, ok := d.Get("x")
		if !ok || !reflect.DeepEqual(got.Tools, tools) || got.Description != "yes" || got.Model != "123" {
			t.Errorf("%v: %+v %v", tools, got, ok)
		}
	}
}

func TestZZConcurrent(t *testing.T) {
	s, dir := openSkills(t)
	_ = dir
	var wg sync.WaitGroup
	stop := make(chan struct{})
	bad := 0
	var mu sync.Mutex
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				list, problems := s.List()
				_ = s.Snapshot()
				if len(problems) > 0 {
					mu.Lock()
					bad++
					if bad < 5 {
						fmt.Println("problem", problems, len(list))
					}
					mu.Unlock()
				}
			}
		}()
	}
	for i := 0; i < 200; i++ {
		name := fmt.Sprintf("s%d", i%5)
		s.Write("", edit(name, "d", "b"))
		s.Write(name, edit(name, "d2", "b2"))
		s.SetOn(name, i%2 == 0)
		s.Write(name, edit(name+"-r", "d2", "b2"))
		s.Delete(name + "-r")
		s.Delete(name)
	}
	close(stop)
	wg.Wait()
	t.Log("transient problems:", bad)
}

func TestZZCorruptOff(t *testing.T) {
	s, dir := openSkills(t)
	keep(t, dir, "demo", skillText("demo", "d", "", "b"), nil)
	s.SetOn("demo", false)
	os.WriteFile(filepath.Join(dir, "off.json"), []byte("[oops"), 0o600)
	t.Log(names(s.Snapshot().List()))
}

func TestZZNewTaskTool(t *testing.T) {
	srv := append(server(t), llm.Tool{Name: "phone_task_new"}, llm.Tool{Name: "phone_connect"})
	t.Log(toolNames(Definition{Tools: []string{"phone_*"}}.tools(srv, nil, false)))
}
