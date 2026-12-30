package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/devtakeoff/devtakeoff/internal/domain"
	"github.com/devtakeoff/devtakeoff/internal/process"
	"github.com/devtakeoff/devtakeoff/internal/service"
)

// handlerFunc returns a value to encode (status) or an error.
type handlerFunc func(r *http.Request) (int, any, error)

func (a *api) handle(fn handlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		status, v, err := fn(r)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		if status == http.StatusNoContent {
			w.WriteHeader(status)
			return
		}
		writeJSON(w, status, v)
	}
}

func ok(v any, err error) (int, any, error)      { return http.StatusOK, v, err }
func created(v any, err error) (int, any, error) { return http.StatusCreated, v, err }
func noContent(err error) (int, any, error)      { return http.StatusNoContent, nil, err }

// ids extracts the listed path ids.
func ids(r *http.Request, names ...string) ([]int64, error) {
	out := make([]int64, len(names))
	for i, n := range names {
		id, err := pathID(r, n)
		if err != nil {
			return nil, err
		}
		out[i] = id
	}
	return out, nil
}

func (a *api) routes(mux *http.ServeMux) {
	s := a.svcFor
	h := func(pattern string, fn handlerFunc) { mux.HandleFunc(pattern, a.handle(fn)) }
	// upload is h for routes that receive a whole project folder.
	upload := func(pattern string, fn handlerFunc) {
		next := a.handle(fn)
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(uploadReadTimeout))
			next(w, r)
		})
	}

	h("GET /api/info", func(r *http.Request) (int, any, error) { return ok(s(r).InfoFor(requestBaseURL(r)), nil) })
	h("GET /api/fs/browse", func(r *http.Request) (int, any, error) {
		return ok(s(r).Browse(r.Context(), r.URL.Query().Get("path")))
	})
	// Opens the OS folder chooser on the machine running DevTakeoff, so it is
	// only offered to same-machine clients (the dialog appears on that desktop).
	h("POST /api/fs/pick-folder", func(r *http.Request) (int, any, error) {
		if !isLocalClient(r) {
			return 0, nil, domain.NewError(domain.ErrForbidden, "PICKER_UNAVAILABLE",
				"The folder chooser only works when DevTakeoff runs on this computer",
				"Type the folder path instead, or pick it from the list below.")
		}
		var in struct {
			Path string `json:"path"`
		}
		_ = decode(r, &in) // the start path is optional
		return ok(s(r).PickFolder(r.Context(), in.Path))
	})

	// Projects.
	h("GET /api/projects", func(r *http.Request) (int, any, error) { return ok(s(r).ListProjects(r.Context())) })
	h("POST /api/projects", func(r *http.Request) (int, any, error) {
		var in service.ImportInput
		if err := decode(r, &in); err != nil {
			return 0, nil, err
		}
		return created(s(r).ImportProject(r.Context(), in))
	})
	// Team mode: add a project by cloning a git repository, and refresh it later.
	h("POST /api/projects/clone", func(r *http.Request) (int, any, error) {
		var in service.CloneInput
		if err := decode(r, &in); err != nil {
			return 0, nil, err
		}
		return created(s(r).CloneProject(r.Context(), in))
	})
	// Team mode: add or refresh a project from a folder on the person's own computer.
	upload("POST /api/projects/upload", func(r *http.Request) (int, any, error) {
		var in service.UploadInput
		if err := decodeMax(r, &in, maxUploadBodyBytes); err != nil {
			return 0, nil, err
		}
		return created(s(r).UploadProject(r.Context(), in))
	})
	upload("POST /api/projects/{id}/rescan", func(r *http.Request) (int, any, error) {
		id, err := pathID(r, "id")
		if err != nil {
			return 0, nil, err
		}
		var in service.UploadInput
		if err := decodeMax(r, &in, maxUploadBodyBytes); err != nil {
			return 0, nil, err
		}
		return ok(s(r).RescanProject(r.Context(), id, in))
	})
	h("POST /api/projects/{id}/sync", func(r *http.Request) (int, any, error) {
		id, err := pathID(r, "id")
		if err != nil {
			return 0, nil, err
		}
		var in service.SyncInput
		if err := decode(r, &in); err != nil {
			return 0, nil, err
		}
		return ok(s(r).SyncProject(r.Context(), id, in))
	})
	h("GET /api/projects/{id}", func(r *http.Request) (int, any, error) {
		id, err := pathID(r, "id")
		if err != nil {
			return 0, nil, err
		}
		return ok(s(r).ProjectDetail(r.Context(), id))
	})
	h("DELETE /api/projects/{id}", func(r *http.Request) (int, any, error) {
		id, err := pathID(r, "id")
		if err != nil {
			return 0, nil, err
		}
		return noContent(s(r).DeleteProject(r.Context(), id))
	})
	h("POST /api/projects/{id}/analyze", func(r *http.Request) (int, any, error) {
		id, err := pathID(r, "id")
		if err != nil {
			return 0, nil, err
		}
		return ok(s(r).Analyze(r.Context(), id))
	})

	// Variables.
	h("GET /api/projects/{id}/variables", func(r *http.Request) (int, any, error) {
		id, err := pathID(r, "id")
		if err != nil {
			return 0, nil, err
		}
		return ok(s(r).ListVariables(r.Context(), id, r.URL.Query().Get("status"), r.URL.Query().Get("q")))
	})
	h("GET /api/projects/{id}/variables/matrix", func(r *http.Request) (int, any, error) {
		id, err := pathID(r, "id")
		if err != nil {
			return 0, nil, err
		}
		return ok(s(r).Matrix(r.Context(), id))
	})
	h("PATCH /api/projects/{id}/variables/{name}", func(r *http.Request) (int, any, error) {
		id, err := pathID(r, "id")
		if err != nil {
			return 0, nil, err
		}
		var in service.PatchVariableInput
		if err := decode(r, &in); err != nil {
			return 0, nil, err
		}
		return ok(s(r).PatchVariable(r.Context(), id, r.PathValue("name"), in))
	})

	// Environments (profiles).
	h("GET /api/projects/{id}/profiles", func(r *http.Request) (int, any, error) {
		id, err := pathID(r, "id")
		if err != nil {
			return 0, nil, err
		}
		return ok(s(r).ListProfiles(r.Context(), id))
	})
	h("POST /api/projects/{id}/profiles", func(r *http.Request) (int, any, error) {
		id, err := pathID(r, "id")
		if err != nil {
			return 0, nil, err
		}
		var in service.ProfileInput
		if err := decode(r, &in); err != nil {
			return 0, nil, err
		}
		return created(s(r).CreateProfile(r.Context(), id, in))
	})
	h("GET /api/projects/{id}/profiles/diff", func(r *http.Request) (int, any, error) {
		id, err := pathID(r, "id")
		if err != nil {
			return 0, nil, err
		}
		left, err := queryID(r, "left")
		if err != nil {
			return 0, nil, err
		}
		right, err := queryID(r, "right")
		if err != nil {
			return 0, nil, err
		}
		if left == nil || right == nil {
			return 0, nil, domain.Invalid("left and right environment ids are required", "")
		}
		return ok(s(r).DiffProfiles(r.Context(), id, *left, *right))
	})
	h("GET /api/projects/{id}/profiles/suggestions", func(r *http.Request) (int, any, error) {
		id, err := pathID(r, "id")
		if err != nil {
			return 0, nil, err
		}
		return ok(s(r).Suggestions(r.Context(), id))
	})
	h("PUT /api/projects/{id}/profiles/{pid}", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "pid")
		if err != nil {
			return 0, nil, err
		}
		var in service.ProfileInput
		if err := decode(r, &in); err != nil {
			return 0, nil, err
		}
		return ok(s(r).UpdateProfile(r.Context(), x[0], x[1], in))
	})
	h("DELETE /api/projects/{id}/profiles/{pid}", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "pid")
		if err != nil {
			return 0, nil, err
		}
		return noContent(s(r).DeleteProfile(r.Context(), x[0], x[1]))
	})
	h("POST /api/projects/{id}/profiles/{pid}/activate", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "pid")
		if err != nil {
			return 0, nil, err
		}
		return ok(s(r).ActivateProfile(r.Context(), x[0], x[1]))
	})
	h("GET /api/projects/{id}/profiles/{pid}/variables", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "pid")
		if err != nil {
			return 0, nil, err
		}
		return ok(s(r).ListProfileVars(r.Context(), x[0], x[1]))
	})
	h("PUT /api/projects/{id}/profiles/{pid}/variables/{name}", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "pid")
		if err != nil {
			return 0, nil, err
		}
		var in service.PutVarInput
		if err := decode(r, &in); err != nil {
			return 0, nil, err
		}
		return ok(s(r).PutProfileVar(r.Context(), x[0], x[1], r.PathValue("name"), in))
	})
	h("DELETE /api/projects/{id}/profiles/{pid}/variables/{name}", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "pid")
		if err != nil {
			return 0, nil, err
		}
		return noContent(s(r).DeleteProfileVar(r.Context(), x[0], x[1], r.PathValue("name")))
	})
	h("GET /api/projects/{id}/profiles/{pid}/variables/{name}/reveal", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "pid")
		if err != nil {
			return 0, nil, err
		}
		v, err := s(r).RevealProfileVar(r.Context(), x[0], x[1], r.PathValue("name"))
		return ok(map[string]string{"value": v}, err)
	})
	h("POST /api/projects/{id}/profiles/{pid}/import", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "pid")
		if err != nil {
			return 0, nil, err
		}
		var in service.ImportVarsInput
		if err := decode(r, &in); err != nil {
			return 0, nil, err
		}
		return ok(s(r).ImportVariables(r.Context(), x[0], x[1], in))
	})
	h("POST /api/projects/{id}/profiles/{pid}/export", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "pid")
		if err != nil {
			return 0, nil, err
		}
		var in service.ExportInput
		if err := decode(r, &in); err != nil {
			return 0, nil, err
		}
		p, err := s(r).ExportProfile(r.Context(), x[0], x[1], in)
		return ok(map[string]string{"path": p}, err)
	})
	h("GET /api/projects/{id}/profiles/{pid}/resolved", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "pid")
		if err != nil {
			return 0, nil, err
		}
		return ok(s(r).ResolvedVariables(r.Context(), x[0], x[1], r.URL.Query().Get("q")))
	})
	h("GET /api/projects/{id}/profiles/{pid}/resolved/{name}/reveal", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "pid")
		if err != nil {
			return 0, nil, err
		}
		v, err := s(r).RevealResolved(r.Context(), x[0], x[1], r.PathValue("name"))
		return ok(map[string]string{"value": v}, err)
	})
	h("PUT /api/projects/{id}/profiles/{pid}/linked-files", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "pid")
		if err != nil {
			return 0, nil, err
		}
		var in struct {
			Files []string `json:"files"`
		}
		if err := decode(r, &in); err != nil {
			return 0, nil, err
		}
		return ok(s(r).SetLinkedFiles(r.Context(), x[0], x[1], in.Files))
	})
	h("GET /api/projects/{id}/profiles/{pid}/linked-files/candidates", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "pid")
		if err != nil {
			return 0, nil, err
		}
		return ok(s(r).LinkCandidates(r.Context(), x[0], x[1]))
	})
	h("GET /api/projects/{id}/profiles/{pid}/effective-config", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "pid")
		if err != nil {
			return 0, nil, err
		}
		return ok(s(r).EffectiveConfig(r.Context(), x[0], x[1]))
	})
	h("GET /api/projects/{id}/profiles/{pid}/services/{sid}/override", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "pid", "sid")
		if err != nil {
			return 0, nil, err
		}
		return ok(s(r).GetServiceOverride(r.Context(), x[0], x[1], x[2]))
	})
	h("PUT /api/projects/{id}/profiles/{pid}/services/{sid}/override", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "pid", "sid")
		if err != nil {
			return 0, nil, err
		}
		var in service.ServiceOverrideInput
		if err := decode(r, &in); err != nil {
			return 0, nil, err
		}
		return ok(s(r).PutServiceOverride(r.Context(), x[0], x[1], x[2], in))
	})
	h("DELETE /api/projects/{id}/profiles/{pid}/services/{sid}/override", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "pid", "sid")
		if err != nil {
			return 0, nil, err
		}
		return noContent(s(r).DeleteServiceOverride(r.Context(), x[0], x[1], x[2]))
	})
	h("GET /api/projects/{id}/profiles/{pid}/dependencies/{did}/override", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "pid", "did")
		if err != nil {
			return 0, nil, err
		}
		return ok(s(r).GetDependencyOverride(r.Context(), x[0], x[1], x[2]))
	})
	h("PUT /api/projects/{id}/profiles/{pid}/dependencies/{did}/override", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "pid", "did")
		if err != nil {
			return 0, nil, err
		}
		var in service.DependencyOverrideInput
		if err := decode(r, &in); err != nil {
			return 0, nil, err
		}
		return ok(s(r).PutDependencyOverride(r.Context(), x[0], x[1], x[2], in))
	})
	h("DELETE /api/projects/{id}/profiles/{pid}/dependencies/{did}/override", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "pid", "did")
		if err != nil {
			return 0, nil, err
		}
		return noContent(s(r).DeleteDependencyOverride(r.Context(), x[0], x[1], x[2]))
	})

	// Validation.
	h("GET /api/projects/{id}/validation", func(r *http.Request) (int, any, error) {
		id, err := pathID(r, "id")
		if err != nil {
			return 0, nil, err
		}
		pid, err := queryID(r, "profileId")
		if err != nil {
			return 0, nil, err
		}
		return ok(s(r).Validate(r.Context(), id, pid))
	})

	// Services.
	h("GET /api/projects/{id}/services", func(r *http.Request) (int, any, error) {
		id, err := pathID(r, "id")
		if err != nil {
			return 0, nil, err
		}
		pid, err := queryID(r, "profileId")
		if err != nil {
			return 0, nil, err
		}
		return ok(s(r).ListServices(r.Context(), id, pid))
	})
	h("POST /api/projects/{id}/services", func(r *http.Request) (int, any, error) {
		id, err := pathID(r, "id")
		if err != nil {
			return 0, nil, err
		}
		var in service.ServiceInput
		if err := decode(r, &in); err != nil {
			return 0, nil, err
		}
		return created(s(r).CreateService(r.Context(), id, in))
	})
	h("GET /api/projects/{id}/services/plan", func(r *http.Request) (int, any, error) {
		id, err := pathID(r, "id")
		if err != nil {
			return 0, nil, err
		}
		sel, err := idList(r, "serviceIds")
		if err != nil {
			return 0, nil, err
		}
		pid, err := queryID(r, "profileId")
		if err != nil {
			return 0, nil, err
		}
		return ok(s(r).Plan(r.Context(), id, sel, pid))
	})
	h("POST /api/projects/{id}/services/start-all", func(r *http.Request) (int, any, error) {
		id, err := pathID(r, "id")
		if err != nil {
			return 0, nil, err
		}
		var in service.StartInput
		if err := decode(r, &in); err != nil {
			return 0, nil, err
		}
		return ok(s(r).StartAll(r.Context(), id, in))
	})
	h("POST /api/projects/{id}/services/stop-all", func(r *http.Request) (int, any, error) {
		id, err := pathID(r, "id")
		if err != nil {
			return 0, nil, err
		}
		return ok(s(r).StopAll(r.Context(), id))
	})
	h("PUT /api/projects/{id}/services/{sid}", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "sid")
		if err != nil {
			return 0, nil, err
		}
		var in service.ServiceInput
		if err := decode(r, &in); err != nil {
			return 0, nil, err
		}
		return ok(s(r).UpdateService(r.Context(), x[0], x[1], in))
	})
	h("DELETE /api/projects/{id}/services/{sid}", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "sid")
		if err != nil {
			return 0, nil, err
		}
		return noContent(s(r).DeleteService(r.Context(), x[0], x[1]))
	})
	h("POST /api/projects/{id}/services/{sid}/approve", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "sid")
		if err != nil {
			return 0, nil, err
		}
		var in struct {
			Approved     bool   `json:"approved"`
			ProfileID    *int64 `json:"profileId"`
			ExpectedHash string `json:"expectedHash"`
		}
		if err := decode(r, &in); err != nil {
			return 0, nil, err
		}
		return ok(s(r).ApproveService(r.Context(), x[0], x[1], in.Approved, in.ProfileID, in.ExpectedHash))
	})
	h("POST /api/projects/{id}/services/{sid}/start", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "sid")
		if err != nil {
			return 0, nil, err
		}
		var in service.StartInput
		if err := decode(r, &in); err != nil {
			return 0, nil, err
		}
		return ok(s(r).StartService(r.Context(), x[0], x[1], in))
	})
	h("POST /api/projects/{id}/services/{sid}/stop", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "sid")
		if err != nil {
			return 0, nil, err
		}
		return ok(s(r).StopService(r.Context(), x[0], x[1]))
	})
	h("POST /api/projects/{id}/services/{sid}/restart", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "sid")
		if err != nil {
			return 0, nil, err
		}
		var in service.StartInput
		if err := decode(r, &in); err != nil {
			return 0, nil, err
		}
		return ok(s(r).RestartService(r.Context(), x[0], x[1], in))
	})

	// Dependencies.
	h("GET /api/projects/{id}/dependencies", func(r *http.Request) (int, any, error) {
		id, err := pathID(r, "id")
		if err != nil {
			return 0, nil, err
		}
		return ok(s(r).ListDependencies(r.Context(), id))
	})
	h("POST /api/projects/{id}/dependencies", func(r *http.Request) (int, any, error) {
		id, err := pathID(r, "id")
		if err != nil {
			return 0, nil, err
		}
		var in service.DependencyInput
		if err := decode(r, &in); err != nil {
			return 0, nil, err
		}
		return created(s(r).CreateDependency(r.Context(), id, in))
	})
	h("PUT /api/projects/{id}/dependencies/{did}", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "did")
		if err != nil {
			return 0, nil, err
		}
		var in service.DependencyInput
		if err := decode(r, &in); err != nil {
			return 0, nil, err
		}
		return ok(s(r).UpdateDependency(r.Context(), x[0], x[1], in))
	})
	h("DELETE /api/projects/{id}/dependencies/{did}", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "did")
		if err != nil {
			return 0, nil, err
		}
		return noContent(s(r).DeleteDependency(r.Context(), x[0], x[1]))
	})
	h("POST /api/projects/{id}/dependencies/{did}/check", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "did")
		if err != nil {
			return 0, nil, err
		}
		return ok(s(r).CheckDependency(r.Context(), x[0], x[1]))
	})
	h("POST /api/projects/{id}/dependencies/{did}/approve", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "did")
		if err != nil {
			return 0, nil, err
		}
		var in struct {
			Approved     bool   `json:"approved"`
			ProfileID    *int64 `json:"profileId"`
			ExpectedHash string `json:"expectedHash"`
		}
		if err := decode(r, &in); err != nil {
			return 0, nil, err
		}
		return ok(s(r).ApproveDependency(r.Context(), x[0], x[1], in.Approved, in.ProfileID, in.ExpectedHash))
	})
	h("POST /api/projects/{id}/dependencies/{did}/start", func(r *http.Request) (int, any, error) {
		x, err := ids(r, "id", "did")
		if err != nil {
			return 0, nil, err
		}
		var in service.StartInput
		if err := decode(r, &in); err != nil {
			return 0, nil, err
		}
		return ok(s(r).StartDependency(r.Context(), x[0], x[1], in))
	})

	// Logs.
	h("GET /api/projects/{id}/logs", func(r *http.Request) (int, any, error) {
		id, err := pathID(r, "id")
		if err != nil {
			return 0, nil, err
		}
		if _, err := s(r).GetProject(r.Context(), id); err != nil {
			return 0, nil, err
		}
		q := r.URL.Query()
		lq := process.LogQuery{Services: stringList(r, "service"), Stream: q.Get("stream"), Q: q.Get("q")}
		if v := q.Get("limit"); v != "" {
			lq.Limit, _ = strconv.Atoi(v)
		}
		if v := q.Get("since"); v != "" {
			lq.Since, _ = strconv.ParseInt(v, 10, 64)
		}
		return ok(s(r).Logs(id, lq), nil)
	})
	h("DELETE /api/projects/{id}/logs", func(r *http.Request) (int, any, error) {
		id, err := pathID(r, "id")
		if err != nil {
			return 0, nil, err
		}
		s(r).ClearLogs(id, stringList(r, "service"))
		return noContent(nil)
	})
	mux.HandleFunc("GET /api/projects/{id}/logs/stream", a.logStream)
	mux.HandleFunc("GET /api/projects/{id}/events", a.eventStream)

	// Settings.
	h("GET /api/projects/{id}/settings", func(r *http.Request) (int, any, error) {
		id, err := pathID(r, "id")
		if err != nil {
			return 0, nil, err
		}
		return ok(s(r).GetSettings(r.Context(), id))
	})
	h("PUT /api/projects/{id}/settings", func(r *http.Request) (int, any, error) {
		id, err := pathID(r, "id")
		if err != nil {
			return 0, nil, err
		}
		var in domain.Settings
		if err := decode(r, &in); err != nil {
			return 0, nil, err
		}
		return ok(s(r).PutSettings(r.Context(), id, in))
	})
}

