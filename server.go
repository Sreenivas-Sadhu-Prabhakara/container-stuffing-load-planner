package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/container-stuffing-load-planner/internal/load"
)

const maxBodyBytes = 1 << 20

// Server wires the local interface and the JSON API over one Store. All
// arithmetic happens here and in internal/load; the page only draws answers.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	now   func() time.Time
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), now: time.Now}
	s.mux.Handle("GET /", http.FileServerFS(ui))
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("POST /api/plan", s.handlePlan)
	s.mux.HandleFunc("POST /api/plan.csv", s.handlePlanCSV)
	s.mux.HandleFunc("PUT /api/settings", s.handleSettings)
	s.mux.HandleFunc("POST /api/jobs", s.handleSaveJob)
	s.mux.HandleFunc("DELETE /api/jobs", s.handleDeleteJob)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

type stateResponse struct {
	DataFile string              `json:"dataFile"`
	Settings load.Settings       `json:"settings"`
	Jobs     []Job               `json:"jobs"`
	Pallets  []load.PalletPreset `json:"pallets"`
	VGMRule  string              `json:"vgmRule"`
	Defaults load.Allowance      `json:"defaultAllowance"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{DataFile: s.store.Path(), Pallets: load.PalletPresets(), VGMRule: load.SrcVGM, Defaults: load.DefaultAllowance()}
	s.store.Read(func(d *Data) {
		out.Settings = d.Settings
		out.Jobs = append([]Job{}, d.Jobs...)
	})
	writeJSON(w, http.StatusOK, out)
}

type planRequest struct {
	Raw    load.RawInput  `json:"raw"`
	Counts map[string]int `json:"counts"`
}

type planResponse struct {
	Input         load.Input        `json:"input"`
	CartonsNeeded int64             `json:"cartonsNeeded"`
	Fits          []load.Fit        `json:"fits"`
	Enabled       []bool            `json:"enabled"`
	Combos        []load.Combo      `json:"combos"`
	ComboWhy      string            `json:"comboWhy"`
	ComboError    string            `json:"comboError,omitempty"`
	Chosen        map[string]int    `json:"chosen"`
	ChosenBy      string            `json:"chosenBy"` // "best" or "you"
	Plan          *load.Plan        `json:"plan,omitempty"`
	PlanError     string            `json:"planError,omitempty"`
	Settings      load.Settings     `json:"settings"`
	VGMRule       string            `json:"vgmRule"`
	FieldErrors   []load.FieldError `json:"fieldErrors,omitempty"`
}

// plan does the whole job for one request. A request with any field problem
// gets the problems and no numbers at all, so a half-read job never shows a
// plan.
func (s *Server) plan(req planRequest) (planResponse, int) {
	out := planResponse{VGMRule: load.SrcVGM, Fits: []load.Fit{}, Combos: []load.Combo{}, Chosen: map[string]int{}}
	in, errs := req.Raw.Parse()
	if len(errs) > 0 {
		out.FieldErrors = errs
		return out, http.StatusUnprocessableEntity
	}
	s.store.Read(func(d *Data) { out.Settings = d.Settings })
	out.Input, out.CartonsNeeded = in, in.CartonsNeeded()
	specs := out.Settings.Containers
	for _, c := range specs {
		out.Fits = append(out.Fits, load.FitContainer(c, in, out.Settings.Allowance, out.Settings.MarginG))
		out.Enabled = append(out.Enabled, c.Enabled)
	}
	combos, why, err := load.Combos(specs, out.Fits, out.CartonsNeeded, 5)
	if err != nil {
		out.ComboError = err.Error()
	} else {
		out.Combos, out.ComboWhy = combos, why
	}

	chosen := map[string]int{}
	for code, n := range req.Counts {
		if n != 0 {
			chosen[code] = n
		}
	}
	out.ChosenBy = "you"
	if len(chosen) == 0 && len(out.Combos) > 0 {
		chosen, out.ChosenBy = out.Combos[0].Counts, "best"
	}
	for code := range chosen {
		for _, c := range specs {
			if c.Code == code && !c.Enabled {
				out.PlanError = c.Label + " is switched off under Containers & limits"
				return out, http.StatusOK
			}
		}
	}
	out.Chosen = chosen
	if len(chosen) == 0 {
		out.PlanError = "no container mix carries this order — see the reason under each container type"
		return out, http.StatusOK
	}
	p, err := load.Allocate(specs, out.Fits, chosen, in)
	if err != nil {
		out.PlanError = err.Error()
		return out, http.StatusOK
	}
	out.Plan = &p
	return out, http.StatusOK
}

func (s *Server) handlePlan(w http.ResponseWriter, r *http.Request) {
	var req planRequest
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out, status := s.plan(req)
	writeJSON(w, status, out)
}

func (s *Server) handlePlanCSV(w http.ResponseWriter, r *http.Request) {
	var req planRequest
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out, status := s.plan(req)
	if status != http.StatusOK {
		writeJSON(w, status, out)
		return
	}
	if out.Plan == nil {
		writeError(w, http.StatusUnprocessableEntity, errors.New(out.PlanError))
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	// The file name carries no order or buyer detail.
	w.Header().Set("Content-Disposition", `attachment; filename="load-plan.csv"`)
	_, _ = w.Write(load.PackingCSV(*out.Plan, out.Input))
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var raw load.RawSettings
	if err := decodeBody(r, &raw); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var fieldErrs []load.FieldError
	err := s.store.Write(func(d *Data) error {
		next, errs := load.ApplySettings(d.Settings, raw, s.now().Format("2006-01-02"))
		if len(errs) > 0 {
			fieldErrs = errs
			return errors.New("settings not saved")
		}
		d.Settings = next
		return nil
	})
	if len(fieldErrs) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "nothing was saved: fix the figures marked", "fieldErrors": fieldErrs})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.handleState(w, r)
}

type jobRequest struct {
	ID     string         `json:"id"`
	Name   string         `json:"name"`
	Raw    load.RawInput  `json:"raw"`
	Counts map[string]int `json:"counts"`
}

func (s *Server) handleSaveJob(w http.ResponseWriter, r *http.Request) {
	var req jobRequest
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len([]rune(req.Name)) > 80 {
		writeError(w, http.StatusUnprocessableEntity, errors.New("give the job a name of up to 80 characters"))
		return
	}
	req.Raw.Name = req.Name
	for code, n := range req.Counts {
		if n < 0 || n > 500 {
			writeError(w, http.StatusUnprocessableEntity, fmt.Errorf("%d containers of %s is not a count this tool keeps", n, code))
			return
		}
	}
	saved := ""
	err := s.store.Write(func(d *Data) error {
		job := Job{ID: req.ID, Name: req.Name, Raw: req.Raw, Counts: req.Counts, SavedAt: s.now().Format("2006-01-02 15:04")}
		if job.ID != "" {
			for i := range d.Jobs {
				if d.Jobs[i].ID == job.ID {
					d.Jobs[i] = job
					saved = job.ID
					return nil
				}
			}
			return fmt.Errorf("there is no saved job %q to update", job.ID)
		}
		job.ID = newID()
		d.Jobs = append(d.Jobs, job)
		saved = job.ID
		return nil
	})
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": saved})
}

func (s *Server) handleDeleteJob(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	err := s.store.Write(func(d *Data) error {
		for i := range d.Jobs {
			if d.Jobs[i].ID == id {
				d.Jobs = append(d.Jobs[:i], d.Jobs[i+1:]...)
				return nil
			}
		}
		return fmt.Errorf("there is no saved job %q", id)
	})
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
}

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func decodeBody(r *http.Request, target any) error {
	body := http.MaxBytesReader(nil, r.Body, maxBodyBytes)
	dec := json.NewDecoder(body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("the request was empty")
		}
		return fmt.Errorf("the request could not be read: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(true)
	_ = enc.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
