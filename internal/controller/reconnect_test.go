package controller

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestKernelProbabilityBoundary(t *testing.T) {
	rule := func(p string) []string {
		return []string{"-A p -m statistic --mode random --probability " + p + " -j RETURN"}
	}
	if !equivalentRules(rule("0.29985007496"), rule("0.29985007504")) || equivalentRules(rule("0.29985007496"), rule("0.29985007550")) {
		t.Fatal("kernel probability mismatch")
	}
}

func TestWANReconnect(t *testing.T) {
	for _, duration := range []time.Duration{8 * time.Second, 5 * time.Minute} {
		t.Run(duration.String(), func(t *testing.T) {
			x := makeFixture(t)
			x.cfg.Values["main"]["mode"] = "automatic"
			x.uci.Values["uplink"] = x.uci.Values["a"]
			delete(x.uci.Values, "a")
			x.uci.Values["a_member"]["interface"] = "uplink"
			stock := strings.ReplaceAll(x.save, `"a `, `"uplink `)
			x.save = stock
			e := makeEngine(t, x)
			ctx := context.Background()
			s, err := e.refresh(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for i, c := range s.Channels {
				sc := e.state.Schedule[c.Interface]
				sc.Complete = true
				sc.Next = x.now.Add(4 * time.Hour)
				e.state.Schedule[c.Interface] = sc
				e.state.Samples[c.Interface] = Sample{Count: 3, Speed: float64(80 / (i + 1)), At: x.now, Generation: sc.Epoch}
			}
			x.ready(t)
			if err = e.Reconcile(ctx, s, false); err != nil {
				t.Fatal(err)
			}
			previous := append([]int(nil), e.state.Weights...)
			read, run := x.adapter.ReadFile, x.runner.fn
			disconnectFixtureWAN(x)
			offlineRead, offlineRun := x.adapter.ReadFile, x.runner.fn
			x.adapter.ReadFile = func(p string) ([]byte, error) {
				return offlineRead(strings.ReplaceAll(p, "iface_state/uplink", "iface_state/a"))
			}
			x.runner.fn = func(args []string, in string) (string, error) {
				if args[0] == "ubus" && args[2] == "network.interface.uplink" {
					return `{"up":false}`, nil
				}
				return offlineRun(args, in)
			}
			before := mutatingRestoreCount(x)
			if err = e.Tick(ctx); err != nil {
				t.Fatal(err)
			}
			if mutatingRestoreCount(x) != before || !reflect.DeepEqual(e.state.Weights, previous) {
				t.Fatal("rewrote weights during grace")
			}
			x.now = x.now.Add(duration)
			x.ready(t)
			if duration >= 5*time.Minute {
				if err = e.Tick(ctx); err != nil {
					t.Fatal(err)
				}
				if e.state.Weights[0] != 0 {
					t.Fatal("offline member still weighted")
				}
			}
			x.adapter.ReadFile, x.runner.fn, x.save = read, run, stock
			if err = e.Tick(ctx); err != nil {
				t.Fatal(err)
			}
			if duration < 5*time.Minute {
				if e.state.Samples["uplink"].Count != 3 || !reflect.DeepEqual(e.state.Weights, previous) || mutatingRestoreCount(x) != before+1 {
					t.Fatal("failed to restore", e.state)
				}
			} else if e.state.Samples["uplink"].Count != 0 || e.state.Schedule["uplink"].Complete {
				t.Fatal("missing recalibration")
			}
		})
	}
}

func TestOverlappingDisconnectsHaveIndependentDeadlines(t *testing.T) {
	x, e, _ := calibratedAutomaticEngine(t)
	ctx := context.Background()
	read := x.adapter.ReadFile
	down := map[string]bool{"a": true}
	x.adapter.ReadFile = func(path string) ([]byte, error) {
		for name := range down {
			if strings.HasSuffix(path, "iface_state/"+name) {
				return []byte("offline"), nil
			}
		}
		return read(path)
	}
	refresh := func() {
		t.Helper()
		if _, err := e.refresh(ctx); err != nil {
			t.Fatal(err)
		}
	}
	refresh()
	x.now = x.now.Add(4 * time.Minute)
	down["b"] = true
	refresh()
	x.now = x.now.Add(time.Minute)
	refresh()
	if e.state.Samples["a"].Count != 0 || e.state.Samples["b"].Count != 2 {
		t.Fatal("expiry affected the wrong WAN", e.state.Samples)
	}
	delete(down, "b")
	refresh()
	if e.state.Samples["b"].Count != 2 || !e.state.Schedule["b"].Complete {
		t.Fatal("short reconnect discarded calibration")
	}
}

func TestConfigChangeDuringDisconnectDoesNotWaitForReconnect(t *testing.T) {
	x, e, s := calibratedAutomaticEngine(t)
	ctx := context.Background()
	if err := e.Reconcile(ctx, s, false); err != nil {
		t.Fatal(err)
	}
	disconnectFixtureWAN(x)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	x.raw = "changed policy configuration"
	x.now = x.now.Add(2 * time.Minute)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(e.state.Weights, []int{0, 1000}) {
		t.Fatal("configuration change deferred", e.state.Weights)
	}
}