func (a *api) logStream(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err == nil {
		_, err = a.svcFor(r).GetProject(r.Context(), id)
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	release, ok := a.acquireStream(w, r)
	if !ok {
		return
	}
	defer release()
	services := stringList(r, "service")
	want := map[string]bool{}
	for _, sv := range services {
		want[sv] = true
	}
	ctx, cancel := a.streamContext(r)
	defer cancel()
	lines, cancelLogs := a.svcFor(r).SubscribeLogs(id, services)
	defer cancelLogs()
	events, cancelEvents := a.svcFor(r).SubscribeEvents(id)
	defer cancelEvents()
	stream, okFlush := newSSE(w)
	if !okFlush {
		writeError(w, domain.NewError(domain.ErrUnprocessable, "STREAMING_UNSUPPORTED", "streaming not supported", ""))
		return
	}
	hb := time.NewTicker(HeartbeatInterval)
	defer hb.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case l, ok := <-lines:
			if !ok || stream.event("log", l) != nil {
				return
			}
		case ev, ok := <-events:
			if !ok {
				return
			}
			if st, isStatus := ev.Data.(domain.StatusEvent); isStatus {
				if len(want) > 0 && !want[st.Service] {
					continue
				}
				if stream.event(service.EventStatus, st) != nil {
					return
				}
			}
		case <-hb.C:
			if stream.heartbeat() != nil {
				return
			}
		}
	}
}

func (a *api) eventStream(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err == nil {
		_, err = a.svcFor(r).GetProject(r.Context(), id)
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	release, ok := a.acquireStream(w, r)
	if !ok {
		return
	}
	defer release()
	ctx, cancel := a.streamContext(r)
	defer cancel()
	events, cancelEvents := a.svcFor(r).SubscribeEvents(id)
	defer cancelEvents()
	stream, okFlush := newSSE(w)
	if !okFlush {
		return
	}
	hb := time.NewTicker(HeartbeatInterval)
	defer hb.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-events:
			if !ok || stream.event(ev.Type, ev.Data) != nil {
				return
			}
		case <-hb.C:
			if stream.heartbeat() != nil {
				return
			}
		}
	}
}
