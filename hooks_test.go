// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package extensions

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/highfivelabs/krm-rest-runtime/descriptor"
	"github.com/highfivelabs/krm-rest-runtime/reconciler"
	"github.com/highfivelabs/krm-rest-runtime/rest"
)

// Each hook, on answers in the shapes Baseten's spec gives them: the fake
// API of the other tests answers what it was sent, so it proves none of them.
func TestReadsCompareInTheSpecsShape(t *testing.T) {
	for _, c := range []struct {
		name, kind, spec, answer string
		drift                    bool
	}{
		{"role", "AccessRole", `{"permissions":["a","b"],"include_role_ids":["baseten:reader"]}`,
			`{"id":"r1","permissions":["a","b"],"include_roles":[{"id":"baseten:reader","include_roles":[]}]}`, false},
		{"role includes another", "AccessRole", `{"include_role_ids":["baseten:reader"]}`,
			`{"id":"r1","permissions":[],"include_roles":[{"id":"baseten:reader"},{"id":"baseten:writer"}]}`, true},

		{"managers", "EnvironmentGroup", `{"manage_access":{"is_restricted":true,"user_ids":["u1"]}}`,
			`{"manage_access":{"is_restricted":true,"users":[{"user_id":"u1"}]}}`, false},
		{"administrators are listed too", "TeamEnvironmentGroup", `{"manage_access":{"is_restricted":true,"user_ids":["u1"]}}`,
			`{"team_id":"t1","manage_access":{"is_restricted":true,"users":[{"user_id":"admin"},{"user_id":"lead"},{"user_id":"u1"}]}}`, false},
		{"managers in another order", "EnvironmentGroup", `{"manage_access":{"is_restricted":true,"user_ids":["u2","u1"]}}`,
			`{"team_id":"t1","manage_access":{"is_restricted":true,"users":[{"user_id":"u1"},{"user_id":"u2"}]}}`, false},
		{"administrator named", "EnvironmentGroup", `{"manage_access":{"is_restricted":true,"user_ids":["admin"]}}`,
			`{"team_id":"t1","manage_access":{"is_restricted":true,"users":[{"user_id":"admin"},{"user_id":"lead"}]}}`, false},
		{"manager added elsewhere", "EnvironmentGroup", `{"manage_access":{"is_restricted":true,"user_ids":["u1"]}}`,
			`{"team_id":"t1","manage_access":{"is_restricted":true,"users":[{"user_id":"admin"},{"user_id":"u1"},{"user_id":"u2"}]}}`, true},
		{"manager nobody lists", "EnvironmentGroup", `{"manage_access":{"is_restricted":true,"user_ids":["u1"]}}`,
			`{"team_id":"t1","manage_access":{"is_restricted":true,"users":[{"user_id":"u1"},{"user_id":"gone"}]}}`, true},
		{"manager missing", "EnvironmentGroup", `{"manage_access":{"is_restricted":true,"user_ids":["u1","u2"]}}`,
			`{"manage_access":{"is_restricted":true,"users":[{"user_id":"u1"}]}}`, true},
		{"unrestricted lists nobody", "EnvironmentGroup", `{"manage_access":{"is_restricted":false,"user_ids":["u1"]}}`,
			`{"manage_access":{"is_restricted":false,"users":[]}}`, false},
		{"restriction lifted", "EnvironmentGroup", `{"manage_access":{"is_restricted":true,"user_ids":["u1"]}}`,
			`{"manage_access":{"is_restricted":false,"users":[]}}`, true},

		{"production by name", "GatewayEndpoint", `{"targets":[{"provider":"BASETEN","model_id":"m1","environment_name":"production"}]}`,
			`{"targets":[{"provider":"BASETEN","model_id":"m1","environment_name":null}]}`, false},
		{"another environment", "GatewayEndpoint", `{"targets":[{"provider":"BASETEN","model_id":"m1","environment_name":"production"}]}`,
			`{"targets":[{"provider":"BASETEN","model_id":"m1","environment_name":"staging"}]}`, true},

		{"classifier", "GridRoute", `{"target":{"type":"INTELLIGENT","route_classifier_id":"c1","tradeoff":"cost"}}`,
			`{"target":{"type":"INTELLIGENT","route_classifier":{"id":"c1","display_name":"C"},"tradeoff":"cost"}}`, false},
		{"another classifier", "GridRoute", `{"target":{"type":"INTELLIGENT","route_classifier_id":"c1","tradeoff":"cost"}}`,
			`{"target":{"type":"INTELLIGENT","route_classifier":{"id":"c2"},"tradeoff":"cost"}}`, true},

		{"harness and amounts", "GridTeamConfiguration",
			`{"team_id":"t1","harness_defaults":{"codex":{"primary":"r1"}},"spend_limit":{"team_wide_monthly_limit_usd":"5000"}}`,
			`{"team_id":"t1","harness_defaults":{"codex":{"primary":{"source":"team","route":{"id":"r1"}},"background":null}},"spend_limit":{"team_wide_monthly_limit_usd":"5000.00","per_member_monthly_limit_usd":null}}`, false},
		{"another route", "GridTeamConfiguration", `{"team_id":"t1","harness_defaults":{"codex":{"primary":"r1"}}}`,
			`{"team_id":"t1","harness_defaults":{"codex":{"primary":{"source":"team","route":{"id":"r2"}},"background":null}}}`, true},
		{"another amount", "GridUserConfiguration", `{"team_id":"t1","spend_limit":{"user_monthly_limit_usd":"200"}}`,
			`{"team_id":"t1","spend_limit":{"user_monthly_limit_usd":"200.01"}}`, true},

		{"quota", "TeamTrainingCapacity", `{"team_id":"t1","gpu_type":"H100","max_gpus":8}`,
			`{"gpu_capacities":[],"team_gpu_capacities":[{"team_id":"t2","gpu_type":"H100","limit":1},{"team_id":"t1","gpu_type":"A100","limit":2},{"team_id":"t1","gpu_type":"H100","limit":8}]}`, false},
		{"no quota yet", "TeamTrainingCapacity", `{"team_id":"t1","gpu_type":"H100","max_gpus":8}`,
			`{"gpu_capacities":[],"team_gpu_capacities":[{"team_id":"t2","gpu_type":"H100","limit":8}]}`, true},
		{"no quotas at all", "TeamTrainingCapacity", `{"team_id":"t1","gpu_type":"H100","max_gpus":8}`, `{"gpu_capacities":[],"team_gpu_capacities":null}`, true},

		{"size in another unit", "SandboxVolume", `{"size":"1Gi"}`, `{"size":1024}`, false},
		{"size as a number", "SandboxVolume", `{"size":10240}`, `{"size":"10Gi"}`, false},
		{"another size", "SandboxVolume", `{"size":"20Gi"}`, `{"size":"10Gi"}`, true},

		{"team role", "TeamUser", `{"user_id":"u1","team_role":"TEAM_MEMBER"}`,
			`{"user_id":"u1","direct_team_role":"TEAM_MEMBER","effective_team_role":"ADMIN"}`, false},
		{"another team role", "TeamUser", `{"user_id":"u1","team_role":"TEAM_MEMBER"}`,
			`{"user_id":"u1","direct_team_role":"TEAM_VIEWER","effective_team_role":"TEAM_MEMBER"}`, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			spec := decode(t, c.spec)
			got, _ := call(t, c.kind, spec, http.MethodGet, c.answer)
			if drift := reconciler.Drift(spec, got, nil); (drift != "") != c.drift {
				t.Errorf("drift %q, want drift %v; read as %v", drift, c.drift, got)
			}
		})
	}
}

