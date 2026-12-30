package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"opsseek/backend/authorization"
	"opsseek/backend/inspection"
	"opsseek/backend/pagination"
)

type stubInspectionHTTPService struct {
	inspectionService
	channelPage, channelSize int
	createCalls              int
	created                  inspection.Task
	eventFilter              inspection.EventFilter
	eventLimit               int
	eventCursor              *pagination.Position
	runFilter                inspection.RunFilter
	runCursor                *inspection.RunCursor
}

func (s *stubInspectionHTTPService) CreateTask(_ context.Context, task inspection.Task, _ string) (inspection.Task, error) {
	s.createCalls++
	s.created = task
	return task, nil
}
func (*stubInspectionHTTPService) ListTasksPage(context.Context, string, inspection.TaskFilter, int, int) (inspection.Page[inspection.Task], error) {
	return inspection.Page[inspection.Task]{Items: []inspection.Task{}, Page: 1}, nil
}
func (*stubInspectionHTTPService) StartManualRun(context.Context, string, string, time.Time) (string, error) {
	return "", nil
}
func (s *stubInspectionHTTPService) ListRunsPage(_ context.Context, _ string, filter inspection.RunFilter, _ int, cursor *inspection.RunCursor) ([]inspection.Run, bool, error) {
	s.runCursor = cursor
	s.runFilter = filter
	return []inspection.Run{{ID: "run-last", WindowStart: time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)}}, true, nil
}
func (s *stubInspectionHTTPService) ListEventsPage(_ context.Context, _ string, filter inspection.EventFilter, limit int, cursor *pagination.Position) ([]inspection.Event, bool, error) {
	s.eventFilter, s.eventLimit, s.eventCursor = filter, limit, cursor
	return []inspection.Event{}, false, nil
}
func (*stubInspectionHTTPService) Summary(context.Context, string, []string) (inspection.Summary, error) {
	return inspection.Summary{}, nil
}
func (s *stubInspectionHTTPService) ListChannelsPage(_ context.Context, _, _ string, page, size int) (inspection.Page[inspection.NotificationChannel], error) {
	s.channelPage, s.channelSize = page, size
	return inspection.Page[inspection.NotificationChannel]{Items: []inspection.NotificationChannel{}, Page: 1}, nil
}
func (*stubInspectionHTTPService) SetTaskStatus(context.Context, string, string, string) error {
	return nil
}

