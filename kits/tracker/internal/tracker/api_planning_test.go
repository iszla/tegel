package tracker_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
)

func TestPlanningAndWorklogAPI(t *testing.T) {
	a := startAPI(t)
	var be tracker.ProjectDTO
	a.do(http.MethodPost, "/api/tracker/projects", "olle", map[string]any{"key": "BE", "name": "Backend"}, &be)
	var q1 tracker.PeriodDTO
	if s := a.do(http.MethodPost, "/api/tracker/periods", "olle", map[string]any{"name": "Q1", "start": "2027-01-01", "end": "2027-03-31"}, &q1); s != 201 {
		t.Fatalf("create period %d", s)
	}
	var epic tracker.TaskDTO
	a.do(http.MethodPost, "/api/tracker/tasks", "olle", map[string]any{"projectId": be.ID, "typeId": "epic", "title": "Invoices", "periodId": q1.ID, "due": "2027-04-02"}, &epic)
	var plan tracker.PlanDTO
	if s := a.do(http.MethodGet, "/api/tracker/periods/"+q1.ID+"/plan", "anna", nil, &plan); s != 200 || len(plan.Tasks) != 1 || len(plan.Late) != 1 || plan.Tasks[0].Due != "2027-04-02" {
		t.Fatalf("plan %d %+v", s, plan)
	}

	if s := a.do(http.MethodPut, "/api/tracker/worklogs", "anna", map[string]any{"day": "2027-01-04", "taskId": "BE-1", "minutes": 90}, nil); s != 400 && s != 422 {
		t.Fatalf("worklogs off: %d", s)
	}
	if s := a.do(http.MethodPut, "/api/tracker/projects/BE/worklogs", "olle", map[string]any{"worklogs": true}, nil); s != 204 {
		t.Fatalf("switch on %d", s)
	}
	if s := a.do(http.MethodPut, "/api/tracker/worklogs", "anna", map[string]any{"day": "2027-01-04", "taskId": "BE-1", "minutes": 90}, nil); s != 204 {
		t.Fatalf("log %d", s)
	}
	var mine []tracker.WorklogDTO
	if s := a.do(http.MethodGet, "/api/tracker/worklogs/mine?from=2027-01-04&to=2027-01-10", "anna", nil, &mine); s != 200 || len(mine) != 1 || mine[0].TaskID != epic.ID || mine[0].Minutes != 90 {
		t.Fatalf("mine %d %+v", s, mine)
	}
	var total struct{ Minutes int }
	if s := a.do(http.MethodGet, "/api/tracker/tasks/BE-1/worklogs/total", "anna", nil, &total); s != 200 || total.Minutes != 90 {
		t.Fatalf("total %d %+v", s, total)
	}
	if s := a.do(http.MethodGet, "/api/tracker/projects/BE/worklogs?from=2027-01-01&to=2027-01-31", "anna", nil, nil); s != 403 {
		t.Fatalf("member reads the summary: %d", s)
	}

	var flow []tracker.FlowDayDTO
	if s := a.do(http.MethodPost, "/api/tracker/reports/flow", "anna", map[string]any{"from": "2026-12-01", "to": "2026-12-31"}, &flow); s != 200 || len(flow) == 0 {
		t.Fatalf("flow %d %+v", s, flow)
	}
	for _, path := range []string{"completions", "aging", "planned"} {
		if s := a.do(http.MethodPost, "/api/tracker/reports/"+path, "anna", map[string]any{"from": "2026-12-01", "to": "2026-12-31"}, nil); s != 200 {
			t.Fatalf("%s %d", path, s)
		}
	}
	req := a.srv.NewRequest(http.MethodGet, "/api/tracker/projects/BE/worklogs.csv?from=2027-01-01&to=2027-01-31", nil)
	req.Header.Set("Authorization", "Bearer olle")
	res := a.srv.Do(req)
	if res.Status != 200 || !strings.HasPrefix(res.Body, "Day,Person") || !strings.Contains(res.Body, "BE-1,Invoices,90,1.50") {
		t.Fatalf("csv %d %s", res.Status, res.Body)
	}
	req = a.srv.NewRequest(http.MethodGet, "/api/tracker/projects/BE/worklogs.csv?from=2027-01-01&to=2027-01-31", nil)
	req.Header.Set("Authorization", "Bearer anna")
	if res := a.srv.Do(req); res.Status != 403 {
		t.Fatalf("member gets the csv: %d", res.Status)
	}
}
