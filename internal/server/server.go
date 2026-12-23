package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/lihaozhe013/baton/internal/config"
	"github.com/lihaozhe013/baton/internal/db"
	"github.com/lihaozhe013/baton/internal/git"
	"github.com/lihaozhe013/baton/internal/model"
	"github.com/lihaozhe013/baton/internal/runner"
	"github.com/lihaozhe013/baton/internal/scheduler"
)

const maxRequestBody = 2 << 20

// Server exposes the Baton HTTP API and embedded web interface.
type Server struct {
	store     *db.DB
	scheduler *scheduler.Scheduler
	repo      *git.Repo
	broker    *runner.Broker
	repoPath  string
	webFS     fs.FS
	mux       *http.ServeMux
}

// New creates a server with all API routes registered.
func New(store *db.DB, sched *scheduler.Scheduler, repo *git.Repo, broker *runner.Broker, repoPath string, webFS fs.FS) *Server {
	s := &Server{
		store:     store,
		scheduler: sched,
		repo:      repo,
		broker:    broker,
		repoPath:  repoPath,
		webFS:     webFS,
		mux:       http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/agents", s.handleAgents)
	s.mux.HandleFunc("GET /api/settings", s.handleGetSettings)
	s.mux.HandleFunc("PATCH /api/settings", s.handleUpdateSettings)

	s.mux.HandleFunc("GET /api/tasks", s.handleListTasks)
	s.mux.HandleFunc("POST /api/tasks", s.handleCreateTask)
	s.mux.HandleFunc("POST /api/tasks/reorder", s.handleReorderTasks)
	s.mux.HandleFunc("GET /api/tasks/{id}", s.handleGetTask)
	s.mux.HandleFunc("PATCH /api/tasks/{id}", s.handlePatchTask)
	s.mux.HandleFunc("DELETE /api/tasks/{id}", s.handleDeleteTask)
	s.mux.HandleFunc("POST /api/tasks/{id}/followup", s.handleFollowup)

	s.mux.HandleFunc("GET /api/queue/status", s.handleQueueStatus)
	s.mux.HandleFunc("POST /api/queue/toggle", s.handleQueueToggle)
	s.mux.HandleFunc("POST /api/queue/abort", s.handleQueueAbort)

	s.mux.HandleFunc("GET /api/runs/{runId}", s.handleGetRun)
	s.mux.HandleFunc("GET /api/runs/{runId}/stream", s.handleRunStream)

	s.mux.HandleFunc("/", s.handleStatic)
}

// Handler returns the root HTTP handler with basic recovery and headers.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("http panic on %s %s: %v", r.Method, r.URL.Path, rec)
				writeError(w, http.StatusInternalServerError, "internal server error")
			}
		}()
		s.mux.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"version": config.Version,
	})
}

func (s *Server) handleAgents(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"agents": []model.Agent{config.DefaultAgent()},
	})
}

type settingsResponse struct {
	model.Settings
	RepoPath string `json:"repo_path"`
	GitRepo  bool   `json:"git_repo"`
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := s.store.GetSettings(r.Context())
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, settingsResponse{
		Settings: settings,
		RepoPath: s.repoPath,
		GitRepo:  s.repo.IsRepo(r.Context()),
	})
}

type updateSettingsRequest struct {
	GitPullBeforeRun *bool `json:"git_pull_before_run"`
	PauseOnFailure   *bool `json:"pause_on_failure"`
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var req updateSettingsRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	settings, err := s.scheduler.UpdateSettings(r.Context(), req.GitPullBeforeRun, req.PauseOnFailure)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, settingsResponse{
		Settings: settings,
		RepoPath: s.repoPath,
		GitRepo:  s.repo.IsRepo(r.Context()),
	})
}

func (s *Server) handleListTasks(w http.ResponseWriter, r *http.Request) {
	tasks, err := s.store.ListTasks(r.Context())
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks})
}

type createTaskRequest struct {
	Title       string           `json:"title"`
	Description string           `json:"description"`
	Status      model.TaskStatus `json:"status"`
	Enqueue     bool             `json:"enqueue"`
	AgentID     string           `json:"agent_id"`
}

func (s *Server) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	var req createTaskRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateAgentID(req.AgentID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	status := req.Status
	if status == "" {
		if req.Enqueue {
			status = model.TaskQueued
		} else {
			status = model.TaskBacklog
		}
	}
	task, err := s.store.CreateTask(r.Context(), req.Title, req.Description, status)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if task.Status == model.TaskQueued {
		s.scheduler.Wake()
	}
	writeJSON(w, http.StatusCreated, task)
}

