// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package extensions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"net/http"
	"net/url"
	"slices"

	"k8s.io/apimachinery/pkg/api/resource"

	"github.com/highfivelabs/krm-rest-runtime/descriptor"
	"github.com/highfivelabs/krm-rest-runtime/reconciler"
	"github.com/highfivelabs/krm-rest-runtime/rest"
)

// Hooks are for the kinds whose fields Baseten answers in another shape
// than it takes them: each puts the answer in the spec's shape, so that
// drift is compared like with like.
var Hooks = map[string][]reconciler.Hook{
	"AccessRole":            {roleLists},
	"EnvironmentGroup":      {environmentManagers},
	"GatewayEndpoint":       {gatewayEnvironment},
	"GridRoute":             {routeClassifier},
	"GridTeamConfiguration": {gridTeamConfiguration},
	"GridUserConfiguration": {gridUserConfiguration},
	"ModelDeployment":       {deploymentName},
	"Sandbox":               {sandboxEnvs},
	"SandboxVolume":         {volumeSize},
	"TeamEnvironmentGroup":  {environmentManagers},
	"TeamTrainingCapacity":  {trainingCapacity},
	"TeamUser":              {teamRole},
	"TrainingJob":           {trainingJobPriority},
}

// roleLists: an update of a role adds to its lists, and takes what to
// remove in fields of their own; a read answers the included roles whole.
func roleLists(_ context.Context, api *rest.Client, _ *descriptor.Kind, _ map[string]string, _ map[string]any) error {
	exchange{
		update: func(body, seen map[string]any) error {
			if seen == nil {
				return errors.New("the role was not read before its update")
			}
			for field, now := range map[string][]any{
				"permissions":      list(seen["permissions"]),
				"include_role_ids": includedRoles(seen),
			} {
				want, set := body[field].([]any)
				if !set {
					continue
				}
				remove := []any{}
				for _, v := range now {
					if !slices.Contains(want, v) {
						remove = append(remove, v)
					}
				}
				if len(remove) > 0 {
					body[field+"_to_delete"] = remove
				}
			}
			return nil
		},
		answer: func(role map[string]any) error {
			if _, set := role["include_roles"]; set {
				role["include_role_ids"] = includedRoles(role)
			}
			return nil
		},
	}.with(api)
	return nil
}

// includedRoles are the IDs of the built-in roles a role includes.
func includedRoles(role map[string]any) []any {
	return ids(role["include_roles"], "id")
}

// environmentManagers: a read answers the managers as users, with the
// administrators, who always have access, among them. The team's user list
// says who those are: they are not drift, and a manager the spec does not
// name is. The list means nothing while the environment is not restricted.
func environmentManagers(ctx context.Context, api *rest.Client, _ *descriptor.Kind, _ map[string]string, body map[string]any) error {
	want, _ := body["manage_access"].(map[string]any)
	wanted, set := want["user_ids"].([]any)
	exchange{answer: func(group map[string]any) error {
		access, _ := group["manage_access"].(map[string]any)
		if _, answered := access["users"]; !answered {
			return nil
		}
		managers := ids(access["users"], "user_id")
		access["user_ids"] = managers
		if !set {
			return nil
		}
		if access["is_restricted"] != true {
			access["user_ids"] = wanted
			return nil
		}
		if slices.ContainsFunc(managers, notIn(wanted)) {
			admins, err := administrators(asIs(ctx), api, group["team_id"])
			if err != nil {
				return fmt.Errorf("telling the environment's administrators from its other managers: %w", err)
			}
			managers = slices.DeleteFunc(managers, func(id any) bool {
				return slices.Contains(admins, id) && !slices.Contains(wanted, id)
			})
			access["user_ids"] = managers
		}
		if !slices.ContainsFunc(managers, notIn(wanted)) && !slices.ContainsFunc(wanted, notIn(managers)) {
			access["user_ids"] = wanted // the same people, in the spec's order
		}
		return nil
	}}.with(api)
	return nil
}