// A role's update adds what its lists name, so what they no longer name has
// to be removed by name.
func TestRoleUpdateRemovesWhatTheSpecDropped(t *testing.T) {
	const now = `{"id":"r1","permissions":["a","b"],"include_roles":[{"id":"baseten:reader"}]}`
	_, sent := call(t, "AccessRole", decode(t, `{"name":"n","permissions":["b","c"],"include_role_ids":[]}`), http.MethodPatch, now)
	want := decode(t, `{"name":"n","permissions":["b","c"],"permissions_to_delete":["a"],"include_role_ids":[],"include_role_ids_to_delete":["baseten:reader"]}`)
	if got, _ := json.Marshal(sent); string(got) != string(must(json.Marshal(want))) {
		t.Errorf("sent %s, want %v", got, want)
	}

	_, sent = call(t, "AccessRole", decode(t, `{"name":"n"}`), http.MethodPatch, now)
	if len(sent) != 1 {
		t.Errorf("a role whose spec names no list sent %v", sent)
	}
}

// A training job is made inside training_job and updated without it.
func TestTrainingJobUpdateIsBare(t *testing.T) {
	_, sent := call(t, "TrainingJob", decode(t, `{"training_job":{"priority":5}}`), http.MethodPatch, `{"training_job":{"id":"j1","priority":5}}`)
	if len(sent) != 1 || sent["priority"] != 5.0 {
		t.Errorf("sent %v, want the priority alone", sent)
	}
}

func TestSandboxEnvsFromASecret(t *testing.T) {
	body := map[string]any{"envs": `[{"name":"TOKEN","value":"example"}]`}
	call(t, "Sandbox", body, http.MethodGet, `{}`)
	envs, _ := body["envs"].([]any)
	if len(envs) != 1 || envs[0].(map[string]any)["name"] != "TOKEN" {
		t.Errorf("envs = %v, want the list the Secret holds", body["envs"])
	}
	err := sandboxEnvs(t.Context(), nil, nil, nil, map[string]any{"envs": "hunter2"})
	if err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("a Secret that is no list: error %v, want one without its value", err)
	}
}

