package http

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
	"github.com/oralecarlangelo/touchgrass/internal/service"
	"github.com/oralecarlangelo/touchgrass/internal/store"
	"github.com/oralecarlangelo/touchgrass/internal/testfixture"
)

const sampleID = testfixture.GenericGranted

type developerFixture struct {
	scopedFixture
	token string
	id    string
	path  string
}

func (f developerFixture) inventory(t *testing.T, revision string, present bool, at int64) {
	t.Helper()

	m := service.Manifest{Environment: "test", Owner: "local", Revision: revision, ObservedAt: at, Events: []string{"request.done"}, Routes: []string{"/tasks/:id"}, ErrorCodes: []string{"TASK_FAILED"}, Entries: map[string]service.Requirement{
		"FEATURE_PREVIEW": {Classification: "internal", Phase: "runtime", Present: &present},
	}}

	data, err := json.Marshal(map[string]service.Manifest{sampleID: m, testfixture.GenericOther: m})
	if err != nil {
		t.Fatal(err)
	}

	if err = os.WriteFile(f.path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func newDeveloperFixture(t *testing.T) developerFixture {
	t.Helper()
	f := developerFixture{scopedFixture: newScopedFixture(t), path: filepath.Join(t.TempDir(), "manifest")}
	f.inventory(t, "r1", false, time.Now().Unix())
	f.server.developer = service.NewDeveloper(f.db, f.path)

	issued, err := f.server.developer.Manage(t.Context(), defaultLoginUsername, "create", "", service.Management{Label: "test", Subject: testDevUsername, Environment: "test", Services: []string{sampleID}, Metadata: true, Logs: true, Propose: true})
	if err != nil {
		t.Fatal(err)
	}

	data, err := json.Marshal(issued)
	if err != nil {
		t.Fatal(err)
	}

	var res struct {
		Token string
		Grant store.Grant
	}
	if err = json.Unmarshal(data, &res); err != nil {
		t.Fatal(err)
	}

	f.token, f.id = res.Token, res.Grant.ID

	return f
}

func (f developerFixture) request(t *testing.T, name, body string, want int) string {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/tools/"+name, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+f.token)

	w := httptest.NewRecorder()
	f.server.tool(w, r)

	if w.Code != want {
		t.Fatalf("%s returned %d, want %d", name, w.Code, want)
	}

	return w.Body.String()
}

func TestDeveloperProjection(t *testing.T) {
	t.Parallel()
	f := newDeveloperFixture(t)
	line := model.SDKLog{ServiceID: sampleID, Ts: time.Now(), Level: "error", Severity: 17, Message: "do not return sensitive text", TraceID: "trace-a"}

	const textType = "string"

	line.Attributes = map[string]model.SDKLogAttribute{"route": {Value: "/tasks/sensitive", Type: textType}, "errorCode": {Value: "sensitive", Type: textType}}
	second := line
	second.Attributes = map[string]model.SDKLogAttribute{"route": {Value: "/tasks/:id", Type: textType}, "errorCode": {Value: "TASK_FAILED", Type: textType}}

	second.Message = "request.done"
	if _, err := store.NewSDKLogStore(f.db).InsertBatch(t.Context(), []model.SDKLog{line, second}); err != nil {
		t.Fatal(err)
	}

	const args = `{"service":"billing-worker","limit":1,"trace_id":"trace-a"}`

	out := f.request(t, "search_logs", args, 200)

	var page struct {
		Cursor string
		Rows   []store.Signal
	}
	if err := json.Unmarshal([]byte(out), &page); err != nil || page.Cursor == "" || len(page.Rows) != 1 || page.Rows[0].Event != "request.done" || page.Rows[0].Route != "/tasks/:id" || page.Rows[0].ErrorCode != "TASK_FAILED" {
		t.Fatal(out)
	}

	next := strings.TrimSuffix(args, "}") + `,"cursor":"` + page.Cursor + `"}`

	result := f.request(t, "search_logs", next, 200)
	if strings.Contains(result, "sensitive") || !strings.Contains(result, "other") {
		t.Fatal("invalid projection")
	}

	f.request(t, "search_logs", strings.Replace(next, "trace-a", "trace-b", 1), 403)
	f.request(t, "summarize_logs", args, 200)
	f.request(t, "get_trace", `{"services":["billing-worker","docs-site"],"trace_id":"trace-a"}`, 403)
	f.request(t, "search_logs", `{"service":"docs-site"}`, 403)
	f.request(t, "search_logs", `{"service":"billing-worker","source":"containers"}`, 403)
	f.request(t, "search_logs", `{"service":"billing-worker","limit":201}`, 403)
	f.request(t, "get_env_status", `{"service":"billing-worker","name":"FEATURE_PREVIEW","value":"bad"}`, 400)

	if _, err := f.server.developer.Manage(t.Context(), defaultLoginUsername, "revoke", f.id, service.Management{}); err != nil {
		t.Fatal(err)
	}

	f.request(t, "list_services", "{}", 403)
}

func TestDeveloperExternalReview(t *testing.T) {
	t.Parallel()
	f := newDeveloperFixture(t)

	const args = `{"service":"billing-worker","name":"FEATURE_PREVIEW","environment":"test","revision":"r1","classification":"internal","reason":"missing","operation":"create","idempotency_key":"change-1"}`

	f.inventory(t, "r1", false, 1)
	f.request(t, "propose_env_change", args, 403)
	f.inventory(t, "r1", false, time.Now().Unix())

	body := f.request(t, "propose_env_change", args, 200)
	if body != f.request(t, "propose_env_change", args, 200) {
		t.Fatal("repeated proposal changed")
	}

	var res struct{ Request store.Change }
	if err := json.Unmarshal([]byte(body), &res); err != nil {
		t.Fatal(err)
	}

	transition := func(actor, state string) error {
		_, err := f.server.developer.Manage(t.Context(), actor, "review", res.Request.ID, service.Management{Next: state, Evidence: "drill-1"})
		return err
	}
	if transition(testDevUsername, "reviewed") == nil || transition(defaultLoginUsername, "verified") == nil {
		t.Fatal("invalid review accepted")
	}

	if err := transition(defaultLoginUsername, "reviewed"); err != nil {
		t.Fatal(err)
	}

	if transition(defaultLoginUsername, "applied") == nil {
		t.Fatal("stale revision accepted")
	}

	for time.Now().Unix() <= res.Request.Created {
		time.Sleep(20 * time.Millisecond)
	}

	disposableWorker(t, false)

	appliedAt := time.Now().Unix()
	f.inventory(t, "r2", disposableWorker(t, true), appliedAt)

	for _, state := range []string{"applied", "verified", "rolled_back"} {
		if state == "rolled_back" {
			for time.Now().Unix() <= appliedAt {
				time.Sleep(20 * time.Millisecond)
			}

			f.inventory(t, "r3", disposableWorker(t, false), time.Now().Unix())
		}

		if err := transition(defaultLoginUsername, state); err != nil {
			t.Fatal(err)
		}
	}

	checkDowngrade(t, f)
}

func checkDowngrade(t *testing.T, f developerFixture) {
	t.Helper()

	users := store.NewUserStore(f.db)

	u, err := users.ByUsername(t.Context(), testDevUsername)
	if err != nil {
		t.Fatal(err)
	}

	if _, err = users.SetAccess(t.Context(), u.ID, model.UserAccess{Role: model.RoleViewer, AllServices: true}, defaultLoginUsername); err != nil {
		t.Fatal(err)
	}

	f.request(t, "list_services", "{}", 403)
}

// Run an isolated worker probe with an explicit environment, never the host environment.
func disposableWorker(t *testing.T, enabled bool) bool {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", `if [ "$FEATURE_PREVIEW" = on ]; then echo enabled; else echo baseline; fi`)

	cmd.Env = []string{"LC_ALL=C"}
	if enabled {
		cmd.Env = append(cmd.Env, "FEATURE_PREVIEW=on")
	}

	result, err := cmd.Output()
	if err != nil || string(result) != map[bool]string{true: "enabled\n", false: "baseline\n"}[enabled] {
		t.Fatal("disposable worker behavior mismatch")
	}

	return string(result) == "enabled\n"
}

func TestPrivateProfileIdentity(t *testing.T) {
	t.Parallel()
	f := newDeveloperFixture(t)
	getID := func() string {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/installation", nil)
		w := httptest.NewRecorder()
		f.server.tool(w, r)

		var out struct{ Installation string }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Installation == "" {
			t.Fatalf("installation status %d", w.Code)
		}

		return out.Installation
	}
	id := getID()
	f.server.developer = service.NewDeveloper(f.db, f.path)

	if getID() != id {
		t.Fatal("installation changed on restart")
	}

	data := f.request(t, "identity", "{}", 200)
	if !strings.Contains(data, f.id) || strings.Contains(data, f.token) || strings.Contains(data, "Issuer") || strings.Contains(data, "Subject") {
		t.Fatal("unexpected identity projection")
	}

	if err := store.NewDeveloperStore(f.db).Revoke(t.Context(), f.id); err != nil {
		t.Fatal(err)
	}

	f.request(t, "identity", "{}", 403)
}