// administrators are the users who administer the team, by its own role or
// the organization's.
func administrators(ctx context.Context, api *rest.Client, team any) ([]any, error) {
	id, _ := team.(string)
	if id == "" {
		return nil, errors.New("the environment's answer names no team")
	}
	var admins []any
	query := url.Values{"limit": {"1000"}}
	for {
		answer, err := api.Do(ctx, http.MethodGet, "/v1/teams/"+url.PathEscape(id)+"/users?"+query.Encode(), nil)
		if errors.Is(err, rest.ErrNotFound) {
			// Not passed on: it would read as the environment being gone.
			return nil, errors.New("no users listed for the team: the Baseten API key needs team.read on it")
		}
		if err != nil {
			return nil, err
		}
		page, _ := answer.(map[string]any)
		for _, u := range list(page["items"]) {
			user, _ := u.(map[string]any)
			if role := user["effective_team_role"]; role == "ADMIN" || role == "TEAM_ADMIN" {
				admins = append(admins, user["user_id"])
			}
		}
		next, _ := page["pagination"].(map[string]any)
		cursor, _ := next["cursor"].(string)
		if next["has_more"] != true {
			return admins, nil
		}
		if cursor == "" || cursor == query.Get("cursor") {
			return nil, errors.New("the team's user list says there is more, and not where")
		}
		query.Set("cursor", cursor)
	}
}

// notIn reports whether a value is missing from l.
func notIn(l []any) func(any) bool {
	return func(v any) bool { return !slices.Contains(l, v) }
}

// gatewayEnvironment: a target may name the environment production, and a
// read answers no name for that one.
func gatewayEnvironment(_ context.Context, api *rest.Client, _ *descriptor.Kind, _ map[string]string, body map[string]any) error {
	exchange{answer: func(endpoint map[string]any) error {
		wanted := list(body["targets"])
		for i, t := range list(endpoint["targets"]) {
			target, _ := t.(map[string]any)
			if target == nil || i >= len(wanted) {
				continue
			}
			want, _ := wanted[i].(map[string]any)
			if want["environment_name"] == "production" && target["environment_name"] == nil {
				target["environment_name"] = "production"
			}
		}
		return nil
	}}.with(api)
	return nil
}

// routeClassifier: a route's target names its classifier by ID, and a read
// answers the classifier whole.
func routeClassifier(_ context.Context, api *rest.Client, _ *descriptor.Kind, _ map[string]string, _ map[string]any) error {
	exchange{answer: func(route map[string]any) error {
		target, _ := route["target"].(map[string]any)
		if classifier, whole := target["route_classifier"].(map[string]any); whole {
			target["route_classifier_id"] = classifier["id"]
		}
		return nil
	}}.with(api)
	return nil
}

// gridTeamConfiguration: a harness's default model is set by route ID and
// read back as the route, and limits may be written another way.
func gridTeamConfiguration(_ context.Context, api *rest.Client, _ *descriptor.Kind, _ map[string]string, body map[string]any) error {
	exchange{answer: func(settings map[string]any) error {
		harnesses, _ := settings["harness_defaults"].(map[string]any)
		for _, harness := range harnesses {
			roles, _ := harness.(map[string]any)
			for role, model := range roles {
				if m, whole := model.(map[string]any); whole {
					route, _ := m["route"].(map[string]any)
					roles[role] = route["id"]
				}
			}
		}
		sameAmounts(body, settings)
		return nil
	}}.with(api)
	return nil
}

func gridUserConfiguration(_ context.Context, api *rest.Client, _ *descriptor.Kind, _ map[string]string, body map[string]any) error {
	exchange{answer: func(settings map[string]any) error {
		sameAmounts(body, settings)
		return nil
	}}.with(api)
	return nil
}

// sameAmounts writes each spend limit read as the spec writes it where both
// are the same amount: "200" and "200.00".
func sameAmounts(body, settings map[string]any) {
	want, _ := body["spend_limit"].(map[string]any)
	have, _ := settings["spend_limit"].(map[string]any)
	for field, v := range want {
		w, isText := v.(string)
		h, alsoText := have[field].(string)
		if !isText || !alsoText {
			continue
		}
		a, ok := new(big.Rat).SetString(w)
		b, ok2 := new(big.Rat).SetString(h)
		if ok && ok2 && a.Cmp(b) == 0 {
			have[field] = w
		}
	}
}