// What Baseten masks in a read is no drift.
func TestMaskedValuesAreWriteOnly(t *testing.T) {
	for kind, field := range map[string]string{"Sandbox": "envs", "SandboxPreview": "request_headers", "SandboxImage": "docker_config"} {
		if !kindOf(t, kind).IsWriteOnly(field) {
			t.Errorf("%s: %s is compared with a masked value", kind, field)
		}
	}
}

func TestDeploymentIsMadeWithItsName(t *testing.T) {
	for spec, want := range map[string]any{
		`{"name":"canary","source":{"deployment":{}}}`:                          "canary",
		`{"name":"canary","source":{"deployment":{"deployment_name":"first"}}}`: "first",
		`{"source":{"deployment":{}}}`:                                          nil,
	} {
		body := decode(t, spec)
		call(t, "ModelDeployment", body, http.MethodGet, `{}`)
		if got := body["source"].(map[string]any)["deployment"].(map[string]any)["deployment_name"]; got != want {
			t.Errorf("%s: made as %v, want %v", spec, got, want)
		}
	}
}

// The quota an update answers is the object, as a read's is.
func TestTrainingCapacityUpdateAnswer(t *testing.T) {
	spec := decode(t, `{"team_id":"t1","gpu_type":"H100","max_gpus":8}`)
	got, _ := call(t, "TeamTrainingCapacity", spec, http.MethodPatch, `{"team_gpu_capacity":{"team_id":"t1","gpu_type":"H100","limit":8,"usage_count":3}}`)
	if drift := reconciler.Drift(spec, got, nil); drift != "" {
		t.Errorf("drift %q in %v", drift, got)
	}
}

// teamUsers is team t1's user list, by cursor.
var teamUsers = map[string]string{
	"":  `{"items":[{"user_id":"admin","effective_team_role":"ADMIN"},{"user_id":"u1","effective_team_role":"TEAM_MEMBER"}],"pagination":{"has_more":true,"cursor":"2"}}`,
	"2": `{"items":[{"user_id":"lead","effective_team_role":"TEAM_ADMIN"},{"user_id":"u2","effective_team_role":"TEAM_VIEWER"}],"pagination":{"has_more":false,"cursor":null}}`,
}

// Without the user list, a manager the spec does not name is an error: not a
// match, and not an environment that is gone.
func TestManagersNeedTheUserList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/users") {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, `{"team_id":"t1","manage_access":{"is_restricted":true,"users":[{"user_id":"u1"},{"user_id":"u2"}]}}`)
	}))
	defer srv.Close()
	api := rest.New(Vendor, srv.URL, map[string]string{"apiKey": "k"})
	spec := decode(t, `{"manage_access":{"is_restricted":true,"user_ids":["u1"]}}`)
	if err := environmentManagers(t.Context(), api, nil, nil, spec); err != nil {
		t.Fatal(err)
	}
	_, err := api.Do(t.Context(), http.MethodGet, "/object", nil)
	if err == nil || errors.Is(err, rest.ErrNotFound) || !strings.Contains(err.Error(), "team.read") {
		t.Errorf("error %v, want one that names team.read", err)
	}
}

// call runs a kind's hooks on spec, as one sync does, then reads (and for a
// PATCH, sends spec) against an API that always answers answer. It returns
// the last answer as the reconciler sees it, and the body the API got.
func call(t *testing.T, kind string, spec map[string]any, method, answer string) (got, sent map[string]any) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if data := must(io.ReadAll(r.Body)); len(data) > 0 {
			sent = decode(t, string(data))
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/teams/t1/users" {
			_, _ = io.WriteString(w, teamUsers[r.URL.Query().Get("cursor")])
			return
		}
		_, _ = io.WriteString(w, answer)
	}))
	defer srv.Close()
	api := rest.New(Vendor, srv.URL, map[string]string{"apiKey": "k"})
	k := kindOf(t, kind)
	for _, hook := range Hooks[kind] {
		if err := hook(t.Context(), api, k, map[string]string{}, spec); err != nil {
			t.Fatal(err)
		}
	}
	resp, err := api.DoWith(t.Context(), http.MethodGet, "/object", nil, nil)
	if err == nil && method == http.MethodPatch {
		resp, err = api.DoWith(t.Context(), method, "/object", spec, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	got, _ = resp.(map[string]any)
	return got, sent
}

func kindOf(t *testing.T, name string) *descriptor.Kind {
	t.Helper()
	f := must(descriptor.Parse(Types))
	for i := range f.Kinds {
		if f.Kinds[i].Kind == name {
			return &f.Kinds[i]
		}
	}
	t.Fatalf("no kind %s", name)
	return nil
}

func decode(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("%s: %v", s, err)
	}
	return m
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