func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request) {
	detail, err := s.store.GetTaskDetail(r.Context(), r.PathValue("id"))
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

type patchTaskRequest struct {
	Title       *string           `json:"title"`
	Description *string           `json:"description"`
	Status      *model.TaskStatus `json:"status"`
	AgentID     *string           `json:"agent_id"`
}

func (s *Server) handlePatchTask(w http.ResponseWriter, r *http.Request) {
	var req patchTaskRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.AgentID != nil {
		if err := validateAgentID(*req.AgentID); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	task, err := s.store.UpdateTask(r.Context(), r.PathValue("id"), req.Title, req.Description, req.Status)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if task.Status == model.TaskQueued {
		s.scheduler.Wake()
	}
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) handleDeleteTask(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteTask(r.Context(), r.PathValue("id")); err != nil {
		writeAPIError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type reorderRequest struct {
	IDs     []string `json:"ids"`
	TaskIDs []string `json:"task_ids"`
}

func (s *Server) handleReorderTasks(w http.ResponseWriter, r *http.Request) {
	var req reorderRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ids := req.IDs
	if ids == nil {
		ids = req.TaskIDs
	}
	tasks, err := s.store.ReorderQueued(r.Context(), ids)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	s.scheduler.Wake()
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks})
}

type followupRequest struct {
	Content string `json:"content"`
	Pin     bool   `json:"pin"`
}

func (s *Server) handleFollowup(w http.ResponseWriter, r *http.Request) {
	var req followupRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	task, message, err := s.store.AddFollowup(r.Context(), r.PathValue("id"), req.Content, req.Pin)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	s.scheduler.Wake()
	writeJSON(w, http.StatusCreated, map[string]any{
		"task":    task,
		"message": message,
	})
}

func (s *Server) handleQueueStatus(w http.ResponseWriter, r *http.Request) {
	status, err := s.scheduler.Status(r.Context())
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

type toggleQueueRequest struct {
	Running *bool   `json:"running"`
	Status  *string `json:"status"`
}

func (s *Server) handleQueueToggle(w http.ResponseWriter, r *http.Request) {
	var req toggleQueueRequest
	if err := decodeJSONAllowEmpty(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Running != nil {
		if err := s.scheduler.SetRunning(r.Context(), *req.Running); err != nil {
			writeAPIError(w, err)
			return
		}
	} else if req.Status != nil {
		switch strings.ToUpper(strings.TrimSpace(*req.Status)) {
		case "RUNNING":
			if err := s.scheduler.SetRunning(r.Context(), true); err != nil {
				writeAPIError(w, err)
				return
			}
		case "PAUSED":
			if err := s.scheduler.SetRunning(r.Context(), false); err != nil {
				writeAPIError(w, err)
				return
			}
		default:
			writeError(w, http.StatusBadRequest, "status must be RUNNING or PAUSED")
			return
		}
	} else {
		if _, err := s.scheduler.Toggle(r.Context()); err != nil {
			writeAPIError(w, err)
			return
		}
	}
	status, err := s.scheduler.Status(r.Context())
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleQueueAbort(w http.ResponseWriter, r *http.Request) {
	taskID, runID, ok := s.scheduler.Abort()
	if !ok {
		writeError(w, http.StatusConflict, "no task is currently running")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"aborted": true,
		"task_id": taskID,
		"run_id":  runID,
	})
}

func (s *Server) handleGetRun(w http.ResponseWriter, r *http.Request) {
	runID, err := parseRunID(r.PathValue("runId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	detail, err := s.store.GetRun(r.Context(), runID)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func parseRunID(raw string) (int64, error) {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("%w: invalid run id", db.ErrInvalidInput)
	}
	return id, nil
}

func (s *Server) handleRunStream(w http.ResponseWriter, r *http.Request) {
	runID, err := parseRunID(r.PathValue("runId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	detail, err := s.store.GetRun(r.Context(), runID)
	if err != nil {
		writeAPIError(w, err)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming is not supported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	if sub, ok := s.broker.Subscribe(runID); ok {
		s.streamSubscription(w, flusher, r, sub)
		return
	}
	if detail.Status != model.RunRunning {
		s.writeRunReplay(w, flusher, detail)
		return
	}

	// The run row may be visible milliseconds before the worker registers its
	// live broker stream, or the broker state may have aged out. Poll briefly
	// and fall back to the persisted log when the run finishes.
	poll := time.NewTicker(100 * time.Millisecond)
	heartbeat := time.NewTicker(15 * time.Second)
	defer poll.Stop()
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			if _, err := io.WriteString(w, ": keep-alive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case <-poll.C:
			if sub, ok := s.broker.Subscribe(runID); ok {
				s.streamSubscription(w, flusher, r, sub)
				return
			}
			current, err := s.store.GetRun(r.Context(), runID)
			if err != nil {
				return
			}
			if current.Status != model.RunRunning {
				s.writeRunReplay(w, flusher, current)
				return
			}
		}
	}
}

func (s *Server) streamSubscription(w http.ResponseWriter, flusher http.Flusher, r *http.Request, sub *runner.Subscription) {
	defer sub.Close()

	send := func(ev runner.Event) bool {
		name := ev.Type
		if name == "" {
			name = "log"
		}
		if err := writeSSE(w, name, ev); err != nil {
			return false
		}
		flusher.Flush()
		return ev.Type != "end"
	}

	for _, ev := range sub.Snapshot {
		if !send(ev) {
			return
		}
	}
	if sub.Done {
		return
	}

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev, open := <-sub.Events:
			if !open {
				return
			}
			if !send(ev) {
				return
			}
		case <-heartbeat.C:
			if _, err := io.WriteString(w, ": keep-alive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func (s *Server) writeRunReplay(w http.ResponseWriter, flusher http.Flusher, detail *model.RunDetail) {
	for _, chunk := range chunkString(detail.RawLog, 16*1024) {
		if err := writeSSE(w, "log", runner.Event{Type: "log", Stream: "combined", Data: chunk}); err != nil {
			return
		}
		flusher.Flush()
	}
	_ = writeSSE(w, "end", runner.Event{
		Type:     "end",
		RunID:    detail.ID,
		Status:   string(detail.Status),
		ExitCode: detail.ExitCode,
	})
	flusher.Flush()
}

func writeSSE(w io.Writer, eventName string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", eventName, data)
	return err
}

func chunkString(s string, max int) []string {
	if s == "" {
		return nil
	}
	chunks := make([]string, 0, (len(s)/max)+1)
	for len(s) > 0 {
		if len(s) <= max {
			chunks = append(chunks, s)
			break
		}
		cut := max
		for cut > 0 && cut < len(s) && s[cut]&0xC0 == 0x80 {
			cut--
		}
		if cut == 0 {
			cut = max
		}
		chunks = append(chunks, s[:cut])
		s = s[cut:]
	}
	return chunks
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "endpoint not found")
		return
	}
	if s.webFS == nil {
		writeError(w, http.StatusNotFound, "web interface is not embedded in this build")
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	cleaned := path.Clean("/" + r.URL.Path)
	name := strings.TrimPrefix(cleaned, "/")
	if name == "" {
		name = "index.html"
	}
	if strings.Contains(name, "..") {
		writeError(w, http.StatusNotFound, "not found")
		return
	}

	if info, err := fs.Stat(s.webFS, name); err == nil && !info.IsDir() {
		if strings.HasPrefix(name, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		data, err := fs.ReadFile(s.webFS, name)
		if err != nil {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		http.ServeContent(w, r, path.Base(name), info.ModTime(), bytes.NewReader(data))
		return
	}
	if path.Ext(name) != "" && name != "index.html" {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	index, err := fs.ReadFile(s.webFS, "index.html")
	if err != nil {
		writeError(w, http.StatusNotFound, "web interface not found")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = w.Write(index)
}

func validateAgentID(agentID string) error {
	if agentID == "" || agentID == config.AgentID {
		return nil
	}
	return fmt.Errorf("%w: unsupported agent %q; only %q is available", db.ErrInvalidInput, agentID, config.AgentID)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	err := decodeJSONInner(w, r, dst)
	if errors.Is(err, io.EOF) {
		return errors.New("request body is required")
	}
	return err
}

func decodeJSONAllowEmpty(w http.ResponseWriter, r *http.Request, dst any) error {
	err := decodeJSONInner(w, r, dst)
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

func decodeJSONInner(w http.ResponseWriter, r *http.Request, dst any) error {
	if r.Body == nil {
		return io.EOF
	}
	body := http.MaxBytesReader(w, r.Body, maxRequestBody)
	dec := json.NewDecoder(body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return fmt.Errorf("request body is too large")
		}
		if errors.Is(err, io.EOF) {
			return io.EOF
		}
		return fmt.Errorf("invalid JSON body: %v", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return fmt.Errorf("invalid JSON body: unexpected trailing data")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeAPIError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, db.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, db.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, db.ErrTaskRunning):
		writeError(w, http.StatusConflict, err.Error())
	default:
		log.Printf("api error: %v", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}

// Serve starts an HTTP server on addr and blocks until it exits or ctx is
// canceled.
func Serve(ctx context.Context, addr string, handler http.Handler) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		BaseContext: func(_ net.Listener) context.Context {
			return ctx
		},
	}
	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.ListenAndServe()
	}()
	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
		err := <-errCh
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
