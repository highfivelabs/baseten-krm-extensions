# baseten-krm-extensions

Kubernetes kinds for Baseten: models, their environments and secrets, which
Baseten's own Terraform provider (`basetenlabs/baseten`) manages too, and what
it does not: teams and access, service accounts and identity federation,
Gateway endpoints, Grid routes and limits, organization settings, sandboxes,
model library listings and training. Baseten
publishes no Kubernetes operator.

By the numbers: `basetenlabs/baseten` 0.1.0 (MIT) has 2
resources. Of this repository's **32 kinds**, 4 stand in for **2 of 2 (100%)**
of them, one part of `baseten_model` excepted (below), and 28 are for API
resources it has no type for. `docs/coverage` counts the whole API, and its
`priority.csv` says why a resource has no kind; a test keeps that list whole.

**Readiness:** every kind is `fake`: proven against the fake API built from
`types.yaml` (`TestEveryKindOnFake`, and the rehearsal cassettes in
`hack/fake/cassettes`), not yet against the real API. The live tests wait on
a test workspace's API key (`hack/live/live.yaml`).

## How it works

The kinds are generated, not hand-written. `hack/gen/vendor.yaml` pins
Baseten's management API spec: the one Baseten serves at
`https://api.baseten.co/v1/spec`, as committed in its Go SDK
([basetenlabs/baseten-go](https://github.com/basetenlabs/baseten-go), MIT;
byte for byte the same file on 2026-12-04). It is fetched at build time,
never committed here.
[krm-rest-runtime](https://github.com/highfivelabs/krm-rest-runtime)'s generator
finds every resource the API exposes in a create/read/update/delete shape,
keeps those that stand in for a Terraform resource in the gap list
(`hack/gen/terraform-gaps.json`) and those `vendor.yaml`'s `apiKinds` names,
and writes:

- `types.yaml`: per kind, its API calls, path parameters and Terraform equivalents
- `config/crds/`: one CRD per kind, its spec the API's request body
- `zz_generated.report.md`: the full list

One generic manager (`cmd/manager`) runs every kind on krm-rest-runtime's
reconciler: it creates the resource, reads it back every 10 minutes and puts
back anything changed outside Kubernetes, and deletes it with the object.
Spec fields keep Baseten's own names, so the API reference applies field for
field. Path parameters are spec fields too.

Field descriptions come from the spec, which is MIT (`NOTICE` gives the
attribution); none come from the Terraform provider.

Hand corrections to the automatic matching are in `vendor.yaml`'s
`overrides`: `map` splits `baseten_model` into the model and its
environments and `baseten_secret` into the default team's and a named
team's secrets; `readFrom` finds a secret in its list (the API has no GET of
one); `updates` replaces a secret's value with the same upserting POST that
makes it; `idFrom` takes a model's ID from the create's `{model, deployment}`
answer and names secrets and environments by their names.

`hooks.go` holds what a descriptor can't say: for some kinds, Baseten
answers a field in another shape than it takes it (a role's included roles
whole, not by ID), and an update of a role adds to its lists rather than
replacing them.

## Install

```sh
kubectl kustomize config/default | KO_DOCKER_REPO=<registry> ko resolve -f - | kubectl apply --server-side -f -
```

Then, in each namespace that manages Baseten, a Secret with `apiKey` (a
workspace API key with management scope) and a Connection named `default`
(`config/samples/connection.yaml`). The manager sends it as
`Authorization: Bearer <apiKey>`, the scheme Baseten's spec and SDK use; the
API also takes the older `Api-Key <apiKey>`. The base URL is
`https://api.baseten.co`: the API's paths carry their own `/v1`. Objects use
the Connection unless `spec.connectionRef.name` names another. Secret values
go in a Kubernetes Secret, not the spec: `spec.secretRefs: {<field>: {name,
key}}` fills that body field.

To run only some API groups, install those groups' CRDs from `config/crds`
and pass `--groups` to the manager.

A secret, and a model with a staging environment:

```yaml
apiVersion: secret.baseten.hfl.dev/v1alpha1
kind: Secret
metadata:
  name: hf-access-token
spec:
  name: hf_access_token
  secretRefs:
    value: {name: hf-token, key: token}
---
apiVersion: model.baseten.hfl.dev/v1alpha1
kind: Model
metadata:
  name: llm
spec:
  source:
    kind: library_listing
    lab_display_name: <publisher>
    user_defined_listing_id: <listing>
---
apiVersion: model.baseten.hfl.dev/v1alpha1
kind: ModelEnvironment
metadata:
  name: llm-staging
spec:
  name: staging
  fieldRefs:
    modelID: {kind: Model, name: llm}
```

## Kinds

| Kind | Terraform equivalent | Shape | Read |
| --- | --- | --- | --- |
| `model.baseten.hfl.dev/v1alpha1` `Model` | `baseten_model` | crud | `GET /v1/models/{model_id}` |
| `model.baseten.hfl.dev/v1alpha1` `ModelEnvironment` | `baseten_model` (its `environments`) | crud | `GET /v1/models/{model_id}/environments/{env_name}` |
| `secret.baseten.hfl.dev/v1alpha1` `Secret` | `baseten_secret` | crud | `GET /v1/secrets` (found by `name`) |
| `team.baseten.hfl.dev/v1alpha1` `TeamSecret` | `baseten_secret` (with `team_id`) | crud | `GET /v1/teams/{team_id}/secrets` (found by `name`) |

**Notes.** A `Model` is made by `POST /v1/models` from a `source`: a fork of
a library listing (`kind: library_listing`), or a `model_archive` whose
format the server builds from its config alone (BIS-LLM: `deployment.config`
and no `s3_key`). What `baseten_model` does beyond that, pushing a Truss
directory, is not covered: that push uploads an archive to S3 with the
short-lived AWS credentials `POST /v1/prepare_model_upload` issues, which the
manager does not do. `source` is sent only by the create; a changed source
is not applied (delete and recreate the object). A `ModelEnvironment`'s
`modelID` can come from a `Model` object (`spec.fieldRefs`); the API cannot
delete a model's `production` environment, which exists with every model.
Baseten never returns a secret's value: a value changed outside Kubernetes
is not seen, and a changed `value` is written again. A
secret's name is its identity, set by the create only. `Secret` belongs to
the API key's primary team; `TeamSecret` to the team its `teamID` names.

### Access, teams, Gateway and Grid

These have no Terraform type. Most need an organization administrator's API
key.

| Kind (`<group>.baseten.hfl.dev/v1alpha1`) | Shape | What it manages |
| --- | --- | --- |
| `access` `AccessAssignment` | crud | A role given to a user, service account or directory group |
| `access` `AccessIdentityProvider` | crud | An identity provider whose tokens Baseten accepts |
| `access` `AccessRole` | crud | A custom role |
| `access` `AccessTrustRule` | crud | Which of a provider's tokens act as a service account |
| `service` `ServiceAccount` | crud | An identity for workloads |
| `team` `Team`, `TeamUser` | crud | A team, and a user's role on it |
| `environment` `EnvironmentGroup`, `team` `TeamEnvironmentGroup` | settings | Who may manage an environment, for the default team or a named one |
| `team` `TeamTrainingCapacity` | settings | A team's training quota for one GPU type |
| `organization` `OrganizationConfiguration` | settings | Which API keys members may make, and who manages team roles |
| `gateway` `GatewayEndpoint` | crud | A Gateway slug and the provider behind it |
| `grid` `GridConnection`, `GridRoute` | crud | A provider's credentials for Grid, and a route to a model |
| `grid` `GridMachineUser` | crud | An application's own identity and budget in Grid |
| `grid` `GridTeamConfiguration`, `GridUserConfiguration` | settings | Default routes and monthly spend limits |

**Deleting.** A settings kind's object leaves the settings as they are when
it goes. A `Team`'s takes the team's models, secrets and service accounts
with it, so the team is deleted only if the object carries
`krm.hfl.dev/deletion-policy: delete`; until then it stays, not Ready. A
`ServiceAccount` has to have `spec.disabled: true` first: Baseten refuses to
delete an enabled one, and one a trust rule uses. A role in use, and an
identity provider a trust rule names, are refused until they are free.

**Kept out.** A `GridMachineUser` makes no API key: Baseten shows a key once,
in the answer to the call that makes it. A user's Grid limit for the current
month only is left out too, since a spec would set it again every month.

**Managers of an environment.** `user_ids` is the whole list: a manager added
outside Kubernetes is taken off again. Baseten lists administrators, who
always have access, among the managers; the manager reads the team's users to
tell who they are and leaves them out of the comparison.

### Sandboxes, library, training and deployments

These have no Terraform type either.

| Kind (`<group>.baseten.hfl.dev/v1alpha1`) | Shape | What it manages |
| --- | --- | --- |
| `sandbox` `Sandbox`, `SandboxPreview` | crud | A sandbox, and a URL for one of its ports |
| `sandbox` `SandboxImage`, `SandboxVolume` | crud | An imported image and a persistent volume for sandboxes |
| `drive` `Drive` | crud | A drive that sandboxes share |
| `library` `LibraryListing`, `LibraryListingVersion` | crud | A model library listing and its versions |
| `model` `ModelDeployment` | crud | One more deployment of a model, with its autoscaling |
| `training` `TrainingProject`, `TrainingJob` | crud | A training project and a job in it |
| `loops` `LoopsUserConfiguration` | settings | The API key owner's GPU preferences for Loops |

**Ready.** Baseten makes sandboxes, previews, volumes, drives, images and
deployments after the call answers. Their objects are Ready once Baseten
says they are up, and not Ready, with the reason, when it says they failed.
A `TrainingJob` is Ready from the start, and not Ready once it has failed or
was stopped.

**Deleting.** `Drive`, `SandboxImage`, `SandboxVolume`, `TrainingProject` and
`TrainingJob` hold data or records that go for good, so each is deleted at Baseten only if
the object carries `krm.hfl.dev/deletion-policy: delete`.

**What ends on its own.** An object describes what should be there. A
sandbox that expires, or a training job somebody deletes at Baseten, is made
again while its object is there; a job runs again, and costs again. Delete
the object to be done with it. A job that has finished stays as its record
and is not run again. A preview past its `expires_at` can't be made again, so
its object is not Ready until you move the time or delete the object.

**Names that exist.** A `SandboxImage` or `TrainingProject` whose name Baseten
already has takes that one over; an image gets a new version.

**Secrets.** Keep a sandbox's variables in a Kubernetes Secret with
`spec.secretRefs: {envs: {name, key}}`, where the key holds the whole list as
JSON (`[{"name": "TOKEN", "value": "..."}]`), and a private image's
credentials with `docker_config` the same way. A preview's secret header is
one field: `secretRefs: {request_headers.Authorization: {name, key}}`.

## For agents (MCP)

`cmd/mcp` serves this repository's kinds over the Model Context Protocol
(stdio), from `types.yaml`, `config/crds` and the live tests' records.
`.mcp.json` registers it, so an agent session opened in this repository has
it without setup. Elsewhere, run it from the repository root:

```sh
go run ./cmd/mcp
```

Its tools: `list_kinds`, `find_kinds_for_terraform`, `describe_kind` (every
field, the REST calls, the live record), `example` (the live-tested spec
where there is one), `validate_manifest` (the CRD schema, as the API server
checks it) and `plan_on_fake` (the controller run against the fake API, with
every REST call it makes). Nothing it does reaches the real API.
krm-rest-runtime's README ("For agents") has the details.

## Regenerate

```sh
hack/gen/generate.sh             # needs python3 + pyyaml, and krm-rest-runtime beside this repo
go test ./...
```

To move to a newer spec: point `hack/gen/vendor.yaml`'s `specs[0].url` and
`hack/gen/fetch-specs.sh` at a newer baseten-go commit, delete
`hack/gen/specs/`, run `hack/gen/generate.sh`, and commit what changes.

## Licence

Apache-2.0 (`LICENSE`). The pinned spec is Baseten's, MIT (`NOTICE`).
