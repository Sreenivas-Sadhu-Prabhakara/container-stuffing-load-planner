package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/container-stuffing-load-planner/internal/load"
)

func newTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui, _ := fs.Sub(webFiles, "web")
	return NewServer(store, ui), path
}

func call(t *testing.T, s *Server, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(method, path, &buf))
	return rec
}

var job = load.RawInput{CartonL: "60", CartonW: "40", CartonH: "40", CartonUnit: "cm", GrossKg: "18", NetKg: "16.5", UnitsPer: "24", Upright: true, OrderUnits: "10,000"}

func TestPlanEndToEnd(t *testing.T) {
	s, _ := newTestServer(t)
	rec := call(t, s, "POST", "/api/plan", planRequest{Raw: job})
	if rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	var out planResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.CartonsNeeded != 417 || out.Fits[0].Cartons != 240 || out.Plan == nil || out.ChosenBy != "best" {
		t.Fatalf("%+v", out)
	}
	if !out.Plan.Draft || out.Plan.UnitsShipped != 10000 {
		t.Fatalf("%+v", out.Plan)
	}
	// Choosing too few containers gives a short plan, not an error.
	rec = call(t, s, "POST", "/api/plan", planRequest{Raw: job, Counts: map[string]int{"20GP": 1}})
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.ChosenBy != "you" || out.Plan.ShortUnits != 4240 {
		t.Fatalf("%+v", out.Plan)
	}
}

func TestPlanWithBadFieldsShowsNoNumbers(t *testing.T) {
	s, _ := newTestServer(t)
	bad := job
	bad.GrossKg = "18,5"
	rec := call(t, s, "POST", "/api/plan", planRequest{Raw: bad})
	if rec.Code != http.StatusUnprocessableEntity || strings.Contains(rec.Body.String(), `"plan"`) || !strings.Contains(rec.Body.String(), "grossKg") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestPlanCSV(t *testing.T) {
	s, _ := newTestServer(t)
	rec := call(t, s, "POST", "/api/plan.csv", planRequest{Raw: job, Counts: map[string]int{"20GP": 2}})
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Disposition"), `"load-plan.csv"`) {
		t.Fatalf("%d %v", rec.Code, rec.Header())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "DRAFT") || !strings.Contains(body, "3960.000") {
		t.Fatal(body)
	}
}

func TestDisabledContainerCannotBeChosen(t *testing.T) {
	s, _ := newTestServer(t)
	settings := rawSettings(t, s)
	settings.Containers[0].Enabled = false
	if rec := call(t, s, "PUT", "/api/settings", settings); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	var out planResponse
	_ = json.Unmarshal(call(t, s, "POST", "/api/plan", planRequest{Raw: job, Counts: map[string]int{"20GP": 2}}).Body.Bytes(), &out)
	if out.Plan != nil || !strings.Contains(out.PlanError, "switched off") {
		t.Fatalf("%+v", out)
	}
}

// Settings with one bad figure save nothing at all.
func TestSettingsAllOrNothing(t *testing.T) {
	s, _ := newTestServer(t)
	settings := rawSettings(t, s)
	settings.Containers[0].TareKg = "2,300"
	settings.Containers[1].MaxGrossKg = "30,48"
	rec := call(t, s, "PUT", "/api/settings", settings)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatal(rec.Body.String())
	}
	s.store.Read(func(d *Data) {
		if d.Settings.Containers[0].TareG.Value != 2180000 {
			t.Fatal("a good figure was saved alongside a bad one")
		}
	})
}

// Jobs survive a restart, exactly as typed.
func TestJobsPersist(t *testing.T) {
	s, path := newTestServer(t)
	rec := call(t, s, "POST", "/api/jobs", jobRequest{Name: "Order A", Raw: job, Counts: map[string]int{"20GP": 2}})
	if rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	if rec := call(t, s, "POST", "/api/jobs", jobRequest{Name: " ", Raw: job}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatal("a nameless job was saved")
	}
	again, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	again.Read(func(d *Data) {
		if len(d.Jobs) != 1 || d.Jobs[0].Raw.OrderUnits != "10,000" || d.Jobs[0].Raw.CartonUnit != "cm" || d.Jobs[0].Counts["20GP"] != 2 {
			t.Fatalf("%+v", d.Jobs)
		}
	})
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("data file mode %v", info.Mode().Perm())
	}
	var id string
	again.Read(func(d *Data) { id = d.Jobs[0].ID })
	if rec := call(t, s, "DELETE", "/api/jobs?id="+id, nil); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	if rec := call(t, s, "DELETE", "/api/jobs?id="+id, nil); rec.Code != http.StatusNotFound {
		t.Fatal("deleting a missing job said it worked")
	}
}

// Trap 23: a damaged file must not open as a fresh one with the typical
// figures quietly back in place.
func TestDamagedDataFileIsRefused(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{"empty.json": "", "cut.json": `{"settings":{"containers":[`, "other.json": `{"jobs":[]}`} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenStore(path); err == nil {
			t.Errorf("%s opened", name)
		}
	}
}

func TestFailedWriteChangesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	s, err := OpenStore(filepath.Join(dir, "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	margin := func() (m int64) { s.Read(func(d *Data) { m = d.Settings.MarginG }); return }
	set := func(v int64, fail error) error {
		return s.Write(func(d *Data) error { d.Settings.MarginG = v; return fail })
	}
	if err := set(100, nil); err != nil {
		t.Fatal(err)
	}
	if err := set(200, errors.New("no")); err == nil || margin() != 100 {
		t.Fatalf("a rejected edit left %d", margin())
	}
	_ = os.RemoveAll(dir)
	_ = os.WriteFile(dir, nil, 0o600) // the folder is now a file, so the save fails
	if err := set(300, nil); err == nil || margin() != 100 {
		t.Fatalf("a failed save left %d", margin())
	}
}

func TestUIIsServed(t *testing.T) {
	s, _ := newTestServer(t)
	rec := call(t, s, "GET", "/", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Content-Security-Policy") {
		t.Fatal(rec.Code)
	}
}

func rawSettings(t *testing.T, s *Server) load.RawSettings {
	t.Helper()
	var st stateResponse
	_ = json.Unmarshal(call(t, s, "GET", "/api/state", nil).Body.Bytes(), &st)
	r := load.RawSettings{AllowL: "50", AllowW: "20", AllowH: "50", Currency: "INR"}
	for _, c := range st.Settings.Containers {
		r.Containers = append(r.Containers, load.RawContainer{Code: c.Code, Enabled: c.Enabled,
			InsideL: itoa(c.InsideL.Value), InsideW: itoa(c.InsideW.Value), InsideH: itoa(c.InsideH.Value),
			DoorW: itoa(c.DoorW.Value), DoorH: itoa(c.DoorH.Value), TareKg: load.KgPlain(c.TareG.Value), MaxGrossKg: load.KgPlain(c.MaxGrossG.Value)})
	}
	return r
}

func itoa(v int64) string { return strings.TrimSuffix(load.KgPlain(v*1000), ".000") }