func TestInspectionRejectsExplicitSelectionWithoutUsePermission(t *testing.T) {
	for _, test := range []struct{ name, body string }{
		{"skill", `{"scope_id":"scope-1","name":"health","description":"检查状态","cron":"0 * * * *","skill_id":"skill-1"}`},
		{"expert", `{"scope_id":"scope-1","name":"health","description":"检查状态","cron":"0 * * * *","expert_id":"expert-1"}`},
		{"expert group", `{"scope_id":"scope-1","name":"health","description":"检查状态","cron":"0 * * * *","expert_group_id":"group-1"}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			service := &stubInspectionHTTPService{}
			handler := inspectionHandler{service: service, authorization: selectiveUseAuthorization{allowed: map[authorization.Permission]bool{}}}
			request := httptest.NewRequest(http.MethodPost, "/api/v1/inspection-tasks", strings.NewReader(test.body)).WithContext(context.WithValue(context.Background(), authenticatedUserContextKey{}, testDiagnosisHTTPUser))
			response := httptest.NewRecorder()
			handler.createTask(response, request)
			if response.Code != http.StatusForbidden || service.createCalls != 0 {
				t.Fatalf("response=%d createCalls=%d body=%s", response.Code, service.createCalls, response.Body.String())
			}
		})
	}
}

func TestInspectionSchedulePreview(t *testing.T) {
	for body, want := range map[string]int{`{"cron":"*/15 * * * *"}`: http.StatusOK, `{"cron":"0 30 9 * * *"}`: http.StatusBadRequest} {
		req := httptest.NewRequest(http.MethodPost, "/inspection-tasks/schedule-preview", strings.NewReader(body))
		res := httptest.NewRecorder()
		previewInspectionSchedule(res, req)
		if res.Code != want {
			t.Fatalf("response=%d body=%s", res.Code, res.Body.String())
		}
		if want == http.StatusOK {
			var preview struct {
				Times []time.Time `json:"times"`
			}
			if err := json.Unmarshal(res.Body.Bytes(), &preview); err != nil || len(preview.Times) != 3 || preview.Times[0].Minute()%15 != 0 {
				t.Fatalf("preview=%v err=%v", preview, err)
			}
		}
	}
}

func TestInspectionToolBudgetDefaultAndOverride(t *testing.T) {
	for body, want := range map[string]int{`{}`: 64, `{"max_tool_calls":12}`: 12, `{"max_tool_calls":0}`: 0} {
		req := httptest.NewRequest(http.MethodPost, "/inspection-tasks/debug", strings.NewReader(body))
		task, ok := (inspectionHandler{}).decodeTaskInput(httptest.NewRecorder(), req)
		if !ok || task.MaxToolCalls != want {
			t.Fatalf("%s: got %d want %d", body, task.MaxToolCalls, want)
		}
	}
}

func TestInspectionTimeoutDefaultAndOverride(t *testing.T) {
	for body, want := range map[string]time.Duration{
		`{}`:                      300 * time.Second,
		`{"timeout_seconds":120}`: 120 * time.Second,
		`{"timeout_seconds":0}`:   0,
	} {
		request := httptest.NewRequest(http.MethodPost, "/inspection-tasks/debug", strings.NewReader(body))
		task, ok := (inspectionHandler{}).decodeTaskInput(httptest.NewRecorder(), request)
		if !ok || task.Timeout() != want {
			t.Fatalf("%s: got %v, want %v", body, task.Timeout(), want)
		}
	}
}

func TestInspectionTaskPassesScopeTargets(t *testing.T) {
	service := &stubInspectionHTTPService{}
	handler := inspectionHandler{service: service}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/inspection-tasks", strings.NewReader(`{"scope_id":"scope-1","name":"health","description":"检查状态","cron":"0 * * * *","target_scope_ids":["team-1","project-1"]}`))
	request = request.WithContext(context.WithValue(request.Context(), authenticatedUserContextKey{}, testDiagnosisHTTPUser))
	response := httptest.NewRecorder()

	handler.createTask(response, request)

	if response.Code != http.StatusCreated || len(service.created.TargetScopeIDs) != 2 || service.created.TargetScopeIDs[0] != "team-1" {
		t.Fatalf("response=%d task=%#v body=%s", response.Code, service.created, response.Body.String())
	}
}

func TestInspectionEventsUseBoundedFilteredPage(t *testing.T) {
	service := &stubInspectionHTTPService{}
	handler := inspectionHandler{service: service}
	cursorToken, err := pagination.EncodeCursor(pagination.Position{CreatedAt: time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC), ID: "event-1"})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/inspection-events?scope_id=scope-1&level=warning&level=notice&q=slow&content=latency&task=orders&task_id=t1&event_id=e1&from=2026-12-16&to=2026-12-16&limit=25&cursor="+cursorToken, nil)
	response := httptest.NewRecorder()

	handler.listEvents(response, request)

	if response.Code != http.StatusOK || strings.Join(service.eventFilter.Levels, ",") != "warning,notice" || service.eventFilter.Query != "slow" || service.eventFilter.Content != "latency" || service.eventFilter.Task != "orders" || service.eventLimit != 25 || service.eventCursor == nil || service.eventCursor.ID != "event-1" {
		t.Fatalf("status=%d filter=%+v limit=%d cursor=%+v body=%s", response.Code, service.eventFilter, service.eventLimit, service.eventCursor, response.Body.String())
	}
	f := service.eventFilter
	if f.TaskID != "t1" || f.EventID != "e1" || f.From == nil || f.To == nil || f.To.Sub(*f.From) != 24*time.Hour {
		t.Fatalf("event IDs or date bounds: %+v", f)
	}
	if !strings.Contains(response.Body.String(), `"has_more":false`) || !strings.Contains(response.Body.String(), `"total":null`) || !strings.Contains(response.Body.String(), `"next":null`) {
		t.Fatalf("event page payload = %s", response.Body.String())
	}
}

func TestInspectionEventTimeRange(t *testing.T) {
	for _, q := range []string{"from=bad", "from=2026-12-17&to=2026-12-16", "recent_seconds=0", "recent_seconds=60&from=2026-12-15"} {
		w := httptest.NewRecorder()
		inspectionHandler{service: &stubInspectionHTTPService{}}.listEvents(w, httptest.NewRequest(http.MethodGet, "/?"+q, nil))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d", q, w.Code)
		}
	}
}

func TestInspectionListsUsePageEnvelopesWithoutPaginationParameters(t *testing.T) {
	service := &stubInspectionHTTPService{}
	handler := inspectionHandler{service: service}
	for _, test := range []struct {
		name string
		run  func(http.ResponseWriter, *http.Request)
		path string
	}{
		{name: "tasks", run: handler.listTasks, path: "/api/v1/inspection-tasks?scope_id=scope-1"},
		{name: "runs", run: handler.listRuns, path: "/api/v1/inspection-runs?scope_id=scope-1"},
		{name: "events", run: handler.listEvents, path: "/api/v1/inspection-events?scope_id=scope-1"},
		{name: "channels", run: handler.listChannels, path: "/api/v1/notification-channels?scope_id=scope-1"},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			test.run(response, httptest.NewRequest(http.MethodGet, test.path, nil))
			body := response.Body.String()
			var result pagination.Result[json.RawMessage]
			if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &result) != nil || result.Items == nil || ((test.name == "runs" || test.name == "events") != (result.Total == nil)) || (test.name == "events" && service.eventLimit != 50) {
				t.Fatalf("status=%d body=%s", response.Code, body)
			}
		})
	}
}

func TestNotificationChannelsDefaultToAll(t *testing.T) {
	for _, tc := range []struct {
		params             string
		status, page, size int
	}{{"", 200, 0, 0}, {"&page=2&page_size=20", 200, 2, 20}, {"&limit=10", 400, 0, 0}} {
		service := &stubInspectionHTTPService{}
		handler := inspectionHandler{service: service}
		response := httptest.NewRecorder()
		handler.listChannels(response, httptest.NewRequest(http.MethodGet, "/api/v1/notification-channels?scope_id=scope-1"+tc.params, nil))
		if response.Code != tc.status || service.channelPage != tc.page || service.channelSize != tc.size {
			t.Fatalf("params=%q status=%d page=%d size=%d", tc.params, response.Code, service.channelPage, service.channelSize)
		}
	}
}

func TestInspectionEventsRejectInvalidPagination(t *testing.T) {
	for _, target := range []string{
		"/api/v1/inspection-events?limit=0",
		"/api/v1/inspection-events?limit=201",
		"/api/v1/inspection-events?limit=10&cursor=invalid",
	} {
		service := &stubInspectionHTTPService{}
		handler := inspectionHandler{service: service}
		response := httptest.NewRecorder()
		handler.listEvents(response, httptest.NewRequest(http.MethodGet, target, nil))
		if response.Code != http.StatusBadRequest {
			t.Errorf("target=%q status=%d body=%s", target, response.Code, response.Body.String())
		}
	}
}

func TestInspectionRunsUseWindowStartCursor(t *testing.T) {
	service := &stubInspectionHTTPService{}
	handler := inspectionHandler{service: service}
	runCursor, err := pagination.EncodeCursor(inspection.RunCursor{WindowStart: time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC), ID: "run-1"})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/inspection-runs?scope_id=scope-1&limit=25&run_id=run-a&run_id=run-b&cursor="+runCursor, nil)
	response := httptest.NewRecorder()

	handler.listRuns(response, request)

	if ids := service.runFilter.IDs; len(ids) != 2 || ids[0] != "run-a" || ids[1] != "run-b" {
		t.Fatalf("run filters: %v", ids)
	}
	if response.Code != http.StatusOK || service.runCursor == nil || service.runCursor.ID != "run-1" || !service.runCursor.WindowStart.Equal(time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("status=%d cursor=%+v body=%s", response.Code, service.runCursor, response.Body.String())
	}
	var result pagination.Result[inspection.Run]
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Next == nil {
		t.Fatalf("run page omitted the next token: %s", response.Body.String())
	}
	decoded, err := pagination.DecodeCursor[inspection.RunCursor](*result.Next)
	if err != nil || decoded.ID != "run-last" {
		t.Fatalf("next cursor=%+v err=%v", decoded, err)
	}
}

func (s *stubInspectionHTTPService) UpdateTask(_ context.Context, id string, p inspection.TaskPatch, _ string) (inspection.Task, error) {
	task := inspection.Task{ID: id, ScopeID: p.ScopeID, Name: *p.Name}
	s.created = task
	return task, nil
}

func TestInspectionUpdateReturnsOK(t *testing.T) {
	service := &stubInspectionHTTPService{}
	handler := inspectionHandler{service: service}
	router := chi.NewRouter()
	router.Patch("/inspection-tasks/{taskID}", handler.updateTask)
	r := httptest.NewRequest(http.MethodPatch, "/inspection-tasks/task-1", strings.NewReader(`{"scope_id":"scope-1","name":"updated"}`))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), authenticatedUserContextKey{}, testDiagnosisHTTPUser)))
	if w.Code != http.StatusOK || service.created.ID != "task-1" || service.createCalls != 0 {
		t.Fatalf("status=%d task=%+v creates=%d", w.Code, service.created, service.createCalls)
	}
}

func TestInspectionRejectsWritableVersionIDs(t *testing.T) {
	h := inspectionHandler{}
	for _, field := range []string{"expert_version_id", "expert_group_version_id", "skill_version_id"} {
		for _, handle := range []http.HandlerFunc{h.createTask, h.updateTask, h.debugTask} {
			request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("{\""+field+"\":\"override\"}"))
			response := httptest.NewRecorder()
			handle(response, request)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("%s: %d", field, response.Code)
			}
		}
	}
}
