package harmony

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"sync"
	"testing"
)

func TestArkAppendUIJSON(t *testing.T) {
	for _, fixture := range []struct {
		name string
		data func(testing.TB) []byte
		max  int
	}{{"tasks", compiledTasksHAP, 1000}, {"lazy", compiledLazyListHAP, 20000}} {
		t.Run(fixture.name, func(t *testing.T) {
			data := fixture.data(t)
			legacy, err := NewRuntime(data, fixture.name+".hap")
			if err != nil {
				t.Fatal(err)
			}
			direct, err := NewRuntime(data, fixture.name+".hap")
			if err != nil {
				t.Fatal(err)
			}
			initial := legacy.ExportUI()
			list := findTaskNode(&initial.Root, "List", "")
			if list == nil {
				t.Fatal(initial.Diagnostic)
			}
			const prefix = "{\"harmony\":"
			initialWire, err := direct.AppendUIJSON(nil)
			if err != nil {
				t.Fatal(err)
			}
			retained := bytes.Clone(initialWire)
			for _, index := range []int{-1, 1, 4, 500, fixture.max - 1, 0} {
				if index >= 0 {
					legacy.ApplyAction(list.Action, strconv.Itoa(index))
					direct.ApplyAction(list.Action, strconv.Itoa(index))
				}
				public := legacy.ExportUI()
				expected, err := json.Marshal(public)
				if err != nil {
					t.Fatal(err)
				}
				actual, err := direct.AppendUIJSON(append(make([]byte, 0, 32<<10), prefix...))
				if err != nil {
					t.Fatal(err)
				}
				actual = append(actual, '}')
				if !bytes.Equal(actual, append(append([]byte(prefix), expected...), '}')) {
					t.Fatalf("serialized snapshot differs at index %d", index)
				}
				if !bytes.Equal(initialWire, retained) {
					t.Fatal("writing a new snapshot changed bytes already returned")
				}
			}
		})
	}
}

func TestArkAppendUIJSONConcurrent(t *testing.T) {
	rt, err := NewRuntime(compiledTasksHAP(t), "tasks.hap")
	if err != nil {
		t.Fatal(err)
	}
	ui := rt.ExportUI()
	list := findTaskNode(&ui.Root, "List", "")
	if list == nil {
		t.Fatal(ui.Diagnostic)
	}
	action := list.Action
	var wg sync.WaitGroup
	failures := make(chan error, 4)
	for worker := 0; worker < 4; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				if worker == 0 {
					rt.ApplyAction(action, strconv.Itoa(i*13))
				}
				var ui UIExport
				if worker%2 == 0 {
					wire, err := rt.AppendUIJSON(nil)
					if err == nil {
						err = json.Unmarshal(wire, &ui)
					}
					if err != nil {
						failures <- err
						return
					}
				} else {
					ui = rt.ExportUI()
				}
				list := findTaskNode(&ui.Root, "List", "")
				if ui.Diagnostic != "" || list == nil || list.TotalItems != 1000 ||
					list.ScrollIndex < list.FirstIndex || list.ScrollIndex >= list.FirstIndex+len(list.Children) {
					failures <- fmt.Errorf("inconsistent concurrent snapshot at sample %d: %q", i, ui.Diagnostic)
					return
				}
				if worker%2 == 1 {
					// Public mutations must not affect an in-flight encoder.
					for j := range list.Children {
						list.Children[j].Type = "caller node"
					}
				} else if list.Children[0].Type != "Card" {
					failures <- fmt.Errorf("serialization observed caller mutation at sample %d", i)
					return
				}
			}
		}(worker)
	}
	wg.Wait()
	close(failures)
	for failure := range failures {
		t.Error(failure)
	}
}

func BenchmarkArkScrollJSON(b *testing.B) {
	for _, fixture := range []struct {
		name string
		data func(testing.TB) []byte
		max  int
	}{{"1000", compiledTasksHAP, 1000}, {"20000", compiledLazyListHAP, 20000}} {
		hap := fixture.data(b)
		for _, path := range []string{"public", "direct"} {
			for _, scroll := range []string{"adjacent", "jump"} {
				b.Run(fixture.name+"/"+scroll+"/"+path, func(b *testing.B) {
					rt, err := NewRuntime(hap, "scroll.hap")
					if err != nil {
						b.Fatal(err)
					}
					initial := rt.ExportUI()
					list := findTaskNode(&initial.Root, "List", "")
					if list == nil {
						b.Fatal(initial.Diagnostic)
					}
					values := make([]string, 900)
					for i := range values {
						index := i + 1
						if scroll == "jump" {
							index = ((i + 1) * 97) % fixture.max
						}
						values[i] = strconv.Itoa(index)
					}
					const prefix = "{\"harmony\":"
					buf := append(make([]byte, 0, 32<<10), prefix...)
					b.ReportAllocs()
					idx := 0
					for b.Loop() {
						rt.ApplyAction(list.Action, values[idx%len(values)])
						var wire []byte
						if path == "public" {
							wire, err = json.Marshal(struct {
								Harmony UIExport `json:"harmony"`
							}{rt.ExportUI()})
						} else {
							wire, err = rt.AppendUIJSON(buf)
							wire = append(wire, '}')
							buf = wire[:len(prefix)]
						}
						if err != nil || len(wire) < 100 {
							b.Fatal("invalid serialized snapshot", err)
						}
						idx++
					}
				})
			}
		}
	}
}