// trainingCapacity: every team's quotas are read together, and an update
// answers the one it set. No quota for this team and GPU type yet reads as
// one with no max_gpus, which the update then makes.
func trainingCapacity(_ context.Context, api *rest.Client, _ *descriptor.Kind, _ map[string]string, body map[string]any) error {
	exchange{answer: func(answer map[string]any) error {
		if _, own := answer["max_gpus"]; own {
			return nil // in the spec's shape already, as the tests' fake API answers
		}
		quotas, listed := answer["team_gpu_capacities"].([]any)
		if one, set := answer["team_gpu_capacity"]; set {
			quotas, listed = []any{one}, true
		}
		if _, all := answer["gpu_capacities"]; !listed && !all {
			return nil
		}
		clear(answer)
		answer["team_id"], answer["gpu_type"] = body["team_id"], body["gpu_type"]
		for _, q := range quotas {
			quota, _ := q.(map[string]any)
			if quota["team_id"] == body["team_id"] && quota["gpu_type"] == body["gpu_type"] {
				for k, v := range quota {
					answer[k] = v
				}
				answer["max_gpus"] = quota["limit"]
			}
		}
		return nil
	}}.with(api)
	return nil
}

// teamRole: the role a user was given on a team is read back apart from the
// one they have in effect, through a directory group for one.
func teamRole(_ context.Context, api *rest.Client, _ *descriptor.Kind, _ map[string]string, _ map[string]any) error {
	exchange{answer: func(user map[string]any) error {
		if _, own := user["team_role"]; own {
			return nil // as the tests' fake API answers
		}
		if role, set := user["direct_team_role"]; set {
			user["team_role"] = role
		}
		return nil
	}}.with(api)
	return nil
}

// deploymentName makes a deployment with the name the spec gives it: the
// create takes the name inside its source, and only a rename takes it bare.
func deploymentName(_ context.Context, _ *rest.Client, _ *descriptor.Kind, _ map[string]string, body map[string]any) error {
	source, _ := body["source"].(map[string]any)
	deployment, _ := source["deployment"].(map[string]any)
	if name, set := body["name"]; set && deployment != nil && deployment["deployment_name"] == nil {
		deployment["deployment_name"] = name
	}
	return nil
}

// sandboxEnvs reads the variables a Secret holds (secretRefs.envs): its key
// is text, and Baseten takes a list.
func sandboxEnvs(_ context.Context, _ *rest.Client, _ *descriptor.Kind, _ map[string]string, body map[string]any) error {
	text, ok := body["envs"].(string)
	if !ok {
		return nil
	}
	var envs []any
	if json.Unmarshal([]byte(text), &envs) != nil {
		// Without the parser's error, which can quote the value.
		return errors.New("secretRefs.envs: the Secret's key must hold a JSON list of variables")
	}
	body["envs"] = envs
	return nil
}

// trainingJobPriority: the create takes the job inside training_job, and the
// update takes its fields bare.
func trainingJobPriority(_ context.Context, api *rest.Client, _ *descriptor.Kind, _ map[string]string, _ map[string]any) error {
	exchange{update: func(body, _ map[string]any) error {
		job, wrapped := body["training_job"].(map[string]any)
		if wrapped {
			delete(body, "training_job")
			maps.Copy(body, job)
		}
		return nil
	}}.with(api)
	return nil
}

// volumeSize writes the size read as the spec writes it where both are the
// same size: "1Gi", "1024Mi" and 1024.
func volumeSize(_ context.Context, api *rest.Client, _ *descriptor.Kind, _ map[string]string, body map[string]any) error {
	want, ok := mebibytes(body["size"])
	if !ok {
		return nil // Baseten says what is wrong with it.
	}
	exchange{answer: func(volume map[string]any) error {
		if have, ok := mebibytes(volume["size"]); ok && have.Cmp(want) == 0 {
			volume["size"] = body["size"]
		}
		return nil
	}}.with(api)
	return nil
}

// mebibytes is a size as bytes: text with its unit, or a number of Mi.
func mebibytes(size any) (resource.Quantity, bool) {
	text, isText := size.(string)
	if !isText {
		text = reconciler.IDString(size) + "Mi"
	}
	q, err := resource.ParseQuantity(text)
	return q, err == nil
}

// list is v as a list, or an empty one.
func list(v any) []any {
	l, _ := v.([]any)
	return l
}

// ids are the values of one field of each object in a list.
func ids(v any, field string) []any {
	out := []any{}
	for _, e := range list(v) {
		if m, ok := e.(map[string]any); ok && m[field] != nil {
			out = append(out, m[field])
		}
	}
	return out
}
